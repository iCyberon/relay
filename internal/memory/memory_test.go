package memory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icyberon/relay/internal/store"
)

func TestRelayMDAndSupersede(t *testing.T) {
	ctx := context.Background()
	st := store.New(t.TempDir())
	room := store.RoomMeta{ID: "room-auth", Name: "auth", Dir: t.TempDir()}
	cfg := st.LoadConfig()
	cfg.Memory = store.MemoryConfig{Onboarded: true, Mode: ModeRelayMD, WriteTarget: WriteRelayMD}
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	b := Open(st, room, t.TempDir())
	n, err := b.Save(ctx, SaveRequest{
		Title:  "Ed25519 key rotation",
		Body:   "Read keys from JWKS cache with 5m TTL.",
		Paths:  []string{"internal/auth/**"},
		Tags:   []string{"auth", "jwt"},
		Author: "claude",
	})
	if err != nil || n.Rev != 1 {
		t.Fatalf("save failed: %+v err=%v", n, err)
	}

	if _, err := b.Save(ctx, SaveRequest{ID: n.ID, Title: "x", Body: "y", ExpectedRev: 9}); !errors.Is(err, ErrRevConflict) {
		t.Fatalf("expected ErrRevConflict, got %v", err)
	}

	n2, err := b.Save(ctx, SaveRequest{ID: n.ID, Body: "Verified with -race.", Author: "codex", Append: true})
	if err != nil || n2.Rev != 2 || !strings.Contains(n2.Body, "Verified with -race") {
		t.Fatalf("append failed: %+v err=%v", n2, err)
	}

	oldN, newN, err := b.Supersede(ctx, n.ID, SaveRequest{
		ID:     "jwks-v2",
		Title:  "Ed25519 rotation v2",
		Body:   "TTL reduced to 2m.",
		Author: "claude",
	})
	if err != nil || oldN.Status != StatusSuperseded || oldN.SupersededBy != newN.ID {
		t.Fatalf("supersede failed: old=%+v new=%+v err=%v", oldN, newN, err)
	}

	recalled, err := b.Recall(ctx, RecallQuery{Path: "internal/auth/jwt.go"})
	if err != nil || len(recalled) != 1 || recalled[0].ID != "jwks-v2" {
		t.Fatalf("expected only active jwks-v2 for path recall, got %+v err=%v", recalled, err)
	}

	digest, count, err := b.Digest(ctx)
	if err != nil || count != 1 || !strings.Contains(digest, "jwks-v2") {
		t.Fatalf("unexpected digest: count=%d err=%v\n%s", count, err, digest)
	}
}

