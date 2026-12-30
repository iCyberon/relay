package desktop

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppIconFormats(t *testing.T) {
	// PNG
	pngBytes := AppIconPNG(128)
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("AppIconPNG decode failed: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 128 || b.Dy() != 128 {
		t.Fatalf("AppIconPNG bounds = %v, want 128x128", b)
	}
	// Corners should be transparent (outer margin around squircle).
	_, _, _, cornerA := img.At(0, 0).RGBA()
	if cornerA != 0 {
		t.Fatalf("expected transparent corner pixel, got alpha=%d", cornerA)
	}
	// Center pixel should be bright phosphor green (opaque).
	r, g, b, a := img.At(64, 64).RGBA()
	if a == 0 || g <= r || g <= b {
		t.Fatalf("expected opaque green center pixel, got r=%d g=%d b=%d a=%d", r, g, b, a)
	}

	// ICNS
	icns := AppIconICNS()
	if len(icns) < 16 || string(icns[:4]) != "icns" {
		t.Fatalf("invalid ICNS header: len=%d", len(icns))
	}
	totalLen := binary.BigEndian.Uint32(icns[4:8])
	if int(totalLen) != len(icns) {
		t.Fatalf("ICNS length header=%d != actual=%d", totalLen, len(icns))
	}
	off := 8
	chunks := map[string]bool{}
	for off < len(icns) {
		if off+8 > len(icns) {
			t.Fatalf("truncated ICNS chunk header at %d", off)
		}
		typ := string(icns[off : off+4])
		clen := int(binary.BigEndian.Uint32(icns[off+4 : off+8]))
		if clen < 8 || off+clen > len(icns) {
			t.Fatalf("invalid ICNS chunk %q len=%d at %d", typ, clen, off)
		}
		payload := icns[off+8 : off+clen]
		if _, err := png.Decode(bytes.NewReader(payload)); err != nil {
			t.Fatalf("ICNS chunk %q is not valid PNG: %v", typ, err)
		}
		chunks[typ] = true
		off += clen
	}
	for _, want := range []string{"icp4", "icp5", "icp6", "ic07", "ic08", "ic09", "ic10", "ic11", "ic12", "ic13", "ic14"} {
		if !chunks[want] {
			t.Fatalf("missing ICNS chunk %q", want)
		}
	}

	// ICO
	ico := AppIconICO()
	if len(ico) < 6+16*6 {
		t.Fatalf("ICO too short: %d", len(ico))
	}
	if reserved := binary.LittleEndian.Uint16(ico[0:2]); reserved != 0 {
		t.Fatalf("ICO reserved=%d, want 0", reserved)
	}
	if typ := binary.LittleEndian.Uint16(ico[2:4]); typ != 1 {
		t.Fatalf("ICO type=%d, want 1", typ)
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if count != 6 {
		t.Fatalf("ICO count=%d, want 6", count)
	}
	saw256Zero := false
	for i := 0; i < count; i++ {
		e := ico[6+i*16 : 6+(i+1)*16]
		if e[0] == 0 && e[1] == 0 {
			saw256Zero = true
		}
		size := int(binary.LittleEndian.Uint32(e[8:12]))
		offset := int(binary.LittleEndian.Uint32(e[12:16]))
		if offset+size > len(ico) {
			t.Fatalf("ICO entry %d out of bounds", i)
		}
		if _, err := png.Decode(bytes.NewReader(ico[offset : offset+size])); err != nil {
			t.Fatalf("ICO entry %d invalid PNG: %v", i, err)
		}
	}
	if !saw256Zero {
		t.Fatal("expected 256x256 ICO entry encoded with 0x0 dimensions")
	}

	// SVG
	svg := string(AppIconSVG())
	if !strings.Contains(svg, "<svg") || !strings.Contains(svg, "</svg>") || !strings.Contains(svg, "#52FFAA") {
		t.Fatalf("unexpected SVG output: %s", svg)
	}
}

func makeFakeBinary(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDarwinInstallStatusUninstall(t *testing.T) {
	tmp := t.TempDir()
	bin := makeFakeBinary(t, tmp, "relay", "#!/bin/sh\necho v1\n")
	appsDir := filepath.Join(tmp, "Apps")

	// Not installed initially.
	st := Status(Options{OS: "darwin", Dir: appsDir, BinaryPath: bin, Version: "v0.5.0"})
	if st.Installed {
		t.Fatal("expected not installed initially")
	}

	// --if-installed skips when missing.
	res, err := Install(Options{
		OS:              "darwin",
		Dir:             appsDir,
		BinaryPath:      bin,
		Version:         "v0.5.0",
		IfInstalled:     true,
		SkipSystemHooks: true,
	})
	if err != nil || res.Action != "skipped" {
		t.Fatalf("if-installed got (%+v, %v), want skipped", res, err)
	}

	// Dry-run does not create files.
	res, err = Install(Options{
		OS:              "darwin",
		Dir:             appsDir,
		BinaryPath:      bin,
		Version:         "v0.5.0",
		DryRun:          true,
		SkipSystemHooks: true,
	})
	if err != nil || !res.DryRun || dirExists(filepath.Join(appsDir, "Relay.app")) {
		t.Fatalf("dry-run unexpected: res=%+v err=%v", res, err)
	}

	// Install creates valid bundle.
	res, err = Install(Options{
		OS:              "darwin",
		Dir:             appsDir,
		BinaryPath:      bin,
		Version:         "v0.5.0",
		SkipSystemHooks: true,
	})
	if err != nil || res.Action != "installed" {
		t.Fatalf("install failed: res=%+v err=%v", res, err)
	}
	bundle := filepath.Join(appsDir, "Relay.app")
	plistBytes, err := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("missing Info.plist: %v", err)
	}
	plist := string(plistBytes)
	if !strings.Contains(plist, "<string>com.icyberon.relay</string>") || !strings.Contains(plist, "<string>0.5.0</string>") {
		t.Fatalf("unexpected Info.plist:\n%s", plist)
	}
	if !fileExists(filepath.Join(bundle, "Contents", "Resources", "Relay.icns")) {
		t.Fatal("missing Relay.icns")
	}

	// Status reports installed & up-to-date.
	st = Status(Options{OS: "darwin", Dir: appsDir, BinaryPath: bin, Version: "v0.5.0"})
	if !st.Installed || !st.UpToDate {
		t.Fatalf("expected installed & up-to-date, got %+v", st)
	}

	// Changed binary marks outdated.
	bin2 := makeFakeBinary(t, tmp, "relay-v2", "#!/bin/sh\necho v2\n")
	st = Status(Options{OS: "darwin", Dir: appsDir, BinaryPath: bin2, Version: "v0.6.0"})
	if !st.Installed || st.UpToDate {
		t.Fatalf("expected installed & outdated, got %+v", st)
	}

	// --if-installed updates existing bundle.
	res, err = Install(Options{
		OS:              "darwin",
		Dir:             appsDir,
		BinaryPath:      bin2,
		Version:         "v0.6.0",
		IfInstalled:     true,
		SkipSystemHooks: true,
	})
	if err != nil || res.Action != "updated" {
		t.Fatalf("expected updated, got res=%+v err=%v", res, err)
	}

	// Uninstall removes Relay.app cleanly.
	res, err = Uninstall(Options{
		OS:              "darwin",
		Dir:             appsDir,
		SkipSystemHooks: true,
	})
	if err != nil || res.Action != "removed" || dirExists(bundle) {
		t.Fatalf("uninstall failed: res=%+v err=%v", res, err)
	}

	// Uninstall refuses to remove a foreign Relay.app without our marker/bundle ID.
	foreign := filepath.Join(appsDir, "Relay.app", "Contents")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "Info.plist"), []byte("<plist><string>com.other.app</string></plist>"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Uninstall(Options{OS: "darwin", Dir: appsDir, SkipSystemHooks: true})
	if err != nil || res.Action != "skipped" || !dirExists(foreign) {
		t.Fatalf("should not remove foreign Relay.app: res=%+v err=%v", res, err)
	}
}

func TestLinuxInstallStatusUninstall(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "my bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := makeFakeBinary(t, binDir, "relay", "#!/bin/sh\n")
	if resolved, err := filepath.EvalSymlinks(bin); err == nil {
		bin = resolved
	}
	dataDir := filepath.Join(tmp, "xdg-share")

	res, err := Install(Options{
		OS:              "linux",
		Dir:             dataDir,
		BinaryPath:      bin,
		Version:         "v0.5.0",
		SkipSystemHooks: true,
	})
	if err != nil || res.Action != "installed" {
		t.Fatalf("linux install failed: res=%+v err=%v", res, err)
	}

	desktopPath := filepath.Join(dataDir, "applications", "relay.desktop")
	raw, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("missing relay.desktop: %v", err)
	}
	content := string(raw)
	// Path with space must be quoted and TryExec omitted.
	if !strings.Contains(content, `Exec="`+bin+`" gui`) {
		t.Fatalf("Exec line not quoted properly:\n%s", content)
	}
	if strings.Contains(content, "TryExec=") {
		t.Fatalf("TryExec should be omitted when path contains spaces:\n%s", content)
	}
	if !fileExists(filepath.Join(dataDir, "icons", "hicolor", "scalable", "apps", "relay.svg")) {
		t.Fatal("missing scalable svg icon")
	}
	if !fileExists(filepath.Join(dataDir, "icons", "hicolor", "256x256", "apps", "relay.png")) {
		t.Fatal("missing 256x256 png icon")
	}

	st := Status(Options{OS: "linux", Dir: dataDir, BinaryPath: bin, Version: "v0.5.0"})
	if !st.Installed || !st.UpToDate {
		t.Fatalf("expected linux installed & up-to-date, got %+v", st)
	}

	stOld := Status(Options{OS: "linux", Dir: dataDir, BinaryPath: bin, Version: "v0.6.0"})
	if !stOld.Installed || stOld.UpToDate {
		t.Fatalf("expected linux outdated for v0.6.0, got %+v", stOld)
	}

	res, err = Uninstall(Options{OS: "linux", Dir: dataDir, SkipSystemHooks: true})
	if err != nil || res.Action != "removed" {
		t.Fatalf("linux uninstall failed: res=%+v err=%v", res, err)
	}
	if fileExists(desktopPath) {
		t.Fatal("relay.desktop still exists after uninstall")
	}
}

