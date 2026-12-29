package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type CommandAdapter struct {
	Project    string
	ProjectDir string
	RecallCmd  string
	SaveCmd    string
}

func NewCommandAdapter(project, projectDir, recallCmd, saveCmd string) *CommandAdapter {
	return &CommandAdapter{
		Project:    project,
		ProjectDir: projectDir,
		RecallCmd:  strings.TrimSpace(recallCmd),
		SaveCmd:    strings.TrimSpace(saveCmd),
	}
}

func (a *CommandAdapter) Info() SourceInfo {
	return SourceInfo{
		Name:     "command",
		Kind:     WriteCommand,
		Path:     a.RecallCmd,
		ReadOnly: a.SaveCmd == "",
		Detected: a.RecallCmd != "" || a.SaveCmd != "",
	}
}

func (a *CommandAdapter) runCmd(ctx context.Context, command string, payload any) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	in, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("memory command failed: %s", msg)
		}
		return nil, fmt.Errorf("memory command failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func (a *CommandAdapter) Recall(ctx context.Context, q RecallQuery) ([]Note, error) {
	if a.RecallCmd == "" {
		return nil, nil
	}
	out, err := a.runCmd(ctx, a.RecallCmd, map[string]any{
		"op":      "recall",
		"project": a.Project,
		"dir":     a.ProjectDir,
		"query":   q.Query,
		"path":    q.Path,
		"tags":    q.Tags,
		"limit":   q.Limit,
	})
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var notes []Note
	if err := json.Unmarshal(trimmed, &notes); err == nil {
		for i := range notes {
			if notes[i].Source == "" {
				notes[i].Source = "command"
			}
			if notes[i].Status == "" {
				notes[i].Status = StatusActive
			}
		}
		return notes, nil
	}
	return []Note{{
		ID:        "command-output",
		Title:     "External memory output",
		Body:      string(trimmed),
		Summary:   clip(string(trimmed), 120),
		Source:    "command",
		Status:    StatusActive,
		UpdatedAt: time.Now().UTC(),
	}}, nil
}

func (a *CommandAdapter) List(ctx context.Context) ([]Note, error) {
	return a.Recall(ctx, RecallQuery{})
}

func (a *CommandAdapter) Get(ctx context.Context, id string) (Note, error) {
	notes, err := a.List(ctx)
	if err != nil {
		return Note{}, err
	}
	for _, n := range notes {
		if n.ID == id {
			return n, nil
		}
	}
	return Note{}, ErrNotFound
}

func (a *CommandAdapter) Save(ctx context.Context, req SaveRequest) (Note, error) {
	if a.SaveCmd == "" {
		return Note{}, ErrReadOnly
	}
	id := nonEmpty(slugify(req.ID), slugify(req.Title))
	note := Note{
		ID:        id,
		Title:     nonEmpty(strings.TrimSpace(req.Title), id),
		Body:      strings.TrimSpace(req.Body),
		Summary:   strings.TrimSpace(req.Summary),
		Scope:     nonEmpty(req.Scope, "project"),
		Paths:     uniqueClean(req.Paths),
		Tags:      uniqueClean(req.Tags),
		Status:    StatusActive,
		Source:    "command",
		Author:    nonEmpty(req.Author, "agent"),
		Rev:       1,
		UpdatedAt: time.Now().UTC(),
	}
	out, err := a.runCmd(ctx, a.SaveCmd, map[string]any{
		"op":      "save",
		"project": a.Project,
		"dir":     a.ProjectDir,
		"note":    note,
		"force":   req.Force,
		"append":  req.Append,
	})
	if err != nil {
		return Note{}, err
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) > 0 {
		var saved Note
		if err := json.Unmarshal(trimmed, &saved); err == nil && saved.ID != "" {
			if saved.Source == "" {
				saved.Source = "command"
			}
			return saved, nil
		}
	}
	return note, nil
}

func (a *CommandAdapter) Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error) {
	if a.SaveCmd == "" {
		return Note{}, Note{}, ErrReadOnly
	}
	oldNote := Note{ID: oldID, Status: StatusSuperseded, SupersededBy: nonEmpty(slugify(req.ID), slugify(req.Title))}
	newNote, err := a.Save(ctx, req)
	if err != nil {
		return Note{}, Note{}, err
	}
	return oldNote, newNote, nil
}

func ValidateCommandAdapter(cfgRecall, cfgSave string) error {
	if strings.TrimSpace(cfgRecall) == "" && strings.TrimSpace(cfgSave) == "" {
		return errors.New("recall_cmd or save_cmd is required for command adapter")
	}
	return nil
}
