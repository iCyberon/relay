package memory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

const (
	defaultDigestLines = 80
	maxDigestLines     = 150
	defaultDigestBytes = 8192
	maxDigestBytes     = 16384
)

type Bridge struct {
	Store       *store.Store
	Room        store.RoomMeta
	Config      store.MemoryConfig
	HomeDir     string
	ProjectSlug string

	relayMD *RelayMDAdapter
	folder  *FolderAdapter
	harness *HarnessAdapter
	command *CommandAdapter
}

func Open(st *store.Store, room store.RoomMeta, homeDir string) *Bridge {
	cfg := st.LoadConfig().Memory
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	slug := projectSlug(room)
	mode := NormalizeMode(cfg.Mode)
	writeTarget := NormalizeWriteTarget(cfg.WriteTarget)

	b := &Bridge{
		Store:       st,
		Room:        room,
		Config:      cfg,
		HomeDir:     homeDir,
		ProjectSlug: slug,
		relayMD:     NewRelayMDAdapter(st.BaseDir, slug),
	}
	if cfg.FolderPath != "" {
		b.folder = NewFolderAdapter(cfg.FolderPath)
	}
	if mode == ModeBridge && (cfg.BridgeHarnesses || !cfg.Onboarded) {
		b.harness = NewHarnessAdapter(room.Dir, homeDir)
	}
	if cfg.RecallCmd != "" || cfg.SaveCmd != "" || writeTarget == WriteCommand {
		b.command = NewCommandAdapter(slug, room.Dir, cfg.RecallCmd, cfg.SaveCmd)
	}
	return b
}

func DetectExisting(projectDir, homeDir string) []SourceInfo {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	ha := NewHarnessAdapter(projectDir, homeDir)
	var out []SourceInfo
	for _, f := range ha.discoveredFiles() {
		out = append(out, SourceInfo{
			Name:      f.source,
			Kind:      "harness",
			Path:      f.path,
			ReadOnly:  true,
			Detected:  true,
			NoteCount: 1,
		})
	}
	return out
}

func (b *Bridge) Enabled() bool {
	return NormalizeMode(b.Config.Mode) != ModeDisabled
}

func (b *Bridge) Sources() []SourceInfo {
	var out []SourceInfo
	out = append(out, b.relayMD.Info())
	if b.folder != nil {
		out = append(out, b.folder.Info())
	}
	if b.harness != nil {
		out = append(out, b.harness.Info())
	}
	if b.command != nil {
		out = append(out, b.command.Info())
	}
	return out
}

func (b *Bridge) readAdapters() []Adapter {
	if !b.Enabled() {
		return nil
	}
	var out []Adapter
	out = append(out, b.relayMD)
	if b.folder != nil && NormalizeMode(b.Config.Mode) == ModeBridge {
		out = append(out, b.folder)
	}
	if b.harness != nil && NormalizeMode(b.Config.Mode) == ModeBridge {
		out = append(out, b.harness)
	}
	return out
}

func (b *Bridge) writeAdapter() (Adapter, error) {
	if !b.Enabled() {
		return nil, ErrReadOnly
	}
	switch NormalizeWriteTarget(b.Config.WriteTarget) {
	case WriteRelayMD:
		return b.relayMD, nil
	case WriteFolder:
		if b.folder == nil {
			return nil, fmt.Errorf("%w: folder_path is not configured", ErrReadOnly)
		}
		return b.folder, nil
	case WriteCommand:
		if b.command == nil || b.command.SaveCmd == "" {
			return nil, fmt.Errorf("%w: save_cmd is not configured", ErrReadOnly)
		}
		return b.command, nil
	default:
		return nil, ErrReadOnly
	}
}

func (b *Bridge) Recall(ctx context.Context, q RecallQuery) ([]Note, error) {
	if !b.Enabled() {
		return nil, nil
	}
	var all []Note
	for _, ad := range b.readAdapters() {
		notes, err := ad.List(ctx)
		if err != nil {
			continue
		}
		all = append(all, notes...)
	}
	if b.command != nil && b.command.RecallCmd != "" && NormalizeMode(b.Config.Mode) == ModeBridge {
		if notes, err := b.command.Recall(ctx, q); err == nil {
			all = append(all, notes...)
		}
	}

	seen := map[string]bool{}
	tokens := tokenize(q.Query)
	type scored struct {
		note  Note
		score int
	}
	var ranked []scored
	for _, n := range all {
		if !q.IncludeSuperseded && n.Status == StatusSuperseded {
			continue
		}
		key := n.Source + ":" + n.ID + ":" + n.FilePath
		if seen[key] {
			continue
		}
		seen[key] = true

		score := 0
		if q.Path != "" {
			matched := false
			for _, pat := range n.Paths {
				if matchPathGlob(pat, q.Path) {
					matched = true
					break
				}
			}
			if matched {
				score += 50
			} else if strings.Contains(strings.ToLower(n.FilePath), strings.ToLower(filepath.Base(q.Path))) {
				score += 15
			}
		}
		if len(q.Tags) > 0 {
			for _, qt := range q.Tags {
				for _, nt := range n.Tags {
					if strings.EqualFold(qt, nt) {
						score += 15
						break
					}
				}
			}
		}
		if len(tokens) > 0 {
			titleL := strings.ToLower(n.Title)
			sumL := strings.ToLower(n.Summary)
			bodyL := strings.ToLower(n.Body)
			hits := 0
			for _, tok := range tokens {
				if strings.Contains(titleL, tok) {
					score += 20
					hits++
				} else if strings.Contains(sumL, tok) {
					score += 12
					hits++
				} else if strings.Contains(bodyL, tok) {
					score += 8
					hits++
				}
			}
			if hits == 0 && q.Path == "" && len(q.Tags) == 0 {
				continue
			}
		}
		if q.Path != "" && len(tokens) == 0 && len(q.Tags) == 0 && score == 0 {
			continue
		}
		if len(q.Tags) > 0 && len(tokens) == 0 && q.Path == "" && score == 0 {
			continue
		}
		if n.Source == "relay-md" {
			score += 2
		}
		ranked = append(ranked, scored{note: n, score: score})
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].note.UpdatedAt.After(ranked[j].note.UpdatedAt)
	})

	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]Note, len(ranked))
	for i, r := range ranked {
		out[i] = r.note
	}
	return out, nil
}

