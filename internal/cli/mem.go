package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/store"
)

func cmdMem(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return cmdMemStatus(nil, stdout, stderr)
	}
	switch args[0] {
	case "init", "setup", "config":
		return cmdMemInit(args[1:], stdout, stderr)
	case "status":
		return cmdMemStatus(args[1:], stdout, stderr)
	case "sources":
		return cmdMemSources(args[1:], stdout, stderr)
	case "recall", "search", "list":
		return cmdMemRecall(args[1:], stdout, stderr)
	case "save", "add":
		return cmdMemSave(args[1:], stdout, stderr)
	case "supersede", "replace":
		return cmdMemSupersede(args[1:], stdout, stderr)
	case "lint", "check":
		return cmdMemLint(args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: relay mem [init|status|sources|recall|save|supersede|lint]")
		return ExitErr
	}
}

func cmdMemInit(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem init", stderr)
	var cf commonFlags
	var mode, writeTarget, folder, recallCmd, saveCmd string
	var bridgeHarnesses bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&mode, "mode", memory.ModeBridge, "memory mode: bridge|relay-md|disabled")
	fs.StringVar(&writeTarget, "write", memory.WriteRelayMD, "write target: relay-md|folder|command|none")
	fs.StringVar(&folder, "folder", "", "BYO Markdown/Obsidian folder path")
	fs.StringVar(&recallCmd, "recall-cmd", "", "custom recall CLI command (JSON stdin/stdout)")
	fs.StringVar(&saveCmd, "save-cmd", "", "custom save CLI command (JSON stdin/stdout)")
	fs.BoolVar(&bridgeHarnesses, "bridge-harnesses", true, "read-only bridge for AGENTS.md/CLAUDE.md/.cursor/rules/Claude auto-memory")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	st := store.New(cf.storeDir)
	cfg := st.LoadConfig()
	cfg.Memory.Onboarded = true
	cfg.Memory.Mode = memory.NormalizeMode(mode)
	cfg.Memory.WriteTarget = memory.NormalizeWriteTarget(writeTarget)
	if fs.Changed("folder") {
		cfg.Memory.FolderPath = strings.TrimSpace(folder)
	}
	if fs.Changed("recall-cmd") {
		cfg.Memory.RecallCmd = strings.TrimSpace(recallCmd)
	}
	if fs.Changed("save-cmd") {
		cfg.Memory.SaveCmd = strings.TrimSpace(saveCmd)
	}
	cfg.Memory.BridgeHarnesses = bridgeHarnesses

	if cfg.Memory.WriteTarget == memory.WriteCommand && cfg.Memory.SaveCmd == "" {
		fmt.Fprintln(stderr, "relay mem init: --save-cmd is required when --write command")
		return ExitErr
	}
	if cfg.Memory.WriteTarget == memory.WriteFolder && cfg.Memory.FolderPath == "" {
		fmt.Fprintln(stderr, "relay mem init: --folder is required when --write folder")
		return ExitErr
	}
	if err := st.SaveConfig(cfg); err != nil {
		fmt.Fprintf(stderr, "relay mem init: %v\n", err)
		return ExitErr
	}

	room, _ := store.ResolveRoom(cf.room, cf.dir)
	br := memory.Open(st, room, "")
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"config": cfg.Memory, "sources": br.Sources()})
		return ExitOK
	}
	fmt.Fprintf(stdout, "memory configured: mode=%s write=%s bridge_harnesses=%v\n", cfg.Memory.Mode, cfg.Memory.WriteTarget, cfg.Memory.BridgeHarnesses)
	for _, s := range br.Sources() {
		ro := "rw"
		if s.ReadOnly {
			ro = "ro"
		}
		fmt.Fprintf(stdout, "  - %-15s [%s] detected=%v notes=%d %s\n", s.Name, ro, s.Detected, s.NoteCount, s.Path)
	}
	return ExitOK
}

func cmdMemStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem status", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	cfg := st.LoadConfig().Memory
	room, _ := store.ResolveRoom(cf.room, cf.dir)
	br := memory.Open(st, room, "")
	detected := memory.DetectExisting(room.Dir, "")

	if cf.asJSON {
		writeJSON(stdout, map[string]any{
			"onboarded":        cfg.Onboarded,
			"mode":             memory.NormalizeMode(cfg.Mode),
			"write_target":     memory.NormalizeWriteTarget(cfg.WriteTarget),
			"folder_path":      cfg.FolderPath,
			"bridge_harnesses": cfg.BridgeHarnesses,
			"project":          br.ProjectSlug,
			"sources":          br.Sources(),
			"detected_local":   detected,
		})
		return ExitOK
	}

	fmt.Fprintf(stdout, "shared memory bridge:\n")
	fmt.Fprintf(stdout, "  onboarded: %v\n", cfg.Onboarded)
	fmt.Fprintf(stdout, "  mode:      %s (write=%s)\n", memory.NormalizeMode(cfg.Mode), memory.NormalizeWriteTarget(cfg.WriteTarget))
	fmt.Fprintf(stdout, "  project:   %s\n", br.ProjectSlug)
	fmt.Fprintf(stdout, "  sources:   %d active, %d local harness files detected\n", len(br.Sources()), len(detected))
	if !cfg.Onboarded {
		fmt.Fprintln(stdout, "  hint:      run 'relay mem init' (or press 'M' in TUI) to finish onboarding")
	}
	return ExitOK
}

func cmdMemSources(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem sources", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	room, _ := store.ResolveRoom(cf.room, cf.dir)
	br := memory.Open(st, room, "")
	sources := br.Sources()
	if cf.asJSON {
		writeJSON(stdout, sources)
		return ExitOK
	}
	for _, s := range sources {
		ro := "rw"
		if s.ReadOnly {
			ro = "ro"
		}
		fmt.Fprintf(stdout, "%-16s [%s] detected=%-5v notes=%-3d %s\n", s.Name, ro, s.Detected, s.NoteCount, s.Path)
	}
	return ExitOK
}

func cmdMemRecall(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem recall", stderr)
	var cf commonFlags
	var pathFilter, tagsCSV string
	var limit int
	var includeAll bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&pathFilter, "path", "", "filter/rank by file path glob match")
	fs.StringVar(&tagsCSV, "tag", "", "comma-separated tags")
	fs.IntVar(&limit, "limit", 10, "maximum results")
	fs.BoolVar(&includeAll, "all", false, "include superseded notes")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	st := store.New(cf.storeDir)
	room, _ := store.ResolveRoom(cf.room, cf.dir)
	br := memory.Open(st, room, "")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	notes, err := br.Recall(ctx, memory.RecallQuery{
		Query:             strings.Join(fs.Args(), " "),
		Path:              pathFilter,
		Tags:              splitCSV(tagsCSV),
		IncludeSuperseded: includeAll,
		Limit:             limit,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay mem recall: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		if notes == nil {
			notes = []memory.Note{}
		}
		writeJSON(stdout, notes)
		return ExitOK
	}
	if len(notes) == 0 {
		fmt.Fprintln(stdout, "no matching memory notes")
		return ExitOK
	}
	for _, n := range notes {
		meta := n.Source
		if n.Status == memory.StatusSuperseded {
			meta += ", superseded→" + n.SupersededBy
		}
		fmt.Fprintf(stdout, "[%s] %s — %s\n", meta, n.ID, n.Title)
		if n.Summary != "" {
			fmt.Fprintf(stdout, "    %s\n", n.Summary)
		}
		if len(n.Paths) > 0 {
			fmt.Fprintf(stdout, "    paths: %s\n", strings.Join(n.Paths, ", "))
		}
	}
	return ExitOK
}

