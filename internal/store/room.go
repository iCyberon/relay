package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var nonSlugRE = regexp.MustCompile(`[^a-z0-9_-]+`)

func DefaultStoreDir() string {
	if v := strings.TrimSpace(os.Getenv("RELAY_STORE")); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), "relay")
	}
	return filepath.Join("/tmp", "relay")
}

func DefaultPeerTTL() time.Duration {
	if v := strings.TrimSpace(os.Getenv("RELAY_PEER_TTL")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 15 * time.Minute
}

func DefaultPingAfter() time.Duration {
	if v := strings.TrimSpace(os.Getenv("RELAY_PING_AFTER")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 10 * time.Minute
}

func DefaultPingGrace() time.Duration {
	if v := strings.TrimSpace(os.Getenv("RELAY_PING_GRACE")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 5 * time.Minute
}

func ResolveRoom(roomFlag, dirFlag string) (RoomMeta, error) {
	roomFlag = strings.TrimSpace(roomFlag)
	if roomFlag != "" {
		slug := sanitizeSlug(roomFlag)
		if slug == "" {
			return RoomMeta{}, fmt.Errorf("invalid room name %q", roomFlag)
		}
		return RoomMeta{
			ID:        "room-" + slug,
			Name:      roomFlag,
			CreatedAt: time.Now().UTC(),
		}, nil
	}

	dirFlag = strings.TrimSpace(dirFlag)
	if dirFlag == "" || dirFlag == "." {
		cwd, err := os.Getwd()
		if err != nil {
			return RoomMeta{}, fmt.Errorf("get working directory: %w", err)
		}
		dirFlag = cwd
	}

	abs, err := filepath.Abs(dirFlag)
	if err != nil {
		return RoomMeta{}, fmt.Errorf("resolve directory %q: %w", dirFlag, err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}

	root := findGitRoot(abs)
	if root == "" {
		root = abs
	}

	base := filepath.Base(root)
	slug := sanitizeSlug(base)
	if slug == "" {
		slug = "workspace"
	}
	sum := sha256.Sum256([]byte(root))
	hash := hex.EncodeToString(sum[:])[:6]

	return RoomMeta{
		ID:        fmt.Sprintf("%s-%s", slug, hash),
		Name:      base,
		Dir:       root,
		CreatedAt: time.Now().UTC(),
	}, nil
}

func findGitRoot(start string) string {
	dir := start
	for {
		candidate := filepath.Join(dir, ".git")
		if _, err := os.Stat(candidate); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = nonSlugRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-_")
	}
	return s
}

func sanitizePeerID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = nonSlugRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-_")
	}
	return s
}
