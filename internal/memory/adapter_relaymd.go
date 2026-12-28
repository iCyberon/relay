package memory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	relayIndexMaxLines = 150
	notesSubdir        = "notes"
	indexFileName      = "INDEX.md"
)

type RelayMDAdapter struct {
	Dir     string
	Project string
}

func NewRelayMDAdapter(baseDir, project string) *RelayMDAdapter {
	return &RelayMDAdapter{
		Dir:     filepath.Join(baseDir, "memory", project),
		Project: project,
	}
}

func (a *RelayMDAdapter) withLock(fn func() error) error {
	if err := os.MkdirAll(filepath.Join(a.Dir, notesSubdir), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(a.Dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

func (a *RelayMDAdapter) Info() SourceInfo {
	notes, err := a.listUnlocked()
	info := SourceInfo{
		Name:      "relay-md",
		Kind:      WriteRelayMD,
		Path:      a.Dir,
		ReadOnly:  false,
		Detected:  len(notes) > 0,
		NoteCount: len(notes),
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		info.Error = err.Error()
	}
	return info
}

func (a *RelayMDAdapter) List(ctx context.Context) ([]Note, error) {
	return a.listUnlocked()
}

func (a *RelayMDAdapter) listUnlocked() ([]Note, error) {
	dir := filepath.Join(a.Dir, notesSubdir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Note
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".md") {
			continue
		}
		p := filepath.Join(dir, ent.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		n := parseMarkdownNote(string(b), p, "relay-md")
		if n.UpdatedAt.IsZero() {
			if fi, err := ent.Info(); err == nil {
				n.UpdatedAt = fi.ModTime().UTC()
			}
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

func (a *RelayMDAdapter) notePath(id string) string {
	return filepath.Join(a.Dir, notesSubdir, slugify(id)+".md")
}

func (a *RelayMDAdapter) Get(ctx context.Context, id string) (Note, error) {
	slug := slugify(id)
	if slug == "" {
		return Note{}, ErrNotFound
	}
	p := a.notePath(slug)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	return parseMarkdownNote(string(b), p, "relay-md"), nil
}

func (a *RelayMDAdapter) Save(ctx context.Context, req SaveRequest) (Note, error) {
	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	if title == "" && !req.Append {
		return Note{}, errors.New("note title is required")
	}
	if body == "" {
		return Note{}, errors.New("note body is required")
	}
	id := slugify(req.ID)
	if id == "" {
		id = slugify(title)
	}
	if id == "" {
		return Note{}, errors.New("valid note id or title is required")
	}

	var saved Note
	err := a.withLock(func() error {
		p := a.notePath(id)
		now := time.Now().UTC()
		existing, readErr := os.ReadFile(p)
		exists := readErr == nil

		if exists {
			cur := parseMarkdownNote(string(existing), p, "relay-md")
			if req.ExpectedRev > 0 && cur.Rev != req.ExpectedRev {
				return fmt.Errorf("%w: expected rev %d, found rev %d", ErrRevConflict, req.ExpectedRev, cur.Rev)
			}
			if req.Append {
				entry := fmt.Sprintf("\n- [%s | %s]: %s", now.Format(time.RFC3339), nonEmpty(req.Author, "agent"), body)
				cur.Body = strings.TrimSpace(cur.Body) + entry
				cur.Rev++
				cur.UpdatedAt = now
				cur.Paths = uniqueClean(append(cur.Paths, req.Paths...))
				cur.Tags = uniqueClean(append(cur.Tags, req.Tags...))
				if err := writeFileAtomic(p, []byte(formatMarkdownNote(cur))); err != nil {
					return err
				}
				saved = cur
				return a.rebuildIndexLocked()
			}
			cur.Title = title
			cur.Body = body
			cur.Summary = strings.TrimSpace(req.Summary)
			if req.Scope != "" {
				cur.Scope = req.Scope
			}
			if len(req.Paths) > 0 {
				cur.Paths = uniqueClean(req.Paths)
			}
			if len(req.Tags) > 0 {
				cur.Tags = uniqueClean(req.Tags)
			}
			cur.Author = nonEmpty(req.Author, cur.Author)
			cur.Rev++
			cur.UpdatedAt = now
			cur.Status = StatusActive
			if err := writeFileAtomic(p, []byte(formatMarkdownNote(cur))); err != nil {
				return err
			}
			saved = cur
			return a.rebuildIndexLocked()
		}

		note := Note{
			ID:        id,
			Title:     nonEmpty(title, id),
			Body:      body,
			Summary:   strings.TrimSpace(req.Summary),
			Scope:     nonEmpty(req.Scope, "project"),
			Paths:     uniqueClean(req.Paths),
			Tags:      uniqueClean(req.Tags),
			Status:    StatusActive,
			Source:    "relay-md",
			FilePath:  p,
			Author:    nonEmpty(req.Author, "agent"),
			Rev:       1,
			UpdatedAt: now,
		}
		if err := writeFileAtomic(p, []byte(formatMarkdownNote(note))); err != nil {
			return err
		}
		saved = note
		return a.rebuildIndexLocked()
	})
	return saved, err
}

func (a *RelayMDAdapter) Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error) {
	oldSlug := slugify(oldID)
	if oldSlug == "" {
		return Note{}, Note{}, ErrNotFound
	}
	newID := slugify(req.ID)
	if newID == "" {
		newID = slugify(req.Title)
	}
	if newID == "" || newID == oldSlug {
		return Note{}, Note{}, errors.New("new note id/title must differ from superseded note")
	}

	var oldNote, newNote Note
	err := a.withLock(func() error {
		oldPath := a.notePath(oldSlug)
		b, err := os.ReadFile(oldPath)
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		oldNote = parseMarkdownNote(string(b), oldPath, "relay-md")
		if req.ExpectedRev > 0 && oldNote.Rev != req.ExpectedRev {
			return fmt.Errorf("%w: expected rev %d, found rev %d", ErrRevConflict, req.ExpectedRev, oldNote.Rev)
		}
		oldNote.Status = StatusSuperseded
		oldNote.SupersededBy = newID
		oldNote.Rev++
		oldNote.UpdatedAt = now
		if err := writeFileAtomic(oldPath, []byte(formatMarkdownNote(oldNote))); err != nil {
			return err
		}

		newPath := a.notePath(newID)
		newNote = Note{
			ID:        newID,
			Title:     nonEmpty(strings.TrimSpace(req.Title), newID),
			Body:      strings.TrimSpace(req.Body),
			Summary:   strings.TrimSpace(req.Summary),
			Scope:     nonEmpty(req.Scope, oldNote.Scope),
			Paths:     uniqueClean(req.Paths),
			Tags:      uniqueClean(req.Tags),
			Status:    StatusActive,
			Source:    "relay-md",
			FilePath:  newPath,
			Author:    nonEmpty(req.Author, "agent"),
			Rev:       1,
			UpdatedAt: now,
		}
		if len(newNote.Paths) == 0 {
			newNote.Paths = oldNote.Paths
		}
		if len(newNote.Tags) == 0 {
			newNote.Tags = oldNote.Tags
		}
		if err := writeFileAtomic(newPath, []byte(formatMarkdownNote(newNote))); err != nil {
			return err
		}
		return a.rebuildIndexLocked()
	})
	return oldNote, newNote, err
}

func (a *RelayMDAdapter) rebuildIndexLocked() error {
	notes, err := a.listUnlocked()
	if err != nil {
		return err
	}
	lines := []string{
		fmt.Sprintf("# Relay Memory Index — %s", a.Project),
		"",
	}
	for _, n := range notes {
		if n.Status == StatusSuperseded {
			continue
		}
		if len(lines) >= relayIndexMaxLines-1 {
			lines = append(lines, "<!-- index capped -->")
			break
		}
		meta := ""
		if len(n.Paths) > 0 {
			meta += " paths=" + strings.Join(n.Paths, ",")
		}
		if len(n.Tags) > 0 {
			meta += " tags=" + strings.Join(n.Tags, ",")
		}
		sum := n.Summary
		if sum == "" {
			sum = n.Title
		}
		lines = append(lines, fmt.Sprintf("- `%s` — **%s**%s (%s): %s", n.ID, n.Title, meta, n.UpdatedAt.Format("2006-01-02"), clip(sum, 96)))
	}
	return writeFileAtomic(filepath.Join(a.Dir, indexFileName), []byte(strings.Join(lines, "\n")+"\n"))
}

func nonEmpty(v, fallback string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return fallback
}
