package updater

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/buildinfo"
)

const defaultAPIBase = "https://api.github.com"

type Config struct {
	Repo           string
	CurrentVersion string
	APIBaseURL     string
	HTTPClient     *http.Client
	GOOS           string
	GOARCH         string
	TargetPath     string
}

type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type ReleaseInfo struct {
	TagName     string         `json:"tag_name"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Assets      []ReleaseAsset `json:"assets"`
}

type CheckResult struct {
	Repo            string `json:"repo"`
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	ReleaseURL      string `json:"release_url,omitempty"`
	AssetName       string `json:"asset_name,omitempty"`
	AssetURL        string `json:"asset_url,omitempty"`
	ChecksumURL     string `json:"checksum_url,omitempty"`
}

type UpdateResult struct {
	CheckResult
	Updated          bool   `json:"updated"`
	TargetPath       string `json:"target_path,omitempty"`
	ChecksumVerified bool   `json:"checksum_verified"`
}

func normalizeConfig(cfg Config) Config {
	cfg.Repo = buildinfo.EffectiveRepo(cfg.Repo)
	if strings.TrimSpace(cfg.CurrentVersion) == "" {
		cfg.CurrentVersion = buildinfo.Version
	}
	if strings.TrimSpace(cfg.APIBaseURL) == "" {
		cfg.APIBaseURL = defaultAPIBase
	}
	cfg.APIBaseURL = strings.TrimRight(cfg.APIBaseURL, "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 60 * time.Second}
	}
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.GOARCH == "" {
		cfg.GOARCH = runtime.GOARCH
	}
	return cfg
}

func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	// release beats prerelease
	if pa.pre == "" && pb.pre != "" {
		return 1
	}
	if pa.pre != "" && pb.pre == "" {
		return -1
	}
	return strings.Compare(pa.pre, pb.pre)
}

type semver struct {
	nums [3]int
	pre  string
}

func parseSemver(s string) semver {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	var out semver
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		out.pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err == nil && n >= 0 {
			out.nums[i] = n
		}
	}
	return out
}

func Check(ctx context.Context, cfg Config) (CheckResult, error) {
	cfg = normalizeConfig(cfg)
	if cfg.Repo == "" || !strings.Contains(cfg.Repo, "/") {
		return CheckResult{}, fmt.Errorf("invalid GitHub repo %q (expected owner/repo)", cfg.Repo)
	}

	url := fmt.Sprintf("%s/repos/%s/releases/latest", cfg.APIBaseURL, cfg.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return CheckResult{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "relay/"+cfg.CurrentVersion)

	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return CheckResult{}, fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return CheckResult{}, fmt.Errorf("no published releases found for github.com/%s", cfg.Repo)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return CheckResult{}, fmt.Errorf("GitHub API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel ReleaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return CheckResult{}, fmt.Errorf("decode release metadata: %w", err)
	}
	if rel.TagName == "" {
		return CheckResult{}, errors.New("release metadata missing tag_name")
	}

	verNoV := strings.TrimPrefix(rel.TagName, "v")
	wantA := fmt.Sprintf("relay_%s_%s_%s.tar.gz", verNoV, cfg.GOOS, cfg.GOARCH)
	wantB := fmt.Sprintf("relay_%s_%s_%s.tar.gz", rel.TagName, cfg.GOOS, cfg.GOARCH)

	res := CheckResult{
		Repo:            cfg.Repo,
		CurrentVersion:  cfg.CurrentVersion,
		LatestVersion:   rel.TagName,
		UpdateAvailable: CompareSemver(rel.TagName, cfg.CurrentVersion) > 0,
		ReleaseURL:      rel.HTMLURL,
	}
	for _, a := range rel.Assets {
		if a.Name == wantA || a.Name == wantB {
			res.AssetName = a.Name
			res.AssetURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" {
			res.ChecksumURL = a.BrowserDownloadURL
		}
	}
	return res, nil
}

func Apply(ctx context.Context, cfg Config, force, skipChecksum bool) (UpdateResult, error) {
	cfg = normalizeConfig(cfg)
	check, err := Check(ctx, cfg)
	if err != nil {
		return UpdateResult{}, err
	}
	out := UpdateResult{CheckResult: check}
	if !check.UpdateAvailable && !force {
		return out, nil
	}
	if check.AssetURL == "" {
		return out, fmt.Errorf("release %s does not include an archive for %s/%s", check.LatestVersion, cfg.GOOS, cfg.GOARCH)
	}

	target := cfg.TargetPath
	if target == "" {
		exe, err := os.Executable()
		if err != nil {
			return out, fmt.Errorf("resolve executable path: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		target = exe
	}
	out.TargetPath = target

	archiveBytes, err := downloadBytes(ctx, cfg.HTTPClient, cfg.CurrentVersion, check.AssetURL)
	if err != nil {
		return out, fmt.Errorf("download %s: %w", check.AssetName, err)
	}

	if !skipChecksum {
		if check.ChecksumURL == "" {
			return out, errors.New("release is missing checksums.txt (re-run with --skip-checksum to bypass)")
		}
		sumBytes, err := downloadBytes(ctx, cfg.HTTPClient, cfg.CurrentVersion, check.ChecksumURL)
		if err != nil {
			return out, fmt.Errorf("download checksums.txt: %w", err)
		}
		expected, ok := findChecksum(sumBytes, check.AssetName)
		if !ok {
			return out, fmt.Errorf("checksum entry for %s not found in checksums.txt", check.AssetName)
		}
		actual := sha256Hex(archiveBytes)
		if !strings.EqualFold(actual, expected) {
			return out, fmt.Errorf("checksum mismatch for %s: got %s, want %s", check.AssetName, actual, expected)
		}
		out.ChecksumVerified = true
	}

	binName := "relay"
	if cfg.GOOS == "windows" {
		binName = "relay.exe"
	}
	binBytes, err := extractBinaryFromTarGz(archiveBytes, binName)
	if err != nil {
		return out, err
	}

	if err := atomicReplaceBinary(target, binBytes); err != nil {
		return out, err
	}
	out.Updated = true
	return out, nil
}

func downloadBytes(ctx context.Context, client *http.Client, currentVer, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "relay/"+currentVer)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func findChecksum(data []byte, filename string) (string, bool) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if filepath.Base(name) == filename {
			return fields[0], true
		}
	}
	return "", false
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func extractBinaryFromTarGz(archive []byte, binName string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("open gzip archive: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) == binName {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("binary %q not found inside archive", binName)
}

func atomicReplaceBinary(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".relay-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("write permission denied in %s (try running with sudo or moving relay to ~/.local/bin)", dir)
		}
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		cleanup()
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("permission denied replacing %s (try running with sudo or check directory permissions)", target)
		}
		return fmt.Errorf("replace binary %s: %w", target, err)
	}
	return nil
}
