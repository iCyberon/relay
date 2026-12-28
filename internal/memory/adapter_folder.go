package memory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	maxFolderFiles   = 500
	maxFolderFileLen = 256 << 10
)

type FolderAdapter struct {
	Root string
}

func NewFolderAdapter(root string) *FolderAdapter {
	return &FolderAdapter{Root: strings.TrimSpace(root)}
}

func (a *FolderAdapter) Info() SourceInfo {
	info := SourceInfo{
		Name:     "folder",
		Kind:     WriteFolder,
		Path:     a.Root,
		ReadOnly: false,
	}
	if a.Root == "" {
		info.Error = "folder path not configured"
		return info
	}
	fi, err := os.Stat(a.Root)
	if err != nil || !fi.IsDir() {
		info.Error = "folder not found"
		return info
	}
	info.Detected = true
	if notes, err := a.List(context.Background()); err == nil {
		info.NoteCount = len(notes)
	} else {
		info.Error = err.Error()
	}
	return info
}

func (a *FolderAdapter) List(ctx context.Context) ([]Note, error) {
	if a.Root == "" {
		return nil, nil
	}
	var out []Note
	count := 0
	err := filepath.WalkDir(a.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".obsidian" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".md" && ext != ".mdc" {
			return nil
		}
		if count >= maxFolderFiles {
			return filepath.SkipAll
		}
		fi, infoErr := d.Info()
		if infoErr != nil || fi.Size() > maxFolderFileLen {
			return nil
		}
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		count++
		n := parseMarkdownNote(string(b), path, "folder")
		if n.UpdatedAt.IsZero() {
			n.UpdatedAt = fi.ModTime().UTC()
		}
		out = append(out, n)
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, err
}

func (a *FolderAdapter) Get(ctx context.Context, id string) (Note, error) {
	notes, err := a.List(ctx)
	if err != nil {
		return Note{}, err
	}
	slug := slugify(id)
	for _, n := range notes {
		if n.ID == id || slugify(n.ID) == slug {
			return n, nil
		}
	}
	return Note{}, ErrNotFound
}

func (a *FolderAdapter) Save(ctx context.Context, req SaveRequest) (Note, error) {
	if a.Root == "" {
		return Note{}, errors.New("folder path not configured")
	}
	if err := os.MkdirAll(a.Root, 0o755); err != nil {
		return Note{}, err
	}
	id := slugify(req.ID)
	if id == "" {
		id = slugify(req.Title)
	}
	if id == "" {
		return Note{}, errors.New("valid note id or title is required")
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return Note{}, errors.New("note body is required")
	}

	target := filepath.Join(a.Root, id+".md")
	now := time.Now().UTC()
	existingBytes, readErr := os.ReadFile(target)
	if readErr == nil {
		cur := parseMarkdownNote(string(existingBytes), target, "folder")
		if req.ExpectedRev > 0 && cur.Rev != req.ExpectedRev {
			return Note{}, fmt.Errorf("%w: expected rev %d, found rev %d", ErrRevConflict, req.ExpectedRev, cur.Rev)
		}
		if req.Append {
			content := string(existingBytes)
			if !strings.Contains(content, "## Relay Notes") {
				content = strings.TrimRight(content, "\n") + "\n\n## Relay Notes\n"
			}
			content = strings.TrimRight(content, "\n") + fmt.Sprintf("\n- [%s | %s]: %s\n", now.Format(time.RFC3339), nonEmpty(req.Author, "agent"), body)
			if err := writeFileAtomic(target, []byte(content)); err != nil {
				return Note{}, err
			}
			updated := parseMarkdownNote(content, target, "folder")
			updated.UpdatedAt = now
			return updated, nil
		}
		if !req.Force {
			return Note{}, fmt.Errorf("%w: %s", ErrExists, target)
		}
		cur.Title = nonEmpty(strings.TrimSpace(req.Title), cur.Title)
		cur.Body = body
		cur.Summary = strings.TrimSpace(req.Summary)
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
		if err := writeFileAtomic(target, []byte(formatMarkdownNote(cur))); err != nil {
			return Note{}, err
		}
		return cur, nil
	}

	note := Note{
		ID:        id,
		Title:     nonEmpty(strings.TrimSpace(req.Title), id),
		Body:      body,
		Summary:   strings.TrimSpace(req.Summary),
		Scope:     nonEmpty(req.Scope, "project"),
		Paths:     uniqueClean(req.Paths),
		Tags:      uniqueClean(req.Tags),
		Status:    StatusActive,
		Source:    "folder",
		FilePath:  target,
		Author:    nonEmpty(req.Author, "agent"),
		Rev:       1,
		UpdatedAt: now,
	}
	if err := writeFileAtomic(target, []byte(formatMarkdownNote(note))); err != nil {
		return Note{}, err
	}
	return note, nil
}

func (a *FolderAdapter) Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error) {
	oldNote, err := a.Get(ctx, oldID)
	if err != nil {
		return Note{}, Note{}, err
	}
	if req.Force && oldNote.FilePath != "" {
		oldNote.Status = StatusSuperseded
		oldNote.SupersededBy = nonEmpty(slugify(req.ID), slugify(req.Title))
		oldNote.Rev++
		oldNote.UpdatedAt = time.Now().UTC()
		if err := writeFileAtomic(oldNote.FilePath, []byte(formatMarkdownNote(oldNote))); err != nil {
			return Note{}, Note{}, err
		}
	}
	newNote, err := a.Save(ctx, req)
	return oldNote, newNote, err
}
