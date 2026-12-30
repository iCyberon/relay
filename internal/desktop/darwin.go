package desktop

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const lsregisterPath = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

func darwinCandidateBundles(opts Options) []string {
	if opts.Dir != "" {
		return []string{filepath.Join(opts.Dir, macosBundleDir)}
	}
	userApp := ""
	if opts.HomeDir != "" {
		userApp = filepath.Join(opts.HomeDir, "Applications", macosBundleDir)
	}
	if opts.UserOnly {
		if userApp != "" {
			return []string{userApp}
		}
		return nil
	}
	out := []string{filepath.Join("/Applications", macosBundleDir)}
	if userApp != "" {
		out = append(out, userApp)
	}
	return out
}

func isRelayBundle(bundlePath string) bool {
	if !dirExists(bundlePath) {
		return false
	}
	if fileExists(filepath.Join(bundlePath, "Contents", "Resources", metaFileName)) {
		return true
	}
	plistPath := filepath.Join(bundlePath, "Contents", "Info.plist")
	b, err := os.ReadFile(plistPath)
	if err != nil {
		return false
	}
	return strings.Contains(string(b), BundleID)
}

func statusDarwin(opts Options) StatusInfo {
	info := StatusInfo{OS: "darwin"}
	for _, bundle := range darwinCandidateBundles(opts) {
		if !isRelayBundle(bundle) {
			continue
		}
		exePath := filepath.Join(bundle, "Contents", "MacOS", "relay")
		iconPath := filepath.Join(bundle, "Contents", "Resources", "Relay.icns")
		metaPath := filepath.Join(bundle, "Contents", "Resources", metaFileName)
		meta, _ := readInstallMeta(metaPath)

		info.Installed = true
		info.Path = bundle
		if fileExists(iconPath) {
			info.IconPath = iconPath
		}
		info.Paths = []string{bundle, exePath, iconPath}
		info.Version = meta.Version
		info.Source = meta.SourceBinary

		if !fileExists(exePath) {
			info.UpToDate = false
			info.Note = "bundle executable missing"
			return info
		}

		// Compare SHA-256 with the running binary when available; fall back to version match.
		if opts.BinaryPath != "" {
			if curSHA, err := fileSHA256(opts.BinaryPath); err == nil {
				if meta.BinarySHA256 != "" && strings.EqualFold(curSHA, meta.BinarySHA256) {
					info.UpToDate = true
					return info
				}
				if bundleSHA, err := fileSHA256(exePath); err == nil && strings.EqualFold(curSHA, bundleSHA) {
					info.UpToDate = true
					return info
				}
			}
		}
		if meta.Version != "" && meta.Version == opts.Version && fileExists(iconPath) {
			info.UpToDate = true
		}
		return info
	}
	return info
}