func cmdMemSave(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem save", stderr)
	var cf commonFlags
	var id, title, body, summary, scope, pathsCSV, tagsCSV, as string
	var rev int
	var force, appendMode, noEvent bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&id, "id", "", "note slug id")
	fs.StringVar(&title, "title", "", "note title")
	fs.StringVar(&body, "body", "", "note body (Markdown)")
	fs.StringVar(&summary, "summary", "", "short one-line summary")
	fs.StringVar(&scope, "scope", "project", "project|global")
	fs.StringVar(&pathsCSV, "paths", "", "comma-separated file globs")
	fs.StringVar(&tagsCSV, "tags", "", "comma-separated tags")
	fs.StringVar(&as, "as", "human", "author peer id")
	fs.IntVar(&rev, "rev", 0, "expected revision for optimistic lock")
	fs.BoolVar(&force, "force", false, "overwrite existing note in folder adapter")
	fs.BoolVar(&appendMode, "append", false, "append timestamped note instead of overwriting")
	fs.BoolVar(&noEvent, "no-event", false, "do not emit memory.updated into room log")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if body == "" && fs.NArg() > 0 {
		body = strings.Join(fs.Args(), " ")
	}
	st := store.New(cf.storeDir)
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay mem save: %v\n", err)
		return ExitErr
	}
	br := memory.Open(st, room, "")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	note, err := br.Save(ctx, memory.SaveRequest{
		ID:          id,
		Title:       title,
		Body:        body,
		Summary:     summary,
		Scope:       scope,
		Paths:       splitCSV(pathsCSV),
		Tags:        splitCSV(tagsCSV),
		Author:      as,
		ExpectedRev: rev,
		Force:       force,
		Append:      appendMode,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay mem save: %v\n", err)
		return ExitErr
	}
	if !noEvent {
		_, _ = st.EmitMemoryEvent(room, as, "", "saved", note.ID, note.Title, note.Source)
	}
	if cf.asJSON {
		writeJSON(stdout, note)
		return ExitOK
	}
	fmt.Fprintf(stdout, "saved memory %s (rev=%d source=%s)\n", note.ID, note.Rev, note.Source)
	return ExitOK
}

func cmdMemSupersede(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem supersede", stderr)
	var cf commonFlags
	var id, title, body, summary, pathsCSV, tagsCSV, as string
	var rev int
	var force, noEvent bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&id, "id", "", "new note slug id")
	fs.StringVar(&title, "title", "", "new note title")
	fs.StringVar(&body, "body", "", "new note body")
	fs.StringVar(&summary, "summary", "", "short one-line summary")
	fs.StringVar(&pathsCSV, "paths", "", "comma-separated file globs")
	fs.StringVar(&tagsCSV, "tags", "", "comma-separated tags")
	fs.StringVar(&as, "as", "human", "author peer id")
	fs.IntVar(&rev, "rev", 0, "expected revision of old note")
	fs.BoolVar(&force, "force", false, "mark old note superseded in folder adapter")
	fs.BoolVar(&noEvent, "no-event", false, "do not emit memory.updated into room log")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "usage: relay mem supersede <old-id> --title <t> --body <md>")
		return ExitErr
	}
	oldID := fs.Arg(0)
	st := store.New(cf.storeDir)
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay mem supersede: %v\n", err)
		return ExitErr
	}
	br := memory.Open(st, room, "")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	oldN, newN, err := br.Supersede(ctx, oldID, memory.SaveRequest{
		ID:          id,
		Title:       title,
		Body:        body,
		Summary:     summary,
		Paths:       splitCSV(pathsCSV),
		Tags:        splitCSV(tagsCSV),
		Author:      as,
		ExpectedRev: rev,
		Force:       force,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay mem supersede: %v\n", err)
		return ExitErr
	}
	if !noEvent {
		_, _ = st.EmitMemoryEvent(room, as, "", "superseded", newN.ID, fmt.Sprintf("%s (replaces %s)", newN.Title, oldN.ID), newN.Source)
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"old": oldN, "new": newN})
		return ExitOK
	}
	fmt.Fprintf(stdout, "superseded %s -> %s (source=%s)\n", oldN.ID, newN.ID, newN.Source)
	return ExitOK
}

func cmdMemLint(args []string, stdout, stderr io.Writer) int {
	fs := newFS("mem lint", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	room, _ := store.ResolveRoom(cf.room, cf.dir)
	br := memory.Open(st, room, "")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	issues, err := br.Lint(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "relay mem lint: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		if issues == nil {
			issues = []memory.LintIssue{}
		}
		writeJSON(stdout, issues)
		return ExitOK
	}
	if len(issues) == 0 {
		fmt.Fprintln(stdout, "memory lint: ok (0 issues)")
		return ExitOK
	}
	for _, iss := range issues {
		fmt.Fprintf(stdout, "[%s] %s (%s/%s): %s\n", iss.Severity, iss.Code, iss.Source, iss.NoteID, iss.Message)
	}
	return ExitOK
}
