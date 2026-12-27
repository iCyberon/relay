package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/store"
)

func cmdRex(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return cmdRexStatus(nil, stdout, stderr)
	}
	switch args[0] {
	case "status", "info":
		return cmdRexStatus(args[1:], stdout, stderr)
	case "open", "watch":
		return cmdRexOpen(args[1:], stdout, stderr)
	case "focus", "jump":
		return cmdRexFocus(args[1:], stdout, stderr)
	case "capture", "peek":
		return cmdRexCapture(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "usage: relay rex [status|open|focus|capture]\n")
		return ExitErr
	}
}

func cmdRexStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("rex status", stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	env := rex.Detect()
	var who *rex.WhoamiInfo
	var whoErr string
	if env.BinaryPath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		info, err := rex.Whoami(ctx)
		if err != nil {
			whoErr = err.Error()
		} else {
			who = &info
		}
	}

	if asJSON {
		out := map[string]any{
			"env": env,
		}
		if who != nil {
			out["whoami"] = who
		}
		if whoErr != "" {
			out["whoami_error"] = whoErr
		}
		writeJSON(stdout, out)
		return ExitOK
	}

	fmt.Fprintf(stdout, "rex integration:\n")
	fmt.Fprintf(stdout, "  in_rex:       %v\n", env.InRex)
	if env.TermProgram != "" {
		fmt.Fprintf(stdout, "  term_program: %s %s\n", env.TermProgram, env.TermVersion)
	}
	if env.BlockID != "" {
		fmt.Fprintf(stdout, "  block_id:     %s\n", env.BlockID)
	}
	fmt.Fprintf(stdout, "  resume_ready: %v (OSC7577_TOKEN)\n", env.ResumeReady)
	if env.BinaryPath != "" {
		fmt.Fprintf(stdout, "  cli:          %s\n", env.BinaryPath)
	} else {
		fmt.Fprintf(stdout, "  cli:          not found on PATH\n")
	}
	if who != nil {
		fmt.Fprintf(stdout, "  server:       %s (v%s, %d sessions)\n", who.Endpoint, who.RexVersion, who.SessionCount)
		if who.SessionID != "" {
			fmt.Fprintf(stdout, "  session_id:   %s\n", who.SessionID)
		}
	} else if whoErr != "" {
		fmt.Fprintf(stdout, "  server:       unavailable (%s)\n", whoErr)
	}
	return ExitOK
}

func cmdRexOpen(args []string, stdout, stderr io.Writer) int {
	fs := newFS("rex open", stderr)
	var cf commonFlags
	var splitDir, label, graphicsMode, logStyle, notifyMode string
	var ratio int
	var dashboard, focus bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&splitDir, "split", "right", "placement: right|left|above|below|tab")
	fs.IntVar(&ratio, "ratio", 35, "split ratio percentage (1-99)")
	fs.StringVar(&label, "label", "Relay", "tab or pane label")
	fs.BoolVar(&dashboard, "dashboard", false, "open in multi-room dashboard view")
	fs.StringVar(&graphicsMode, "graphics", "", "graphics mode: auto|kitty|off")
	fs.StringVar(&logStyle, "style", "", "signal log style: split|grouped")
	fs.StringVar(&notifyMode, "notify", "", "attention alerts: auto|bell|osc9|desktop|off")
	fs.BoolVar(&focus, "focus", false, "focus the new pane or tab")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	exe := "relay"
	if _, err := exec.LookPath("relay"); err != nil {
		if self, selfErr := os.Executable(); selfErr == nil && self != "" {
			exe = self
		}
	}
	argv := []string{exe, "watch"}
	if cf.room != "" {
		argv = append(argv, "--room", cf.room)
	}
	if cf.dir != "" {
		argv = append(argv, "--dir", cf.dir)
	}
	if cf.storeDir != "" {
		argv = append(argv, "--store", cf.storeDir)
	}
	if dashboard {
		argv = append(argv, "--dashboard")
	}
	if graphicsMode != "" {
		argv = append(argv, "--graphics", graphicsMode)
	}
	if logStyle != "" {
		argv = append(argv, "--style", logStyle)
	}
	if notifyMode != "" {
		argv = append(argv, "--notify", notifyMode)
	}

	cwd := cf.dir
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := rex.Open(ctx, rex.OpenOptions{
		Split: splitDir,
		Ratio: ratio,
		Cwd:   cwd,
		Label: label,
		Focus: focus,
		Argv:  argv,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay rex open: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if res.WindowID != "" {
		fmt.Fprintf(stdout, "opened relay in Rex (%s) block=%s window=%s\n", splitDir, res.BlockID, res.WindowID)
	} else {
		fmt.Fprintf(stdout, "opened relay in Rex (%s) block=%s\n", splitDir, res.BlockID)
	}
	return ExitOK
}

func resolvePeerRexBlock(st *store.Store, room store.RoomMeta, peerID string) (store.Peer, error) {
	peers, _, err := st.Who(room)
	if err != nil {
		return store.Peer{}, err
	}
	target := strings.TrimSpace(peerID)
	for _, p := range peers {
		if p.ID == target {
			if p.RexBlock == "" {
				return store.Peer{}, fmt.Errorf("peer %q has no recorded Rex block", target)
			}
			return p, nil
		}
	}
	return store.Peer{}, fmt.Errorf("peer %q not found in room %q", target, room.Name)
}

func cmdRexFocus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("rex focus", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "usage: relay rex focus <peer-id> [--room <slug>|--dir <path>]")
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay rex focus: %v\n", err)
		return ExitErr
	}
	p, err := resolvePeerRexBlock(store.New(cf.storeDir), room, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "relay rex focus: %v\n", err)
		return ExitErr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rex.FocusBlock(ctx, p.RexBlock); err != nil {
		fmt.Fprintf(stderr, "relay rex focus: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"peer": p.ID, "rex_block": p.RexBlock, "focused": true})
		return ExitOK
	}
	fmt.Fprintf(stdout, "focused Rex pane %s for %s\n", p.RexBlock, p.ID)
	return ExitOK
}

func cmdRexCapture(args []string, stdout, stderr io.Writer) int {
	fs := newFS("rex capture", stderr)
	var cf commonFlags
	var lines int
	addCommonFlags(fs, &cf)
	fs.IntVar(&lines, "lines", 60, "maximum trailing lines to return (0 for all)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "usage: relay rex capture <peer-id> [--lines 60] [--room <slug>|--dir <path>]")
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay rex capture: %v\n", err)
		return ExitErr
	}
	p, err := resolvePeerRexBlock(store.New(cf.storeDir), room, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "relay rex capture: %v\n", err)
		return ExitErr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := rex.CaptureBlock(ctx, p.RexBlock, lines)
	if err != nil {
		fmt.Fprintf(stderr, "relay rex capture: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"peer": p.ID, "rex_block": p.RexBlock, "output": out})
		return ExitOK
	}
	if out != "" {
		fmt.Fprintln(stdout, out)
	}
	return ExitOK
}
