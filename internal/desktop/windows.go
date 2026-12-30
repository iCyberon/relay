package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type windowsShortcutSpec struct {
	ShortcutPath string
	TargetPath   string
	Arguments    string
	WorkingDir   string
	IconLocation string
	Description  string
}

// createWindowsShortcutFn is injectable for cross-platform unit testing.
var createWindowsShortcutFn = createWindowsShortcutPS

func windowsAppData(opts Options) string {
	if opts.AppDataDir != "" {
		return opts.AppDataDir
	}
	if v := strings.TrimSpace(os.Getenv("APPDATA")); v != "" {
		return v
	}
	if opts.HomeDir != "" {
		return filepath.Join(opts.HomeDir, "AppData", "Roaming")
	}
	return ""
}

func windowsLocalAppData(opts Options) string {
	if opts.LocalAppDataDir != "" {
		return opts.LocalAppDataDir
	}
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if opts.HomeDir != "" {
		return filepath.Join(opts.HomeDir, "AppData", "Local")
	}
	return ""
}

func windowsPaths(opts Options) (startMenuLnk, desktopLnk, iconPath, metaPath string) {
	if opts.Dir != "" {
		startMenuLnk = filepath.Join(opts.Dir, "Relay.lnk")
		iconPath = filepath.Join(opts.Dir, "Relay.ico")
		metaPath = filepath.Join(opts.Dir, metaFileName)
	} else {
		if ad := windowsAppData(opts); ad != "" {
			startMenuLnk = filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "Relay.lnk")
		}
		if lad := windowsLocalAppData(opts); lad != "" {
			dataDir := filepath.Join(lad, "Relay")
			iconPath = filepath.Join(dataDir, "Relay.ico")
			metaPath = filepath.Join(dataDir, metaFileName)
		}
	}
	if opts.HomeDir != "" && opts.Dir == "" {
		desktopLnk = filepath.Join(opts.HomeDir, "Desktop", "Relay.lnk")
	}
	return
}

func statusWindows(opts Options) StatusInfo {
	info := StatusInfo{OS: "windows"}
	startLnk, desktopLnk, iconPath, metaPath := windowsPaths(opts)
	if startLnk == "" || !fileExists(startLnk) {
		return info
	}
	meta, hasMeta := readInstallMeta(metaPath)
	info.Installed = true
	info.Path = startLnk
	if fileExists(iconPath) {
		info.IconPath = iconPath
	}
	info.Paths = []string{startLnk}
	if iconPath != "" {
		info.Paths = append(info.Paths, iconPath)
	}
	if desktopLnk != "" && fileExists(desktopLnk) {
		info.Paths = append(info.Paths, desktopLnk)
	}
	info.Version = meta.Version
	info.Source = meta.SourceBinary

	if hasMeta && fileExists(iconPath) {
		if opts.BinaryPath != "" {
			if curSHA, err := fileSHA256(opts.BinaryPath); err == nil && meta.BinarySHA256 != "" && strings.EqualFold(curSHA, meta.BinarySHA256) {
				info.UpToDate = true
				return info
			}
		}
		if meta.Version == opts.Version && (meta.SourceBinary == "" || samePath(meta.SourceBinary, opts.BinaryPath)) {
			info.UpToDate = true
		}
	}
	return info
}