func (b *Bridge) Digest(ctx context.Context) (string, int, error) {
	if !b.Enabled() {
		return "", 0, nil
	}
	notes, err := b.Recall(ctx, RecallQuery{Limit: 100})
	if err != nil || len(notes) == 0 {
		return "", 0, err
	}
	maxLines := b.Config.MaxDigestLines
	if maxLines <= 0 {
		maxLines = defaultDigestLines
	}
	if maxLines > maxDigestLines {
		maxLines = maxDigestLines
	}
	maxBytes := b.Config.MaxDigestBytes
	if maxBytes <= 0 {
		maxBytes = defaultDigestBytes
	}
	if maxBytes > maxDigestBytes {
		maxBytes = maxDigestBytes
	}

	var buf strings.Builder
	lines := 0
	count := 0
	header := fmt.Sprintf("# Shared Memory Digest (%s)\n", b.ProjectSlug)
	buf.WriteString(header)
	lines++
	for _, n := range notes {
		if lines >= maxLines {
			break
		}
		extra := ""
		if len(n.Paths) > 0 {
			extra = " [" + strings.Join(n.Paths, ",") + "]"
		}
		line := fmt.Sprintf("- [%s] `%s` **%s**%s: %s\n", n.Source, n.ID, n.Title, extra, clip(n.Summary, 88))
		if buf.Len()+len(line) > maxBytes {
			break
		}
		buf.WriteString(line)
		lines++
		count++
	}
	return strings.TrimRight(buf.String(), "\n"), count, nil
}

func (b *Bridge) Save(ctx context.Context, req SaveRequest) (Note, error) {
	ad, err := b.writeAdapter()
	if err != nil {
		return Note{}, err
	}
	return ad.Save(ctx, req)
}

func (b *Bridge) Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error) {
	ad, err := b.writeAdapter()
	if err != nil {
		return Note{}, Note{}, err
	}
	return ad.Supersede(ctx, oldID, req)
}

func (b *Bridge) Lint(ctx context.Context) ([]LintIssue, error) {
	var issues []LintIssue
	idxPath := filepath.Join(b.relayMD.Dir, indexFileName)
	if data, err := os.ReadFile(idxPath); err == nil {
		if n := len(strings.Split(string(data), "\n")); n > relayIndexMaxLines {
			issues = append(issues, LintIssue{
				Severity: "warn",
				Code:     "index_oversized",
				Source:   "relay-md",
				Message:  fmt.Sprintf("INDEX.md has %d lines (cap %d)", n, relayIndexMaxLines),
			})
		}
	}

	notes, err := b.Recall(ctx, RecallQuery{IncludeSuperseded: true, Limit: 500})
	if err != nil {
		return issues, err
	}
	titles := map[string]string{}
	now := time.Now().UTC()
	for _, n := range notes {
		if n.Status == StatusSuperseded {
			continue
		}
		tl := strings.ToLower(strings.TrimSpace(n.Title))
		if prev, ok := titles[tl]; ok && tl != "" {
			issues = append(issues, LintIssue{
				Severity: "warn",
				Code:     "duplicate_title",
				Source:   n.Source,
				NoteID:   n.ID,
				Message:  fmt.Sprintf("title %q also appears in %s", n.Title, prev),
			})
		} else if tl != "" {
			titles[tl] = n.Source + ":" + n.ID
		}
		if b.Room.Dir != "" {
			for _, pat := range n.Paths {
				if strings.ContainsAny(pat, "*?[") {
					continue
				}
				full := filepath.Join(b.Room.Dir, pat)
				if _, err := os.Stat(full); err != nil {
					issues = append(issues, LintIssue{
						Severity: "warn",
						Code:     "missing_path",
						Source:   n.Source,
						NoteID:   n.ID,
						Message:  fmt.Sprintf("referenced path %q not found", pat),
					})
				}
			}
		}
		if !n.UpdatedAt.IsZero() && now.Sub(n.UpdatedAt) > 90*24*time.Hour && n.Source == "relay-md" {
			issues = append(issues, LintIssue{
				Severity: "info",
				Code:     "stale_note",
				Source:   n.Source,
				NoteID:   n.ID,
				Message:  fmt.Sprintf("not updated since %s", n.UpdatedAt.Format("2006-01-02")),
			})
		}
	}
	return issues, nil
}

func tokenize(s string) []string {
	fields := strings.Fields(strings.ToLower(s))
	var out []string
	for _, f := range fields {
		f = strings.Trim(f, ",.;:!?\"'`()[]{}")
		if len(f) >= 2 {
			out = append(out, f)
		}
	}
	return out
}
