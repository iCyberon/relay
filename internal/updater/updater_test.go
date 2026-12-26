package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0-dev", "0.1.0", -1},
		{"v0.1.0", "0.1.0", 0},
		{"0.1.0", "0.1.1", -1},
		{"0.2.0", "0.10.0", -1},
		{"v1.2.3", "v1.2.2", 1},
		{"v2.0.0", "v1.9.9", 1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func makeMockTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	if err := tw.WriteHeader(&tar.Header{
		Name: name,
		Mode: 0o755,
		Size: int64(len(content)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckAndApplyWithChecksumVerification(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho relay-updated-v0.2.0\n")
	archiveName := "relay_0.2.0_darwin_arm64.tar.gz"
	archive := makeMockTarGz(t, "relay", newBin)
	goodSum := sha256Hex(archive)
	badSum := strings.Repeat("0", 64)

	checksumContent := fmt.Sprintf("%s  %s\n", goodSum, archiveName)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/test/relay/releases/latest":
			_ = json.NewEncoder(w).Encode(ReleaseInfo{
				TagName: "v0.2.0",
				HTMLURL: "https://example.com/release/v0.2.0",
				Assets: []ReleaseAsset{
					{Name: archiveName, BrowserDownloadURL: srv.URL + "/download/" + archiveName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + archiveName:
			_, _ = w.Write(archive)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumContent))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "relay")
	orig := []byte("#!/bin/sh\necho old\n")
	if err := os.WriteFile(target, orig, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		Repo:           "test/relay",
		CurrentVersion: "0.1.0",
		APIBaseURL:     srv.URL,
		GOOS:           "darwin",
		GOARCH:         "arm64",
		TargetPath:     target,
	}

	chk, err := Check(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !chk.UpdateAvailable || chk.LatestVersion != "v0.2.0" || chk.AssetName != archiveName {
		t.Fatalf("unexpected Check result: %+v", chk)
	}

	checksumContent = fmt.Sprintf("%s  %s\n", badSum, archiveName)
	if _, err := Apply(context.Background(), cfg, false, false); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	gotOrig, _ := os.ReadFile(target)
	if !bytes.Equal(gotOrig, orig) {
		t.Fatal("original binary was modified on checksum mismatch")
	}

	checksumContent = fmt.Sprintf("%s  %s\n", goodSum, archiveName)
	res, err := Apply(context.Background(), cfg, false, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !res.Updated || !res.ChecksumVerified {
		t.Fatalf("unexpected Apply result: %+v", res)
	}
	gotNew, _ := os.ReadFile(target)
	if !bytes.Equal(gotNew, newBin) {
		t.Fatalf("unexpected binary contents: %q", string(gotNew))
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("expected mode 0755, got %v", info.Mode().Perm())
	}
}
