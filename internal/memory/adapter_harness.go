package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

type HarnessAdapter struct {
	ProjectDir string
	HomeDir    string
}

func NewHarnessAdapter(projectDir, homeDir string) *HarnessAdapter {
	return &HarnessAdapter{
		ProjectDir: strings.TrimSpace(projectDir),
		HomeDir:    strings.TrimSpace(homeDir),
	}
}

func encodeClaudeProjectDir(dir string) string {
	abs := dir
	if a, err := filepath.Abs(dir); err == nil {
		abs = a
	}
	return strings.ReplaceAll(filepath.ToSlash(abs), "/", "-")
}

func (a *HarnessAdapter) discoveredFiles() []struct {
	path   string
	source string
} {
	var out []struct {
		path   string
		source string
	}
	addIfFile := func(p, src string) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() <= maxFolderFileLen {
			out = append(out, struct {
				path   string
				source string
			}{path: p, source: src})
		}
	}
	addGlob := func(dir, ext, src string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ext) {
				continue
			}
			addIfFile(filepath.Join(dir, ent.Name()), src)
		}
	}

	if a.ProjectDir != "" {
		addIfFile(filepath.Join(a.ProjectDir, "AGENTS.md"), "agents-md")
		addIfFile(filepath.Join(a.ProjectDir, "CLAUDE.md"), "claude-md")
		addIfFile(filepath.Join(a.ProjectDir, "GEMINI.md"), "gemini-md")
		addGlob(filepath.Join(a.ProjectDir, ".claude", "rules"), ".md", "claude-rules")
		addGlob(filepath.Join(a.ProjectDir, ".cursor", "rules"), ".mdc", "cursor-rules")
	}
	if a.HomeDir != "" && a.ProjectDir != "" {
		encoded := encodeClaudeProjectDir(a.ProjectDir)
		memDir := filepath.Join(a.HomeDir, ".claude", "projects", encoded, "memory")
		addGlob(memDir, ".md", "claude-auto")
	}
	return out
}

func (a *HarnessAdapter) Info() SourceInfo {
	files := a.discoveredFiles()
	return SourceInfo{
		Name:      "harness-native",
		Kind:      "harness",
		Path:      a.ProjectDir,
		ReadOnly:  true,
		Detected:  len(files) > 0,
		NoteCount: len(files),
	}
}

func (a *HarnessAdapter) List(ctx context.Context) ([]Note, error) {
	files := a.discoveredFiles()
	var out []Note
	for _, f := range files {
		b, err := os.ReadFile(f.path)
		if err != nil {
			continue
		}
		n := parseMarkdownNote(string(b), f.path, f.source)
		if n.UpdatedAt.IsZero() {
			if fi, err := os.Stat(f.path); err == nil {
				n.UpdatedAt = fi.ModTime().UTC()
			}
		}
		out = append(out, n)
	}
	return out, nil
}

func (a *HarnessAdapter) Get(ctx context.Context, id string) (Note, error) {
	notes, _ := a.List(ctx)
	slug := slugify(id)
	for _, n := range notes {
		if n.ID == id || slugify(n.ID) == slug {
			return n, nil
		}
	}
	return Note{}, ErrNotFound
}

func (a *HarnessAdapter) Save(ctx context.Context, req SaveRequest) (Note, error) {
	return Note{}, ErrReadOnly
}

func (a *HarnessAdapter) Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error) {
	return Note{}, Note{}, ErrReadOnly
}