func installDarwin(opts Options) (Result, error) {
	if opts.BinaryPath == "" {
		return Result{}, errors.New("could not resolve relay binary path")
	}
	if !fileExists(opts.BinaryPath) {
		return Result{}, fmt.Errorf("relay binary not found at %s", opts.BinaryPath)
	}

	var targetBundle string
	var note string
	wasInstalled := false

	if opts.IfInstalled {
		st := statusDarwin(opts)
		if !st.Installed {
			return Result{
				OS:     "darwin",
				Action: "skipped",
				Note:   "Relay.app is not installed",
			}, nil
		}
		targetBundle = st.Path
		wasInstalled = true
	} else if opts.Dir != "" {
		targetBundle = filepath.Join(opts.Dir, macosBundleDir)
		wasInstalled = isRelayBundle(targetBundle)
	} else if opts.UserOnly {
		if opts.HomeDir == "" {
			return Result{}, errors.New("could not resolve home directory for ~/Applications")
		}
		targetBundle = filepath.Join(opts.HomeDir, "Applications", macosBundleDir)
		wasInstalled = isRelayBundle(targetBundle)
	} else {
		sysDir := "/Applications"
		if dirWritable(sysDir) {
			targetBundle = filepath.Join(sysDir, macosBundleDir)
		} else if opts.HomeDir != "" {
			targetBundle = filepath.Join(opts.HomeDir, "Applications", macosBundleDir)
			note = "/Applications is not writable; installed to ~/Applications instead"
		} else {
			return Result{}, errors.New("/Applications is not writable and home directory could not be resolved")
		}
		wasInstalled = isRelayBundle(targetBundle)
	}

	contentsDir := filepath.Join(targetBundle, "Contents")
	macOSDir := filepath.Join(contentsDir, "MacOS")
	resDir := filepath.Join(contentsDir, "Resources")
	exePath := filepath.Join(macOSDir, "relay")
	plistPath := filepath.Join(contentsDir, "Info.plist")
	iconPath := filepath.Join(resDir, "Relay.icns")
	metaPath := filepath.Join(resDir, metaFileName)

	if opts.DryRun {
		return Result{
			OS:      "darwin",
			Action:  "dry-run",
			Path:    targetBundle,
			Paths:   []string{targetBundle, exePath, plistPath, iconPath, metaPath},
			Version: opts.Version,
			Note:    note,
			DryRun:  true,
		}, nil
	}

	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create app bundle directory %s: %w", macOSDir, err)
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create app bundle resources %s: %w", resDir, err)
	}

	if err := copyFileAtomic(opts.BinaryPath, exePath, 0o755); err != nil {
		return Result{}, fmt.Errorf("copy relay binary into bundle: %w", err)
	}

	plist := buildInfoPlist(opts.Version)
	if err := writeFileAtomic(plistPath, []byte(plist), 0o644); err != nil {
		return Result{}, fmt.Errorf("write Info.plist: %w", err)
	}

	icns := AppIconICNS()
	if err := writeFileAtomic(iconPath, icns, 0o644); err != nil {
		return Result{}, fmt.Errorf("write Relay.icns: %w", err)
	}

	binSHA, _ := fileSHA256(exePath)
	if err := writeInstallMeta(metaPath, makeInstallMeta(opts, binSHA)); err != nil {
		return Result{}, fmt.Errorf("write bundle metadata: %w", err)
	}

	if !opts.SkipSystemHooks && runtime.GOOS == "darwin" {
		// Ad-hoc sign so macOS Gatekeeper/LaunchServices accept the updated bundle cleanly.
		if codesign, err := exec.LookPath("codesign"); err == nil {
			_ = exec.Command(codesign, "--force", "--deep", "--sign", "-", targetBundle).Run()
		}
		if fileExists(lsregisterPath) {
			_ = exec.Command(lsregisterPath, "-f", targetBundle).Run()
		}
		now := time.Now()
		_ = os.Chtimes(targetBundle, now, now)
	}

	action := "installed"
	if wasInstalled {
		action = "updated"
	}
	return Result{
		OS:      "darwin",
		Action:  action,
		Path:    targetBundle,
		Paths:   []string{targetBundle, exePath, plistPath, iconPath},
		Version: opts.Version,
		Note:    note,
	}, nil
}

func uninstallDarwin(opts Options) (Result, error) {
	var targets []string
	for _, bundle := range darwinCandidateBundles(opts) {
		if isRelayBundle(bundle) {
			targets = append(targets, bundle)
		}
	}
	if len(targets) == 0 {
		return Result{
			OS:     "darwin",
			Action: "skipped",
			Note:   "Relay.app is not installed",
		}, nil
	}

	if opts.DryRun {
		return Result{
			OS:     "darwin",
			Action: "dry-run",
			Path:   targets[0],
			Paths:  targets,
			DryRun: true,
		}, nil
	}

	for _, bundle := range targets {
		if !opts.SkipSystemHooks && runtime.GOOS == "darwin" && fileExists(lsregisterPath) {
			_ = exec.Command(lsregisterPath, "-u", bundle).Run()
		}
		if err := os.RemoveAll(bundle); err != nil {
			return Result{}, fmt.Errorf("remove %s: %w", bundle, err)
		}
	}
	return Result{
		OS:     "darwin",
		Action: "removed",
		Path:   targets[0],
		Paths:  targets,
	}, nil
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func buildInfoPlist(version string) string {
	shortVer := cleanBundleVersion(version)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>%s</string>
	<key>CFBundleExecutable</key>
	<string>relay</string>
	<key>CFBundleIconFile</key>
	<string>Relay.icns</string>
	<key>CFBundleIdentifier</key>
	<string>%s</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>%s</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>%s</string>
	<key>CFBundleVersion</key>
	<string>%s</string>
	<key>LSMinimumSystemVersion</key>
	<string>12.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSSupportsAutomaticGraphicsSwitching</key>
	<true/>
</dict>
</plist>
`, xmlEscape(AppName), xmlEscape(BundleID), xmlEscape(AppName), xmlEscape(shortVer), xmlEscape(shortVer))
}