func installWindows(opts Options) (Result, error) {
	if opts.BinaryPath == "" {
		return Result{}, errors.New("could not resolve relay binary path")
	}
	startLnk, desktopLnk, iconPath, metaPath := windowsPaths(opts)
	if startLnk == "" || iconPath == "" {
		return Result{}, errors.New("could not determine Windows Start Menu or AppData directories")
	}
	wasInstalled := fileExists(startLnk)

	if opts.IfInstalled && !wasInstalled {
		return Result{
			OS:     "windows",
			Action: "skipped",
			Note:   "Relay.lnk is not installed",
		}, nil
	}

	paths := []string{startLnk, iconPath, metaPath}
	if opts.DesktopShortcut && desktopLnk != "" {
		paths = append(paths, desktopLnk)
	}
	if opts.DryRun {
		return Result{
			OS:      "windows",
			Action:  "dry-run",
			Path:    startLnk,
			Paths:   paths,
			Version: opts.Version,
			DryRun:  true,
		}, nil
	}

	if err := writeFileAtomic(iconPath, AppIconICO(), 0o644); err != nil {
		return Result{}, fmt.Errorf("write %s: %w", iconPath, err)
	}

	spec := windowsShortcutSpec{
		ShortcutPath: startLnk,
		TargetPath:   opts.BinaryPath,
		Arguments:    "gui",
		WorkingDir:   opts.HomeDir,
		IconLocation: iconPath + ",0",
		Description:  "Relay — Multi-agent messaging hub",
	}
	if err := createWindowsShortcutFn(spec); err != nil {
		return Result{}, fmt.Errorf("create Start Menu shortcut: %w", err)
	}

	if opts.DesktopShortcut && desktopLnk != "" {
		dSpec := spec
		dSpec.ShortcutPath = desktopLnk
		if err := createWindowsShortcutFn(dSpec); err != nil {
			return Result{}, fmt.Errorf("create Desktop shortcut: %w", err)
		}
	}

	binSHA, _ := fileSHA256(opts.BinaryPath)
	if err := writeInstallMeta(metaPath, makeInstallMeta(opts, binSHA)); err != nil {
		return Result{}, fmt.Errorf("write shortcut metadata: %w", err)
	}

	action := "installed"
	if wasInstalled {
		action = "updated"
	}
	return Result{
		OS:      "windows",
		Action:  action,
		Path:    startLnk,
		Paths:   paths,
		Version: opts.Version,
	}, nil
}

func uninstallWindows(opts Options) (Result, error) {
	startLnk, desktopLnk, iconPath, metaPath := windowsPaths(opts)
	_, hasMeta := readInstallMeta(metaPath)
	targets := []string{}
	if startLnk != "" && fileExists(startLnk) {
		targets = append(targets, startLnk)
	}
	// Only remove Desktop shortcut if Relay metadata indicates we installed it.
	if hasMeta && desktopLnk != "" && fileExists(desktopLnk) {
		targets = append(targets, desktopLnk)
	}
	if iconPath != "" && fileExists(iconPath) {
		targets = append(targets, iconPath)
	}
	if metaPath != "" && fileExists(metaPath) {
		targets = append(targets, metaPath)
	}
	if len(targets) == 0 {
		return Result{
			OS:     "windows",
			Action: "skipped",
			Note:   "Relay shortcut is not installed",
		}, nil
	}
	if opts.DryRun {
		return Result{
			OS:     "windows",
			Action: "dry-run",
			Path:   targets[0],
			Paths:  targets,
			DryRun: true,
		}, nil
	}
	for _, p := range targets {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Result{}, fmt.Errorf("remove %s: %w", p, err)
		}
	}
	return Result{
		OS:     "windows",
		Action: "removed",
		Path:   startLnk,
		Paths:  targets,
	}, nil
}

// createWindowsShortcutPS creates a Windows .lnk shortcut using a constant
// PowerShell script reading all dynamic paths from environment variables to
// avoid any shell or quoting injection issues.
func createWindowsShortcutPS(spec windowsShortcutSpec) error {
	if err := os.MkdirAll(filepath.Dir(spec.ShortcutPath), 0o755); err != nil {
		return err
	}
	const psScript = `$ErrorActionPreference = 'Stop'; ` +
		`$ws = New-Object -ComObject WScript.Shell; ` +
		`$s = $ws.CreateShortcut($env:RELAY_LNK_PATH); ` +
		`$s.TargetPath = $env:RELAY_LNK_TARGET; ` +
		`$s.Arguments = $env:RELAY_LNK_ARGS; ` +
		`if ($env:RELAY_LNK_WORKDIR) { $s.WorkingDirectory = $env:RELAY_LNK_WORKDIR }; ` +
		`$s.IconLocation = $env:RELAY_LNK_ICON; ` +
		`$s.Description = $env:RELAY_LNK_DESC; ` +
		`$s.WindowStyle = 1; ` +
		`$s.Save()`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", psScript)
	cmd.Env = append(os.Environ(),
		"RELAY_LNK_PATH="+spec.ShortcutPath,
		"RELAY_LNK_TARGET="+spec.TargetPath,
		"RELAY_LNK_ARGS="+spec.Arguments,
		"RELAY_LNK_WORKDIR="+spec.WorkingDir,
		"RELAY_LNK_ICON="+spec.IconLocation,
		"RELAY_LNK_DESC="+spec.Description,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}