func TestWindowsInstallStatusUninstall(t *testing.T) {
	tmp := t.TempDir()
	bin := makeFakeBinary(t, tmp, "relay.exe", "MZ")
	home := filepath.Join(tmp, "home")
	appData := filepath.Join(tmp, "appdata")
	localAppData := filepath.Join(tmp, "localappdata")

	orig := createWindowsShortcutFn
	t.Cleanup(func() { createWindowsShortcutFn = orig })

	var specs []windowsShortcutSpec
	createWindowsShortcutFn = func(spec windowsShortcutSpec) error {
		specs = append(specs, spec)
		if err := os.MkdirAll(filepath.Dir(spec.ShortcutPath), 0o755); err != nil {
			return err
		}
		return os.WriteFile(spec.ShortcutPath, []byte("mock-lnk"), 0o644)
	}

	res, err := Install(Options{
		OS:              "windows",
		HomeDir:         home,
		AppDataDir:      appData,
		LocalAppDataDir: localAppData,
		BinaryPath:      bin,
		Version:         "v0.5.0",
		DesktopShortcut: true,
	})
	if err != nil || res.Action != "installed" {
		t.Fatalf("windows install failed: res=%+v err=%v", res, err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 shortcuts (Start Menu + Desktop), got %d", len(specs))
	}
	if specs[0].Arguments != "gui" || !strings.HasSuffix(specs[0].IconLocation, "Relay.ico,0") {
		t.Fatalf("unexpected shortcut spec: %+v", specs[0])
	}

	st := Status(Options{
		OS:              "windows",
		HomeDir:         home,
		AppDataDir:      appData,
		LocalAppDataDir: localAppData,
		BinaryPath:      bin,
		Version:         "v0.5.0",
	})
	if !st.Installed || !st.UpToDate {
		t.Fatalf("expected windows installed & up-to-date, got %+v", st)
	}

	res, err = Uninstall(Options{
		OS:              "windows",
		HomeDir:         home,
		AppDataDir:      appData,
		LocalAppDataDir: localAppData,
	})
	if err != nil || res.Action != "removed" {
		t.Fatalf("windows uninstall failed: res=%+v err=%v", res, err)
	}
	if fileExists(specs[0].ShortcutPath) || fileExists(specs[1].ShortcutPath) {
		t.Fatal("shortcuts still exist after uninstall")
	}
}
