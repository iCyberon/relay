package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/buildinfo"
)

const (
	AppName        = "Relay"
	BundleID       = "com.icyberon.relay"
	metaFileName   = "relay-desktop.json"
	macosBundleDir = "Relay.app"
)

// Options configures Status, Install, and Uninstall operations.
type Options struct {
	OS              string
	Version         string
	BinaryPath      string
	Dir             string // Override target directory (macOS apps dir, Linux XDG data dir, Windows shortcut dir).
	HomeDir         string
	UserOnly        bool // macOS: install to ~/Applications instead of /Applications.
	DesktopShortcut bool // Windows: also create a Desktop shortcut.
	DryRun          bool
	IfInstalled     bool // Only update if already installed; otherwise skip cleanly.
	SkipSystemHooks bool // Skip external OS commands (codesign, lsregister, update-desktop-database, etc.).

	// Windows directory overrides (primarily for testing).
	AppDataDir      string
	LocalAppDataDir string
}

// StatusInfo describes the current desktop launcher installation state.
type StatusInfo struct {
	OS        string   `json:"os"`
	Installed bool     `json:"installed"`
	UpToDate  bool     `json:"up_to_date"`
	Path      string   `json:"path,omitempty"`
	IconPath  string   `json:"icon_path,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	Version   string   `json:"version,omitempty"`
	Source    string   `json:"source_binary,omitempty"`
	Note      string   `json:"note,omitempty"`
}

// Result describes the outcome of an Install or Uninstall call.
type Result struct {
	OS      string   `json:"os"`
	Action  string   `json:"action"` // installed | updated | removed | skipped | dry-run
	Path    string   `json:"path,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Version string   `json:"version,omitempty"`
	Note    string   `json:"note,omitempty"`
	DryRun  bool     `json:"dry_run,omitempty"`
}

type installMeta struct {
	Version      string `json:"version"`
	SourceBinary string `json:"source_binary,omitempty"`
	BinarySHA256 string `json:"binary_sha256,omitempty"`
	InstalledAt  string `json:"installed_at"`
}

func normalizeOptions(opts Options) Options {
	if strings.TrimSpace(opts.OS) == "" {
		opts.OS = runtime.GOOS
	}
	if strings.TrimSpace(opts.Version) == "" {
		opts.Version = buildinfo.Version
	}
	if strings.TrimSpace(opts.HomeDir) == "" {
		opts.HomeDir, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(opts.BinaryPath) == "" {
		if exe, err := os.Executable(); err == nil {
			if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
				exe = resolved
			}
			opts.BinaryPath = exe
		}
	} else if abs, err := filepath.Abs(opts.BinaryPath); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(abs); rErr == nil {
			abs = resolved
		}
		opts.BinaryPath = abs
	}
	return opts
}

// Status reports whether a desktop launcher for Relay is installed and up to date.
func Status(opts Options) StatusInfo {
	opts = normalizeOptions(opts)
	switch opts.OS {
	case "darwin":
		return statusDarwin(opts)
	case "linux":
		return statusLinux(opts)
	case "windows":
		return statusWindows(opts)
	default:
		return StatusInfo{
			OS:   opts.OS,
			Note: fmt.Sprintf("desktop launcher setup is not supported on %s", opts.OS),
		}
	}
}

// Install creates or refreshes the desktop launcher and icon for the current OS.
func Install(opts Options) (Result, error) {
	opts = normalizeOptions(opts)
	switch opts.OS {
	case "darwin":
		return installDarwin(opts)
	case "linux":
		return installLinux(opts)
	case "windows":
		return installWindows(opts)
	default:
		return Result{}, fmt.Errorf("desktop launcher setup is not supported on %s", opts.OS)
	}
}

// Uninstall removes the desktop launcher and icon created by Install.
func Uninstall(opts Options) (Result, error) {
	opts = normalizeOptions(opts)
	switch opts.OS {
	case "darwin":
		return uninstallDarwin(opts)
	case "linux":
		return uninstallLinux(opts)
	case "windows":
		return uninstallWindows(opts)
	default:
		return Result{}, fmt.Errorf("desktop launcher setup is not supported on %s", opts.OS)
	}
}

func cleanBundleVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if v == "" {
		return "0.1.0"
	}
	// Strip git describe suffix like -dirty or -3-gabcdef for CFBundleShortVersionString sanity
	// only if it's empty after trimming; otherwise keep full semantic tag without leading 'v'.
	return v
}

func makeInstallMeta(opts Options, binSHA string) installMeta {
	return installMeta{
		Version:      opts.Version,
		SourceBinary: opts.BinaryPath,
		BinarySHA256: binSHA,
		InstalledAt:  time.Now().UTC().Format(time.RFC3339),
	}
}

func readInstallMeta(path string) (installMeta, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return installMeta{}, false
	}
	var m installMeta
	if err := json.Unmarshal(b, &m); err != nil {
		return installMeta{}, false
	}
	return m, true
}

func writeInstallMeta(path string, m installMeta) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return writeFileAtomic(path, b, 0o644)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".relay-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	if src == "" {
		return errors.New("source binary path is empty")
	}
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat source binary %s: %w", src, err)
	}
	if dstInfo, err := os.Stat(dst); err == nil && os.SameFile(srcInfo, dstInfo) {
		return nil
	}

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(dir, ".relay-bin-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		cleanup()
		return err
	}
	return nil
}

func dirWritable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".relay-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