func TestFolderAdapterSafetyAndAppend(t *testing.T) {
	ctx := context.Background()
	vault := t.TempDir()
	existing := filepath.Join(vault, "deploy.md")
	if err := os.WriteFile(existing, []byte("# Deploy\n\nAlways drain connections first.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fa := NewFolderAdapter(vault)
	if _, err := fa.Save(ctx, SaveRequest{ID: "deploy", Title: "Deploy", Body: "overwrite"}); !errors.Is(err, ErrExists) {
		t.Fatalf("expected ErrExists without --force, got %v", err)
	}
	if _, err := fa.Save(ctx, SaveRequest{ID: "deploy", Body: "Check canary metrics.", Author: "claude", Append: true}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	data, _ := os.ReadFile(existing)
	if !strings.Contains(string(data), "Always drain") || !strings.Contains(string(data), "Check canary metrics.") {
		t.Fatalf("expected original content preserved + appended note: %s", data)
	}
	if _, err := fa.Save(ctx, SaveRequest{ID: "deploy", Title: "Deploy v2", Body: "replaced", Force: true}); err != nil {
		t.Fatalf("force overwrite failed: %v", err)
	}
	data, _ = os.ReadFile(existing)
	if !strings.Contains(string(data), "replaced") {
		t.Fatalf("expected force overwrite content: %s", data)
	}
}

func TestHarnessBridgeAndCommandAdapterAndLint(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	home := t.TempDir()

	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Rules\nUse go test -race ./...\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rulesDir := filepath.Join(repo, ".cursor", "rules")
	_ = os.MkdirAll(rulesDir, 0o755)
	_ = os.WriteFile(filepath.Join(rulesDir, "api.mdc"), []byte("---\ndescription: API conventions\nglobs: [internal/api/**]\n---\nReturn structured errors.\n"), 0o644)

	claudeMem := filepath.Join(home, ".claude", "projects", encodeClaudeProjectDir(repo), "memory")
	_ = os.MkdirAll(claudeMem, 0o755)
	_ = os.WriteFile(filepath.Join(claudeMem, "MEMORY.md"), []byte("# Auto Memory\nNever touch generated schemas.\n"), 0o644)

	st := store.New(t.TempDir())
	room := store.RoomMeta{ID: "room-bridge", Name: "bridge", Dir: repo}
	cfg := st.LoadConfig()
	cfg.Memory = store.MemoryConfig{
		Onboarded:       true,
		Mode:            ModeBridge,
		WriteTarget:     WriteRelayMD,
		BridgeHarnesses: true,
		RecallCmd:       `printf '[{"id":"ext-1","title":"External fact","body":"from mem0","summary":"external"}]'`,
		SaveCmd:         `cat >/dev/null && printf '{"id":"ext-saved","title":"Saved ext","body":"ok"}'`,
	}
	_ = st.SaveConfig(cfg)

	detected := DetectExisting(repo, home)
	if len(detected) != 3 {
		t.Fatalf("expected 3 detected harness sources, got %+v", detected)
	}

	b := Open(st, room, home)
	if _, err := b.harness.Save(ctx, SaveRequest{Title: "x", Body: "y"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("expected harness adapter read-only, got %v", err)
	}

	notes, err := b.Recall(ctx, RecallQuery{Path: "internal/api/handler.go"})
	if err != nil || len(notes) == 0 || notes[0].Source != "cursor-rules" {
		t.Fatalf("expected cursor-rules ranked first for path recall, got %+v err=%v", notes, err)
	}

	ext, err := b.Recall(ctx, RecallQuery{Query: "external"})
	if err != nil || len(ext) == 0 || ext[0].ID != "ext-1" {
		t.Fatalf("expected command adapter result, got %+v err=%v", ext, err)
	}

	cmdAd := NewCommandAdapter("bridge", repo, cfg.Memory.RecallCmd, cfg.Memory.SaveCmd)
	saved, err := cmdAd.Save(ctx, SaveRequest{Title: "Saved ext", Body: "ok"})
	if err != nil || saved.ID != "ext-saved" {
		t.Fatalf("command save failed: %+v err=%v", saved, err)
	}

	_, _ = b.Save(ctx, SaveRequest{
		Title: "Missing file ref",
		Body:  "stale path check",
		Paths: []string{"does/not/exist.go"},
	})
	issues, err := b.Lint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundMissing := false
	for _, iss := range issues {
		if iss.Code == "missing_path" {
			foundMissing = true
			break
		}
	}
	if !foundMissing {
		t.Fatalf("expected missing_path lint issue, got %+v", issues)
	}

	p := filepath.Join(b.relayMD.Dir, "notes", "old.md")
	old := Note{ID: "old", Title: "Old note", Body: "old body", Source: "relay-md", Status: StatusActive, Rev: 1, UpdatedAt: time.Now().UTC().Add(-120 * 24 * time.Hour)}
	_ = writeFileAtomic(p, []byte(formatMarkdownNote(old)))
	issues, _ = b.Lint(ctx)
	foundStale := false
	for _, iss := range issues {
		if iss.Code == "stale_note" && iss.NoteID == "old" {
			foundStale = true
			break
		}
	}
	if !foundStale {
		t.Fatalf("expected stale_note lint issue, got %+v", issues)
	}
}
