package desktop

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var linuxIconSizes = []int{128, 256, 512}

func linuxDataDir(opts Options) string {
	if opts.Dir != "" {
		return opts.Dir
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" && filepath.IsAbs(xdg) {
		return xdg
	}
	if opts.HomeDir != "" {
		return filepath.Join(opts.HomeDir, ".local", "share")
	}
	return ""
}

func linuxPaths(base string) (desktopFile string, svgIcon string, pngIcons []string, all []string) {
	desktopFile = filepath.Join(base, "applications", "relay.desktop")
	svgIcon = filepath.Join(base, "icons", "hicolor", "scalable", "apps", "relay.svg")
	all = append(all, desktopFile, svgIcon)
	for _, sz := range linuxIconSizes {
		p := filepath.Join(base, "icons", "hicolor", fmt.Sprintf("%dx%d", sz, sz), "apps", "relay.png")
		pngIcons = append(pngIcons, p)
		all = append(all, p)
	}
	return desktopFile, svgIcon, pngIcons, all
}

func parseDesktopFile(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	out := make(map[string]string)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func statusLinux(opts Options) StatusInfo {
	info := StatusInfo{OS: "linux"}
	base := linuxDataDir(opts)
	if base == "" {
		info.Note = "could not determine XDG data directory"
		return info
	}
	desktopFile, svgIcon, pngIcons, all := linuxPaths(base)
	if !fileExists(desktopFile) {
		return info
	}
	kv := parseDesktopFile(desktopFile)
	info.Installed = true
	info.Path = desktopFile
	info.IconPath = svgIcon
	if !fileExists(svgIcon) && len(pngIcons) > 0 {
		info.IconPath = pngIcons[len(pngIcons)-1]
	}
	info.Paths = all
	info.Version = kv["X-Relay-Version"]
	info.Source = kv["X-Relay-Source"]

	iconsOK := fileExists(svgIcon)
	for _, p := range pngIcons {
		if !fileExists(p) {
			iconsOK = false
			break
		}
	}
	if iconsOK && info.Version == opts.Version && (info.Source == "" || samePath(info.Source, opts.BinaryPath)) {
		info.UpToDate = true
	}
	return info
}

func installLinux(opts Options) (Result, error) {
	if opts.BinaryPath == "" {
		return Result{}, errors.New("could not resolve relay binary path")
	}
	base := linuxDataDir(opts)
	if base == "" {
		return Result{}, errors.New("could not determine XDG data directory")
	}
	desktopFile, svgIcon, pngIcons, all := linuxPaths(base)
	wasInstalled := fileExists(desktopFile)

	if opts.IfInstalled && !wasInstalled {
		return Result{
			OS:     "linux",
			Action: "skipped",
			Note:   "relay.desktop is not installed",
		}, nil
	}

	if opts.DryRun {
		return Result{
			OS:      "linux",
			Action:  "dry-run",
			Path:    desktopFile,
			Paths:   all,
			Version: opts.Version,
			DryRun:  true,
		}, nil
	}

	for i, sz := range linuxIconSizes {
		if err := writeFileAtomic(pngIcons[i], AppIconPNG(sz), 0o644); err != nil {
			return Result{}, fmt.Errorf("write %dx%d icon: %w", sz, sz, err)
		}
	}
	if err := writeFileAtomic(svgIcon, AppIconSVG(), 0o644); err != nil {
		return Result{}, fmt.Errorf("write scalable icon: %w", err)
	}

	content := buildDesktopEntry(opts.BinaryPath, opts.Version)
	if err := writeFileAtomic(desktopFile, []byte(content), 0o644); err != nil {
		return Result{}, fmt.Errorf("write %s: %w", desktopFile, err)
	}

	if !opts.SkipSystemHooks && runtime.GOOS == "linux" {
		if upd, err := exec.LookPath("update-desktop-database"); err == nil {
			_ = exec.Command(upd, filepath.Join(base, "applications")).Run()
		}
		if cache, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
			_ = exec.Command(cache, "-q", "-t", "-f", filepath.Join(base, "icons", "hicolor")).Run()
		}
	}

	action := "installed"
	if wasInstalled {
		action = "updated"
	}
	return Result{
		OS:      "linux",
		Action:  action,
		Path:    desktopFile,
		Paths:   all,
		Version: opts.Version,
	}, nil
}

func uninstallLinux(opts Options) (Result, error) {
	base := linuxDataDir(opts)
	if base == "" {
		return Result{}, errors.New("could not determine XDG data directory")
	}
	desktopFile, svgIcon, pngIcons, all := linuxPaths(base)
	anyExists := false
	for _, p := range all {
		if fileExists(p) {
			anyExists = true
			break
		}
	}
	if !anyExists {
		return Result{
			OS:     "linux",
			Action: "skipped",
			Note:   "relay.desktop is not installed",
		}, nil
	}
	if opts.DryRun {
		return Result{
			OS:     "linux",
			Action: "dry-run",
			Path:   desktopFile,
			Paths:  all,
			DryRun: true,
		}, nil
	}
	var removed []string
	targets := append([]string{desktopFile, svgIcon}, pngIcons...)
	for _, p := range targets {
		if fileExists(p) {
			if err := os.Remove(p); err != nil {
				return Result{}, fmt.Errorf("remove %s: %w", p, err)
			}
			removed = append(removed, p)
		}
	}
	if !opts.SkipSystemHooks && runtime.GOOS == "linux" {
		if upd, err := exec.LookPath("update-desktop-database"); err == nil {
			_ = exec.Command(upd, filepath.Join(base, "applications")).Run()
		}
		if cache, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
			_ = exec.Command(cache, "-q", "-t", "-f", filepath.Join(base, "icons", "hicolor")).Run()
		}
	}
	return Result{
		OS:     "linux",
		Action: "removed",
		Path:   desktopFile,
		Paths:  removed,
	}, nil
}

// quoteDesktopExec quotes an executable path according to the Freedesktop Desktop Entry Spec.
func quoteDesktopExec(p string) string {
	const reserved = " \t\n\"'\\><~|&;$*?#()`"
	// Percent signs must always be escaped as %% in Exec.
	p = strings.ReplaceAll(p, "%", "%%")
	if !strings.ContainsAny(p, reserved) {
		return p
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(p); i++ {
		ch := p[i]
		if ch == '"' || ch == '`' || ch == '$' || ch == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(ch)
	}
	b.WriteByte('"')
	return b.String()
}

func buildDesktopEntry(binPath, version string) string {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Name=Relay\n")
	b.WriteString("GenericName=Agent Messaging Hub\n")
	b.WriteString("Comment=Daemonless multi-agent messaging hub and desktop workspace\n")
	if !strings.ContainsAny(binPath, " \t\n") {
		fmt.Fprintf(&b, "TryExec=%s\n", binPath)
	}
	fmt.Fprintf(&b, "Exec=%s gui\n", quoteDesktopExec(binPath))
	b.WriteString("Icon=relay\n")
	b.WriteString("Terminal=false\n")
	b.WriteString("Categories=Development;Utility;\n")
	b.WriteString("StartupWMClass=Relay\n")
	b.WriteString("StartupNotify=true\n")
	b.WriteString("Keywords=relay;agent;ai;claude;codex;chat;mcp;\n")
	fmt.Fprintf(&b, "X-Relay-Version=%s\n", version)
	fmt.Fprintf(&b, "X-Relay-Source=%s\n", binPath)
	return b.String()
}
