package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/pflag"

	"github.com/icyberon/relay/internal/buildinfo"
	"github.com/icyberon/relay/internal/gui"
	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/mcp"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/skill"
	"github.com/icyberon/relay/internal/store"
	"github.com/icyberon/relay/internal/tui"
	"github.com/icyberon/relay/internal/updater"
)

const (
	ExitOK      = 0
	ExitErr     = 1
	ExitUnread  = 2
	ExitTimeout = 124
)

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	args = stripSystemLaunchArgs(args)
	if len(args) == 0 {
		return cmdAutoLaunch(nil, stdin, stdout, stderr)
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "watch", "tui", "ui":
		return cmdWatch(rest, stdout, stderr)
	case "gui", "app":
		if len(rest) > 0 {
			switch rest[0] {
			case "install", "uninstall", "remove", "status":
				return cmdDesktop(rest, stdout, stderr)
			}
		}
		return cmdGUI(rest, stdout, stderr)
	case "desktop":
		return cmdDesktop(rest, stdout, stderr)
	case "install-app":
		return cmdDesktopInstall(rest, stdout, stderr)
	case "join":
		return cmdJoin(rest, stdout, stderr)
	case "leave":
		return cmdLeave(rest, stdout, stderr)
	case "send", "msg":
		return cmdSend(rest, stdin, stdout, stderr)
	case "ping":
		return cmdPing(rest, stdout, stderr)
	case "pong", "heartbeat":
		return cmdPong(rest, stdout, stderr)
	case "wait":
		return cmdWait(rest, stdout, stderr)
	case "inbox":
		return cmdInbox(rest, stdout, stderr)
	case "who", "peers":
		return cmdWho(rest, stdout, stderr)
	case "log", "history":
		return cmdLog(rest, stdout, stderr)
	case "rooms":
		return cmdRooms(rest, stdout, stderr)
	case "claim":
		return cmdClaim(rest, stdout, stderr)
	case "release":
		return cmdRelease(rest, stdout, stderr)
	case "claims":
		return cmdClaims(rest, stdout, stderr)
	case "pin":
		return cmdPin(rest, stdout, stderr)
	case "export":
		return cmdExport(rest, stdout, stderr)
	case "clean":
		return cmdClean(rest, stdout, stderr)
	case "doctor":
		return cmdDoctor(rest, stdout, stderr)
	case "rex":
		return cmdRex(rest, stdout, stderr)
	case "minamo":
		return cmdMinamo(rest, stdout, stderr)
	case "mem", "memory":
		return cmdMem(rest, stdout, stderr)
	case "mcp":
		return cmdMCP(rest, stdin, stdout, stderr)
	case "install-skill":
		return cmdInstallSkill(rest, stdout, stderr)
	case "skills":
		return cmdSkills(rest, stdout, stderr)
	case "update-skills":
		return cmdSkillsUpdate(rest, stdout, stderr)
	case "update", "self-update":
		return cmdUpdate(rest, stdout, stderr)
	case "harnesses":
		return cmdHarnesses(rest, stdout, stderr)
	case "hook":
		return cmdHook(rest, stdout, stderr)
	case "version", "-v", "--version":
		return cmdVersion(rest, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return ExitOK
	default:
		if strings.HasPrefix(sub, "-") {
			return cmdAutoLaunch(args, stdin, stdout, stderr)
		}
		fmt.Fprintf(stderr, "relay: unknown command %q\n\n", sub)
		printUsage(stderr)
		return ExitErr
	}
}

type commonFlags struct {
	room     string
	dir      string
	storeDir string
	asJSON   bool
}

func addCommonFlags(fs *pflag.FlagSet, cf *commonFlags) {
	fs.StringVar(&cf.room, "room", "", "explicit room slug (for cross-repo sync)")
	fs.StringVar(&cf.dir, "dir", "", "directory used to resolve the room (defaults to cwd git root)")
	fs.StringVar(&cf.storeDir, "store", "", "override relay store path (default $RELAY_STORE or /tmp/relay)")
	fs.BoolVar(&cf.asJSON, "json", false, "output JSON")
}

func newFS(name string, stderr io.Writer) *pflag.FlagSet {
	fs := pflag.NewFlagSet("relay "+name, pflag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func prepareWatchStore(cf commonFlags, demo bool, stderr io.Writer) (*store.Store, store.RoomMeta, bool, func(), bool) {
	if demo {
		demoDir, err := os.MkdirTemp("", "relay-demo-*")
		if err != nil {
			fmt.Fprintf(stderr, "relay: create demo store: %v\n", err)
			return nil, store.RoomMeta{}, false, func() {}, false
		}
		st := store.New(demoDir)
		room := store.RoomMeta{ID: "room-demo-auth", Name: "auth-refactor", Dir: filepath.Join(demoDir, "repo"), CreatedAt: time.Now().UTC()}
		return st, room, true, func() { _ = os.RemoveAll(demoDir) }, true
	}

	st := store.New(cf.storeDir)
	var room store.RoomMeta
	hasTarget := false
	if cf.room != "" || cf.dir != "" {
		r, err := store.ResolveRoom(cf.room, cf.dir)
		if err != nil {
			fmt.Fprintf(stderr, "relay: %v\n", err)
			return nil, store.RoomMeta{}, false, func() {}, false
		}
		room = r
		hasTarget = true
	} else if rooms, err := st.ListRooms(); err == nil && len(rooms) > 0 {
		room = rooms[0].Meta
	} else if r, err := store.ResolveRoom("", "."); err == nil {
		room = r
	}
	return st, room, hasTarget, func() {}, true
}

func runGUI(cf commonFlags, demo, startDash bool, guiMode string, stderr io.Writer) int {
	st, room, hasTarget, cleanup, ok := prepareWatchStore(cf, demo, stderr)
	if !ok {
		return ExitErr
	}
	defer cleanup()
	if err := gui.Run(gui.Config{
		Store:          st,
		StoreDir:       cf.storeDir,
		InitialRoom:    room,
		DemoMode:       demo,
		HasTarget:      hasTarget,
		StartDashboard: startDash,
		Mode:           guiMode,
	}); err != nil {
		fmt.Fprintf(stderr, "relay gui: %v\n", err)
		return ExitErr
	}
	return ExitOK
}

func runTUI(cf commonFlags, demo, startDash bool, logStyle, notifyMode string, stderr io.Writer) int {
	st, room, hasTarget, cleanup, ok := prepareWatchStore(cf, demo, stderr)
	if !ok {
		return ExitErr
	}
	defer cleanup()
	if err := tui.Run(tui.Config{
		Store:          st,
		StoreDir:       cf.storeDir,
		InitialRoom:    room,
		DemoMode:       demo,
		HasTarget:      hasTarget,
		LogStyle:       logStyle,
		StartDashboard: startDash,
		NotifyMode:     notifyMode,
	}); err != nil {
		fmt.Fprintf(stderr, "relay watch: %v\n", err)
		return ExitErr
	}
	return ExitOK
}

func cmdAutoLaunch(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFS("watch", stderr)
	var cf commonFlags
	var demo, startDash bool
	var forceGUI, forceTUI, forceMenubar, forceWindow bool
	var logStyle, notifyMode string
	addCommonFlags(fs, &cf)
	fs.BoolVar(&demo, "demo", false, "launch with simulated multi-agent traffic in an isolated temp store")
	fs.StringVar(&logStyle, "style", "split", "signal log style: split|grouped")
	fs.StringVar(&notifyMode, "notify", "auto", "attention alerts: auto|bell|osc9|desktop|off")
	fs.BoolVar(&startDash, "dashboard", false, "start in multi-room dashboard view")
	fs.BoolVar(&forceGUI, "gui", false, "force native GUI mode")
	fs.BoolVar(&forceTUI, "tui", false, "force terminal TUI mode")
	fs.BoolVar(&forceMenubar, "menubar", false, "launch GUI in menubar/tray mode")
	fs.BoolVar(&forceMenubar, "tray", false, "alias for --menubar")
	fs.BoolVar(&forceWindow, "window", false, "launch GUI in full window mode")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	st := store.New(cf.storeDir)
	exe, _ := os.Executable()
	useGUI, guiMode := resolveLaunchTarget(stdin, stdout, exe, st.LoadConfig().GUI, forceGUI, forceTUI, forceMenubar, forceWindow)
	if useGUI {
		return runGUI(cf, demo, startDash, guiMode, stderr)
	}
	return runTUI(cf, demo, startDash, logStyle, notifyMode, stderr)
}

func cmdGUI(args []string, stdout, stderr io.Writer) int {
	fs := newFS("gui", stderr)
	var cf commonFlags
	var demo, startDash bool
	var forceMenubar, forceWindow bool
	addCommonFlags(fs, &cf)
	fs.BoolVar(&demo, "demo", false, "launch GUI with simulated multi-agent traffic in an isolated temp store")
	fs.BoolVar(&startDash, "dashboard", false, "start in multi-room dashboard view")
	fs.BoolVar(&forceMenubar, "menubar", false, "start in menubar/tray mode")
	fs.BoolVar(&forceMenubar, "tray", false, "alias for --menubar")
	fs.BoolVar(&forceWindow, "window", false, "start in full window mode")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	st := store.New(cf.storeDir)
	guiMode := store.NormalizeGUIMode(st.LoadConfig().GUI.Mode)
	if forceMenubar {
		guiMode = "menubar"
	} else if forceWindow {
		guiMode = "window"
	}
	return runGUI(cf, demo, startDash, guiMode, stderr)
}

func cmdWatch(args []string, stdout, stderr io.Writer) int {
	fs := newFS("watch", stderr)
	var cf commonFlags
	var demo, startDash bool
	var forceGUI, forceMenubar, forceWindow bool
	var logStyle, notifyMode string
	addCommonFlags(fs, &cf)
	fs.BoolVar(&demo, "demo", false, "launch TUI with simulated multi-agent traffic in an isolated temp store")
	fs.StringVar(&logStyle, "style", "split", "signal log style: split|grouped")
	fs.StringVar(&notifyMode, "notify", "auto", "attention alerts: auto|bell|osc9|desktop|off")
	fs.BoolVar(&startDash, "dashboard", false, "start in multi-room dashboard view")
	fs.BoolVar(&forceGUI, "gui", false, "force native GUI mode")
	fs.BoolVar(&forceMenubar, "menubar", false, "launch GUI in menubar/tray mode")
	fs.BoolVar(&forceMenubar, "tray", false, "alias for --menubar")
	fs.BoolVar(&forceWindow, "window", false, "launch GUI in full window mode")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	if forceGUI || forceMenubar || forceWindow {
		st := store.New(cf.storeDir)
		guiMode := store.NormalizeGUIMode(st.LoadConfig().GUI.Mode)
		if forceMenubar {
			guiMode = "menubar"
		} else if forceWindow {
			guiMode = "window"
		}
		return runGUI(cf, demo, startDash, guiMode, stderr)
	}
	return runTUI(cf, demo, startDash, logStyle, notifyMode, stderr)
}

func cmdJoin(args []string, stdout, stderr io.Writer) int {
	fs := newFS("join", stderr)
	var cf commonFlags
	var name, harness, model, role, rexBlock string
	var replace bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&name, "name", "", "peer name")
	fs.StringVar(&harness, "harness", "agent", "agent harness (claude, codex, antigravity, human, ...)")
	fs.StringVar(&model, "model", "", "model identifier")
	fs.StringVar(&role, "role", "", "short role description")
	fs.StringVar(&rexBlock, "rex-block", os.Getenv("REX_BLOCK"), "Rex pane block id (defaults to $REX_BLOCK)")
	fs.BoolVar(&replace, "replace", false, "replace existing peer with the same name")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay join: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	res, err := st.Join(room, store.JoinRequest{
		Name:     name,
		Harness:  harness,
		Model:    model,
		Role:     role,
		Dir:      cf.dir,
		Replace:  replace,
		RexBlock: rexBlock,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay join: %v\n", err)
		return ExitErr
	}

	cfg := st.LoadConfig().Memory
	br := memory.Open(st, room, "")
	memNeedsSetup := !cfg.Onboarded
	var memDigest string
	var memCount int
	if cfg.Onboarded && br.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		memDigest, memCount, _ = br.Digest(ctx)
		cancel()
	}

	if cf.asJSON {
		out := map[string]any{
			"peer":   res.Peer,
			"room":   res.Room,
			"peers":  res.Peers,
			"cursor": res.Cursor,
		}
		if len(res.Claims) > 0 {
			out["claims"] = res.Claims
		}
		if len(res.Pins) > 0 {
			out["pins"] = res.Pins
		}
		if memNeedsSetup {
			out["memory_needs_setup"] = true
			out["memory_detected_count"] = len(memory.DetectExisting(room.Dir, ""))
		} else if memDigest != "" {
			out["memory_digest"] = memDigest
		}
		writeJSON(stdout, out)
		return ExitOK
	}

	fmt.Fprintf(stdout, "joined room=%s (%s) as=%s cursor=%d\n", res.Room.Name, res.Room.ID, res.Peer.ID, res.Cursor)
	if len(res.Peers) > 0 {
		fmt.Fprintf(stdout, "active peers (%d):\n", len(res.Peers))
		for _, p := range res.Peers {
			fmt.Fprintf(stdout, "  - %s [%s", p.ID, p.Harness)
			if p.Model != "" {
				fmt.Fprintf(stdout, "/%s", p.Model)
			}
			fmt.Fprintf(stdout, "] status=%s", p.Status)
			if p.Role != "" {
				fmt.Fprintf(stdout, " role=%q", p.Role)
			}
			if p.RexBlock != "" {
				fmt.Fprintf(stdout, " rex=%s", rex.ShortBlockID(p.RexBlock))
			}
			fmt.Fprintln(stdout)
		}
	}
	if len(res.Pins) > 0 {
		fmt.Fprintf(stdout, "pinned context (%d):\n", len(res.Pins))
		for _, p := range res.Pins {
			fmt.Fprintf(stdout, "  - %s = %s\n", p.Key, p.Value)
		}
	}
	if len(res.Claims) > 0 {
		fmt.Fprintf(stdout, "active claims (%d):\n", len(res.Claims))
		for _, c := range res.Claims {
			fmt.Fprintf(stdout, "  - %s (by %s", c.Path, c.Owner)
			if c.Note != "" {
				fmt.Fprintf(stdout, ": %s", c.Note)
			}
			fmt.Fprintln(stdout, ")")
		}
	}
	if memNeedsSetup {
		fmt.Fprintf(stdout, "memory: not onboarded (%d local sources detected) — run 'relay mem init' or ask user\n", len(memory.DetectExisting(room.Dir, "")))
	} else if memCount > 0 {
		fmt.Fprintf(stdout, "memory: %d bridged note(s) available (run 'relay mem recall' or 'relay mem recall --path <file>')\n", memCount)
	}
	fmt.Fprintf(stdout, "next: relay wait --as %s --after %d --timeout 10m\n", res.Peer.ID, res.Cursor)
	return ExitOK
}

func cmdLeave(args []string, stdout, stderr io.Writer) int {
	fs := newFS("leave", stderr)
	var cf commonFlags
	var as string
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "peer id leaving the room")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if as == "" && fs.NArg() > 0 {
		as = fs.Arg(0)
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay leave: %v\n", err)
		return ExitErr
	}
	ev, err := store.New(cf.storeDir).Leave(room, as)
	if err != nil {
		fmt.Fprintf(stderr, "relay leave: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, ev)
		return ExitOK
	}
	fmt.Fprintf(stdout, "left room=%s as=%s seq=%d\n", room.Name, ev.From, ev.Seq)
	return ExitOK
}

func cmdSend(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFS("send", stderr)
	var cf commonFlags
	var from, harness, kind string
	var noReply bool
	var replyTo int64
	var attach []string
	addCommonFlags(fs, &cf)
	fs.StringVar(&from, "from", "", "sender peer id (default human)")
	fs.StringVar(&harness, "harness", "", "optional sender harness")
	fs.StringVar(&kind, "kind", store.KindMsg, "message kind: msg|question|answer|handoff|status|done")
	fs.BoolVar(&noReply, "no-reply", false, "mark message as no-reply to avoid ping-pong loops")
	fs.Int64Var(&replyTo, "reply-to", 0, "event seq being replied to")
	fs.StringArrayVar(&attach, "attach", nil, "referenced file path (repeatable)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	pos := fs.Args()
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "usage: relay send <target|@all> <message...> [--from <id>]")
		return ExitErr
	}
	to := pos[0]
	var body string
	if len(pos) >= 2 {
		if pos[1] == "-" {
			b, err := io.ReadAll(stdin)
			if err != nil {
				fmt.Fprintf(stderr, "relay send: read stdin: %v\n", err)
				return ExitErr
			}
			body = string(b)
		} else {
			body = strings.Join(pos[1:], " ")
		}
	} else {
		b, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "relay send: read stdin: %v\n", err)
			return ExitErr
		}
		body = string(b)
	}

	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay send: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	ev, err := st.Send(room, store.SendRequest{
		From:        from,
		FromHarness: harness,
		To:          to,
		Kind:        kind,
		NoReply:     noReply,
		ReplyTo:     replyTo,
		Attachments: attach,
		Body:        body,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay send: %v\n", err)
		return ExitErr
	}
	minamo.MaybeAutoPublish(st, room, ev)
	if cf.asJSON {
		writeJSON(stdout, ev)
		return ExitOK
	}
	fmt.Fprintf(stdout, "sent seq=%d from=%s to=%s kind=%s", ev.Seq, ev.From, ev.To, ev.Kind)
	if ev.NoReply {
		fmt.Fprint(stdout, " [no-reply]")
	}
	fmt.Fprintln(stdout)
	if (ev.Kind == store.KindDone || ev.Kind == store.KindHandoff) && memory.Open(st, room, "").Enabled() {
		fmt.Fprintf(stdout, "hint: worth remembering across agents? relay mem save --title \"...\" --body \"...\" --as %s\n", ev.From)
	}
	return ExitOK
}

func cmdPing(args []string, stdout, stderr io.Writer) int {
	fs := newFS("ping", stderr)
	var cf commonFlags
	var from string
	addCommonFlags(fs, &cf)
	fs.StringVar(&from, "from", "human", "sender peer id")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	target := "@all"
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay ping: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	ev, err := st.Ping(room, from, target)
	if err != nil {
		fmt.Fprintf(stderr, "relay ping: %v\n", err)
		return ExitErr
	}
	minamo.MaybeAutoPublish(st, room, ev)
	if cf.asJSON {
		writeJSON(stdout, ev)
		return ExitOK
	}
	fmt.Fprintf(stdout, "ping seq=%d from=%s to=%s\n", ev.Seq, ev.From, ev.To)
	return ExitOK
}

func cmdPong(args []string, stdout, stderr io.Writer) int {
	fs := newFS("pong", stderr)
	var cf commonFlags
	var as, note string
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "peer id responding alive")
	fs.StringVar(&note, "note", "", "optional status note")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if as == "" && fs.NArg() > 0 {
		as = fs.Arg(0)
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay pong: %v\n", err)
		return ExitErr
	}
	ev, err := store.New(cf.storeDir).Pong(room, as, note)
	if err != nil {
		fmt.Fprintf(stderr, "relay pong: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, ev)
		return ExitOK
	}
	fmt.Fprintf(stdout, "pong seq=%d from=%s to=%s: %s\n", ev.Seq, ev.From, ev.To, ev.Body)
	return ExitOK
}

func cmdWait(args []string, stdout, stderr io.Writer) int {
	fs := newFS("wait", stderr)
	var cf commonFlags
	var as, typesCSV string
	var after int64
	var timeout time.Duration
	var includeSelf bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "recipient peer id")
	fs.Int64Var(&after, "after", -1, "return events strictly after this seq (-1 uses persisted cursor)")
	fs.DurationVar(&timeout, "timeout", 10*time.Minute, "max wait duration (0 disables timeout)")
	fs.StringVar(&typesCSV, "types", "", "comma-separated event types filter")
	fs.BoolVar(&includeSelf, "include-self", false, "include events emitted by --as")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay wait: %v\n", err)
		return ExitErr
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	evs, next, err := store.New(cf.storeDir).Wait(ctx, room, store.WaitOptions{
		As:          as,
		After:       after,
		Timeout:     timeout,
		Types:       splitCSV(typesCSV),
		IncludeSelf: includeSelf,
	})
	if errors.Is(err, store.ErrTimeout) {
		if cf.asJSON {
			writeJSON(stdout, map[string]any{"status": "timeout", "room": room.ID, "events": []store.Event{}, "next_after": next})
		} else {
			fmt.Fprintf(stdout, "timeout next_after=%d\n", next)
		}
		return ExitTimeout
	}
	if err != nil {
		fmt.Fprintf(stderr, "relay wait: %v\n", err)
		return ExitErr
	}

	if cf.asJSON {
		writeJSON(stdout, map[string]any{"status": "ok", "room": room.ID, "events": evs, "next_after": next})
		return ExitOK
	}
	printEvents(stdout, evs)
	fmt.Fprintf(stdout, "next_after=%d\n", next)
	return ExitOK
}

func cmdInbox(args []string, stdout, stderr io.Writer) int {
	fs := newFS("inbox", stderr)
	var cf commonFlags
	var as, typesCSV string
	var after int64
	var peek, includeSelf, exitIfUnread bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "recipient peer id")
	fs.Int64Var(&after, "after", -1, "read events strictly after this seq (-1 uses persisted cursor)")
	fs.BoolVar(&peek, "peek", false, "do not advance persisted cursor")
	fs.StringVar(&typesCSV, "types", "", "comma-separated event types filter")
	fs.BoolVar(&includeSelf, "include-self", false, "include events emitted by --as")
	fs.BoolVar(&exitIfUnread, "exit-if-unread", false, "exit with code 2 when unread events exist (for Codex hooks)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay inbox: %v\n", err)
		return ExitErr
	}
	evs, next, err := store.New(cf.storeDir).Inbox(room, store.InboxOptions{
		As:          as,
		After:       after,
		Peek:        peek,
		Types:       splitCSV(typesCSV),
		IncludeSelf: includeSelf,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay inbox: %v\n", err)
		return ExitErr
	}
	if evs == nil {
		evs = []store.Event{}
	}

	if cf.asJSON {
		writeJSON(stdout, map[string]any{"room": room.ID, "events": evs, "next_after": next})
	} else if len(evs) > 0 {
		printEvents(stdout, evs)
		fmt.Fprintf(stdout, "next_after=%d\n", next)
	} else {
		fmt.Fprintf(stdout, "no unread events next_after=%d\n", next)
	}
	if exitIfUnread && len(evs) > 0 {
		return ExitUnread
	}
	return ExitOK
}

func cmdWho(args []string, stdout, stderr io.Writer) int {
	fs := newFS("who", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay who: %v\n", err)
		return ExitErr
	}
	peers, lastSeq, err := store.New(cf.storeDir).Who(room)
	if err != nil {
		fmt.Fprintf(stderr, "relay who: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"room": room, "peers": peers, "last_seq": lastSeq})
		return ExitOK
	}
	fmt.Fprintf(stdout, "room=%s (%s) last_seq=%d peers=%d\n", room.Name, room.ID, lastSeq, len(peers))
	for _, p := range peers {
		fmt.Fprintf(stdout, "  %-16s %-12s %-14s %-8s", p.ID, p.Harness, p.Model, p.Status)
		if p.Role != "" {
			fmt.Fprintf(stdout, " %s", p.Role)
		}
		if p.RexBlock != "" {
			fmt.Fprintf(stdout, " [rex=%s]", rex.ShortBlockID(p.RexBlock))
		}
		fmt.Fprintln(stdout)
	}
	return ExitOK
}

func cmdLog(args []string, stdout, stderr io.Writer) int {
	fs := newFS("log", stderr)
	var cf commonFlags
	var last int
	addCommonFlags(fs, &cf)
	fs.IntVar(&last, "last", 20, "number of recent events to show")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay log: %v\n", err)
		return ExitErr
	}
	evs, lastSeq, err := store.New(cf.storeDir).Log(room, last)
	if err != nil {
		fmt.Fprintf(stderr, "relay log: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"room": room.ID, "events": evs, "last_seq": lastSeq})
		return ExitOK
	}
	printEvents(stdout, evs)
	fmt.Fprintf(stdout, "last_seq=%d\n", lastSeq)
	return ExitOK
}

func cmdRooms(args []string, stdout, stderr io.Writer) int {
	fs := newFS("rooms", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	rooms, err := store.New(cf.storeDir).ListRooms()
	if err != nil {
		fmt.Fprintf(stderr, "relay rooms: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, rooms)
		return ExitOK
	}
	if len(rooms) == 0 {
		fmt.Fprintln(stdout, "no rooms yet")
		return ExitOK
	}
	for _, r := range rooms {
		fmt.Fprintf(stdout, "%-28s peers=%-2d events=%-4d name=%s\n", r.Meta.ID, r.ActivePeers, r.TotalEvents, r.Meta.Name)
	}
	if adv, err := store.New(cf.storeDir).CheckCleanupAdvice(); err == nil && (adv.Suggest || adv.AutoCleaned > 0) {
		fmt.Fprintf(stdout, "\nhint: %s\n", adv.Message)
	}
	return ExitOK
}

func cmdClaim(args []string, stdout, stderr io.Writer) int {
	fs := newFS("claim", stderr)
	var cf commonFlags
	var as, note string
	var force bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "owner peer id")
	fs.StringVar(&note, "note", "", "optional task note")
	fs.BoolVar(&force, "force", false, "override an existing conflicting claim")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "usage: relay claim <path> --as <peer-id> [--note <text>] [--force]")
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay claim: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	res, err := st.Claim(room, store.ClaimRequest{
		Path:  fs.Arg(0),
		Owner: as,
		Note:  note,
		Force: force,
	})
	if errors.Is(err, store.ErrClaimConflict) {
		if cf.asJSON {
			writeJSON(stdout, map[string]any{"status": "conflict", "conflict": res.Conflict, "error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "conflict: %s is already claimed by %s\n", res.Conflict.Path, res.Conflict.Owner)
		}
		return ExitUnread
	}
	if err != nil {
		fmt.Fprintf(stderr, "relay claim: %v\n", err)
		return ExitErr
	}
	var memHints []memory.Note
	if br := memory.Open(st, room, ""); br.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		memHints, _ = br.Recall(ctx, memory.RecallQuery{Path: res.Claim.Path, Limit: 3})
		cancel()
	}
	if cf.asJSON {
		out := map[string]any{"claim": res.Claim}
		if len(memHints) > 0 {
			out["memory_hints"] = memHints
		}
		writeJSON(stdout, out)
		return ExitOK
	}
	fmt.Fprintf(stdout, "claimed %s as=%s\n", res.Claim.Path, res.Claim.Owner)
	if len(memHints) > 0 {
		fmt.Fprintf(stdout, "memory notes for %s (%d):\n", res.Claim.Path, len(memHints))
		for _, n := range memHints {
			fmt.Fprintf(stdout, "  - [%s] %s: %s\n", n.Source, n.Title, n.Summary)
		}
	}
	return ExitOK
}

func cmdRelease(args []string, stdout, stderr io.Writer) int {
	fs := newFS("release", stderr)
	var cf commonFlags
	var as string
	var all bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&as, "as", "", "owner peer id")
	fs.BoolVar(&all, "all", false, "release all claims held by --as")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	path := ""
	if fs.NArg() > 0 {
		path = fs.Arg(0)
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay release: %v\n", err)
		return ExitErr
	}
	released, err := store.New(cf.storeDir).Release(room, as, path, all)
	if err != nil {
		fmt.Fprintf(stderr, "relay release: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"released": released})
		return ExitOK
	}
	if len(released) == 0 {
		fmt.Fprintln(stdout, "no matching claims to release")
		return ExitOK
	}
	for _, c := range released {
		fmt.Fprintf(stdout, "released %s (was %s)\n", c.Path, c.Owner)
	}
	return ExitOK
}

func cmdClaims(args []string, stdout, stderr io.Writer) int {
	fs := newFS("claims", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay claims: %v\n", err)
		return ExitErr
	}
	claims, err := store.New(cf.storeDir).Claims(room)
	if err != nil {
		fmt.Fprintf(stderr, "relay claims: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, claims)
		return ExitOK
	}
	if len(claims) == 0 {
		fmt.Fprintln(stdout, "no active claims")
		return ExitOK
	}
	for _, c := range claims {
		fmt.Fprintf(stdout, "%-32s owner=%-14s %s\n", c.Path, c.Owner, c.Note)
	}
	return ExitOK
}

func cmdPin(args []string, stdout, stderr io.Writer) int {
	sub := "list"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	fs := newFS("pin "+sub, stderr)
	var cf commonFlags
	var from string
	addCommonFlags(fs, &cf)
	fs.StringVar(&from, "from", "human", "author peer id")
	if err := fs.Parse(rest); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay pin: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)

	switch sub {
	case "set":
		if fs.NArg() < 2 {
			fmt.Fprintln(stderr, "usage: relay pin set <key> <value...> [--from <id>]")
			return ExitErr
		}
		key := fs.Arg(0)
		val := strings.Join(fs.Args()[1:], " ")
		pin, err := st.PinSet(room, key, val, from)
		if err != nil {
			fmt.Fprintf(stderr, "relay pin set: %v\n", err)
			return ExitErr
		}
		if cfg := st.LoadConfig(); cfg.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1" {
			if evs, _, lErr := st.Log(room, 1); lErr == nil && len(evs) > 0 && evs[0].Type == store.EventTypePin {
				minamo.MaybeAutoPublish(st, room, evs[0])
			}
		}
		if cf.asJSON {
			writeJSON(stdout, pin)
			return ExitOK
		}
		fmt.Fprintf(stdout, "pinned %s = %s\n", pin.Key, pin.Value)
		return ExitOK
	case "rm", "del", "delete":
		if fs.NArg() < 1 {
			fmt.Fprintln(stderr, "usage: relay pin rm <key>")
			return ExitErr
		}
		if err := st.PinDelete(room, fs.Arg(0), from); err != nil {
			fmt.Fprintf(stderr, "relay pin rm: %v\n", err)
			return ExitErr
		}
		fmt.Fprintf(stdout, "unpinned %s\n", fs.Arg(0))
		return ExitOK
	case "list", "ls":
		pins, err := st.Pins(room)
		if err != nil {
			fmt.Fprintf(stderr, "relay pin list: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, pins)
			return ExitOK
		}
		if len(pins) == 0 {
			fmt.Fprintln(stdout, "no pinned context")
			return ExitOK
		}
		for _, p := range pins {
			fmt.Fprintf(stdout, "%-20s %s\n", p.Key, p.Value)
		}
		return ExitOK
	default:
		fmt.Fprintf(stderr, "relay pin: unknown subcommand %q (expected list|set|rm)\n", sub)
		return ExitErr
	}
}

func cmdExport(args []string, stdout, stderr io.Writer) int {
	fs := newFS("export", stderr)
	var cf commonFlags
	var format, outPath string
	var last int
	addCommonFlags(fs, &cf)
	fs.StringVar(&format, "format", "md", "export format: md|json")
	fs.StringVar(&outPath, "out", "", "write export to file path instead of stdout")
	fs.IntVar(&last, "last", 0, "limit to last N events (0 = all)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay export: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	peers, _, _ := st.Who(room)
	pins, _ := st.Pins(room)
	claims, _ := st.Claims(room)
	evs, lastSeq, err := st.Log(room, last)
	if err != nil {
		fmt.Fprintf(stderr, "relay export: %v\n", err)
		return ExitErr
	}

	var data []byte
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		b, err := json.MarshalIndent(map[string]any{
			"room":     room,
			"last_seq": lastSeq,
			"peers":    peers,
			"pins":     pins,
			"claims":   claims,
			"events":   evs,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "relay export: %v\n", err)
			return ExitErr
		}
		data = append(b, '\n')
	case "md", "markdown":
		data = []byte(FormatMarkdown(room, peers, pins, claims, evs))
	default:
		fmt.Fprintf(stderr, "relay export: unsupported format %q (expected md|json)\n", format)
		return ExitErr
	}

	if outPath != "" {
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "relay export: write %s: %v\n", outPath, err)
			return ExitErr
		}
		fmt.Fprintf(stdout, "exported %d events to %s\n", len(evs), outPath)
		return ExitOK
	}
	_, _ = stdout.Write(data)
	return ExitOK
}

func cmdClean(args []string, stdout, stderr io.Writer) int {
	fs := newFS("clean", stderr)
	var cf commonFlags
	var olderStr, autoClean string
	var dryRun, includeEmpty bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&olderStr, "older-than", "", "remove idle rooms older than duration (e.g. 7d, 24h)")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would be removed without deleting")
	fs.BoolVar(&includeEmpty, "include-empty", false, "also remove idle rooms with zero events")
	fs.StringVar(&autoClean, "auto-clean", "", "set auto-clean preference: on|off")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	cfg := st.LoadConfig()

	if autoClean != "" {
		switch strings.ToLower(strings.TrimSpace(autoClean)) {
		case "on", "true", "1", "enable":
			cfg.AutoClean = true
		case "off", "false", "0", "disable":
			cfg.AutoClean = false
		default:
			fmt.Fprintf(stderr, "relay clean: invalid --auto-clean value %q (expected on|off)\n", autoClean)
			return ExitErr
		}
		if olderStr != "" {
			if _, err := store.ParseDurationDays(olderStr); err != nil {
				fmt.Fprintf(stderr, "relay clean: %v\n", err)
				return ExitErr
			}
			cfg.CleanOlderThan = olderStr
		}
		if err := st.SaveConfig(cfg); err != nil {
			fmt.Fprintf(stderr, "relay clean: save config: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, cfg)
			return ExitOK
		}
		fmt.Fprintf(stdout, "auto-clean=%v older-than=%s\n", cfg.AutoClean, cfg.CleanOlderThan)
		return ExitOK
	}

	if olderStr == "" {
		olderStr = cfg.CleanOlderThan
	}
	olderThan, err := store.ParseDurationDays(olderStr)
	if err != nil {
		fmt.Fprintf(stderr, "relay clean: %v\n", err)
		return ExitErr
	}
	res, err := st.Clean(store.CleanOptions{
		OlderThan:    olderThan,
		IncludeEmpty: includeEmpty,
		DryRun:       dryRun,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay clean: %v\n", err)
		return ExitErr
	}
	if cf.asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if len(res.Removed) == 0 {
		fmt.Fprintf(stdout, "nothing to clean (%d room(s) kept, threshold=%s)\n", res.Kept, olderStr)
		return ExitOK
	}
	verb := "removed"
	if res.DryRun {
		verb = "would remove"
	}
	for _, r := range res.Removed {
		fmt.Fprintf(stdout, "%s %s (%s, #%d events)\n", verb, r.Meta.ID, r.Meta.Name, r.TotalEvents)
	}
	fmt.Fprintf(stdout, "%s %d room(s), kept %d\n", verb, len(res.Removed), res.Kept)
	return ExitOK
}

func cmdMCP(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFS("mcp", stderr)
	var storeDir string
	fs.StringVar(&storeDir, "store", "", "override relay store path")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := mcp.Serve(ctx, store.New(storeDir), stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "relay mcp: %v\n", err)
		return ExitErr
	}
	return ExitOK
}

func cmdInstallSkill(args []string, stdout, stderr io.Writer) int {
	fs := newFS("install-skill", stderr)
	var target string
	var dryRun, asJSON bool
	fs.StringVar(&target, "target", "all", "target harnesses: all|detected|<comma-separated ids/aliases>")
	fs.BoolVar(&dryRun, "dry-run", false, "print target paths without writing files")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	res, err := skill.Install(target, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "relay install-skill: %v\n", err)
		return ExitErr
	}
	if asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	for _, r := range res {
		det := " "
		if r.Detected {
			det = "*"
		}
		fmt.Fprintf(stdout, "%s %-12s %-10s %s\n", det, r.Target, r.Status, r.Path)
	}
	return ExitOK
}

func cmdVersion(args []string, stdout, stderr io.Writer) int {
	fs := newFS("version", stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	info := map[string]string{
		"version": buildinfo.Version,
		"commit":  buildinfo.Commit,
		"date":    buildinfo.Date,
		"repo":    buildinfo.EffectiveRepo(""),
	}
	if asJSON {
		writeJSON(stdout, info)
		return ExitOK
	}
	fmt.Fprintf(stdout, "relay %s (commit=%s built=%s repo=%s)\n", info["version"], info["commit"], info["date"], info["repo"])
	return ExitOK
}

func cmdSkills(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return cmdSkillsStatus(nil, stdout, stderr)
	}
	switch args[0] {
	case "status":
		return cmdSkillsStatus(args[1:], stdout, stderr)
	case "install":
		return cmdInstallSkill(args[1:], stdout, stderr)
	case "update":
		return cmdSkillsUpdate(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(args[0], "-") {
			return cmdSkillsStatus(args, stdout, stderr)
		}
		fmt.Fprintf(stderr, "relay skills: unknown subcommand %q (expected status|install|update)\n", args[0])
		return ExitErr
	}
}

func cmdSkillsStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("skills status", stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	statuses, err := skill.Status()
	if err != nil {
		fmt.Fprintf(stderr, "relay skills status: %v\n", err)
		return ExitErr
	}
	if asJSON {
		writeJSON(stdout, statuses)
		return ExitOK
	}
	fmt.Fprintf(stdout, "%-2s %-12s %-14s %-12s %s\n", "D", "TARGET", "STATE", "INSTALLED", "PATH")
	for _, s := range statuses {
		det := " "
		if s.Detected {
			det = "*"
		}
		inst := s.InstalledVersion
		if inst == "" {
			inst = "-"
		}
		fmt.Fprintf(stdout, "%-2s %-12s %-14s %-12s %s\n", det, s.Target, s.State, inst, s.Path)
	}
	return ExitOK
}

func cmdSkillsUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFS("skills update", stderr)
	var includeDetected, dryRun, asJSON bool
	fs.BoolVar(&includeDetected, "include-detected", false, "also install skills for newly detected harnesses")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would change without writing files")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	res, err := skill.UpdateInstalled(includeDetected, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "relay skills update: %v\n", err)
		return ExitErr
	}
	if asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if len(res) == 0 {
		fmt.Fprintln(stdout, "no installed skills found (run `relay skills install --target detected`)")
		return ExitOK
	}
	for _, r := range res {
		det := " "
		if r.Detected {
			det = "*"
		}
		fmt.Fprintf(stdout, "%s %-12s %-13s %s\n", det, r.Target, r.Status, r.Path)
	}
	return ExitOK
}

func cmdUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFS("update", stderr)
	var checkOnly, force, skipChecksum, noSkills, noDesktop, asJSON bool
	var repo string
	fs.BoolVar(&checkOnly, "check", false, "check for updates without installing")
	fs.BoolVar(&force, "force", false, "reinstall even if already on the latest version")
	fs.StringVar(&repo, "repo", "", "override GitHub repository (owner/repo)")
	fs.BoolVar(&skipChecksum, "skip-checksum", false, "skip SHA-256 verification against checksums.txt")
	fs.BoolVar(&noSkills, "no-skills", false, "do not refresh installed skills after updating")
	fs.BoolVar(&noDesktop, "no-desktop", false, "do not refresh installed desktop launcher after updating")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg := updater.Config{
		Repo:           repo,
		CurrentVersion: buildinfo.Version,
	}

	if checkOnly {
		res, err := updater.Check(ctx, cfg)
		if err != nil {
			fmt.Fprintf(stderr, "relay update: %v\n", err)
			return ExitErr
		}
		if asJSON {
			writeJSON(stdout, res)
			return ExitOK
		}
		if res.UpdateAvailable {
			fmt.Fprintf(stdout, "update available: %s -> %s (%s)\n", res.CurrentVersion, res.LatestVersion, res.ReleaseURL)
		} else {
			fmt.Fprintf(stdout, "relay is up to date (%s)\n", res.CurrentVersion)
		}
		return ExitOK
	}

	res, err := updater.Apply(ctx, cfg, force, skipChecksum)
	if err != nil {
		fmt.Fprintf(stderr, "relay update: %v\n", err)
		return ExitErr
	}

	var skillsOut string
	if res.Updated && !noSkills && res.TargetPath != "" {
		// invoke newly installed binary for updated SKILL.md
		cmd := exec.CommandContext(ctx, res.TargetPath, "skills", "update")
		if b, err := cmd.CombinedOutput(); err == nil {
			skillsOut = strings.TrimSpace(string(b))
		}
	}

	var desktopOut string
	if res.Updated && !noDesktop && res.TargetPath != "" {
		cmd := exec.CommandContext(ctx, res.TargetPath, "desktop", "install", "--if-installed")
		if b, err := cmd.CombinedOutput(); err == nil {
			s := strings.TrimSpace(string(b))
			if s != "" && !strings.HasPrefix(s, "skipped") {
				desktopOut = s
			}
		}
	}

	if asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if !res.Updated {
		fmt.Fprintf(stdout, "relay is up to date (%s)\n", res.CurrentVersion)
		return ExitOK
	}
	fmt.Fprintf(stdout, "updated relay %s -> %s (%s, checksum_verified=%v)\n",
		res.CurrentVersion, res.LatestVersion, res.TargetPath, res.ChecksumVerified)
	if skillsOut != "" {
		fmt.Fprintln(stdout, "refreshed skills:")
		fmt.Fprintln(stdout, skillsOut)
	}
	if desktopOut != "" {
		fmt.Fprintln(stdout, "refreshed desktop launcher:")
		fmt.Fprintln(stdout, desktopOut)
	}
	return ExitOK
}

func cmdHarnesses(args []string, stdout, stderr io.Writer) int {
	fs := newFS("harnesses", stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	home, _ := os.UserHomeDir()
	type harnessInfo struct {
		harness.Spec
		Detected  bool   `json:"detected"`
		SkillPath string `json:"skill_path"`
	}
	list := make([]harnessInfo, 0, len(harness.All()))
	for _, spec := range harness.All() {
		skillPath := "~/" + spec.SkillRelPath
		if home != "" {
			skillPath = filepath.Join(home, spec.SkillRelPath)
		}
		list = append(list, harnessInfo{
			Spec:      spec,
			Detected:  harness.IsDetected(spec, home),
			SkillPath: skillPath,
		})
	}
	if asJSON {
		writeJSON(stdout, list)
		return ExitOK
	}
	fmt.Fprintf(stdout, "%-12s %-18s %-5s %-8s %-9s %s\n", "ID", "NAME", "BADGE", "WAIT", "DETECTED", "SKILL PATH")
	for _, h := range list {
		det := "no"
		if h.Detected {
			det = "yes"
		}
		fmt.Fprintf(stdout, "%-12s %-18s %-5s %-8s %-9s %s\n", h.ID, h.DisplayName, h.Short, h.WaitMode, det, h.SkillPath)
	}
	return ExitOK
}

func cmdHook(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "codex" {
		fmt.Fprintln(stderr, "usage: relay hook codex [--room <slug>|--dir <path>] [--as <name>]")
		return ExitErr
	}
	fs := newFS("hook codex", stderr)
	var room, dir, as string
	fs.StringVar(&room, "room", "", "explicit room slug")
	fs.StringVar(&dir, "dir", ".", "repo directory")
	fs.StringVar(&as, "as", "codex", "agent peer name")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitErr
	}
	fmt.Fprint(stdout, skill.CodexHookSnippet(room, dir, as))
	return ExitOK
}

func printEvents(w io.Writer, evs []store.Event) {
	for _, ev := range evs {
		ts := ev.Timestamp.Local().Format("15:04:05")
		switch ev.Type {
		case store.EventTypePeerJoined, store.EventTypePeerLeft, store.EventTypePeerPing, store.EventTypePeerPong, store.EventTypeClaim, store.EventTypeRelease, store.EventTypePin, store.EventTypeMemoryUpdated:
			fmt.Fprintf(w, "#%d [%s] (%s) %s\n", ev.Seq, ts, ev.Type, ev.Body)
		default:
			flags := ""
			if ev.Kind != "" && ev.Kind != store.KindMsg {
				flags += " [" + ev.Kind + "]"
			}
			if ev.NoReply {
				flags += " [no-reply]"
			}
			if ev.ReplyTo > 0 {
				flags += fmt.Sprintf(" (reply_to=#%d)", ev.ReplyTo)
			}
			fmt.Fprintf(w, "#%d [%s] %s -> %s%s: %s\n", ev.Seq, ts, ev.From, ev.To, flags, ev.Body)
			if len(ev.Attachments) > 0 {
				fmt.Fprintf(w, "    attach: %s\n", strings.Join(ev.Attachments, ", "))
			}
		}
	}
}

func splitCSV(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `relay — daemonless multi-agent messaging hub for Claude Code, Codex CLI & Antigravity

Usage:
  relay [watch] [--demo] [--dashboard] [--style split|grouped] [--notify auto|bell|osc9|desktop|off]
  relay gui [--window|--menubar|--tray] [--demo] [--dashboard]
                                                        Launch native GPU GUI (auto-selected when no TTY)
  relay desktop [status|install|uninstall]              Install, inspect, or remove OS app launcher & icon
  relay install-app                                     Alias for 'relay desktop install'
  relay join --name <id> --harness <h> [--model <m>]    Join a room and print roster, pins, claims & cursor
  relay leave --as <id>                                 Leave a room (auto-releases claims)
  relay send <target|@all> <message...> --from <id>     Send a message (--kind, --no-reply, --reply-to, --attach)
  relay ping <target|@all> [--from <id>]                Ping idle peer(s) for liveness
  relay pong --as <id> [--note "<status>"]              Respond alive and keep peer active
  relay claim <path> --as <id> [--note <t>] [--force]   Claim advisory lock on a file or directory
  relay release [path|--all] --as <id>                  Release advisory claim(s)
  relay claims                                          List active file/area claims
  relay pin [list|set <k> <v>|rm <k>]                   Manage pinned shared context
  relay export [--format md|json] [--out <path>]        Export room transcript and context
  relay clean [--older-than 7d] [--dry-run] [--auto-clean on|off]
  relay doctor [--check-update] [--json]                Check binary, store, skills & cleanup health
  relay wait --as <id> [--after <seq>] [--timeout 10m]  Exit-on-event blocking wait (0=event, 124=timeout)
  relay inbox --as <id> [--peek] [--exit-if-unread]     Non-blocking unread check (2=unread with flag)
  relay who                                             List active peers
  relay log [--last 20]                                 Show recent room transcript
  relay rooms                                           List known rooms
  relay rex [status|open|focus|capture]                 Rex terminal integration & pane control
  relay minamo [status|config|send|sync|bridge|board|page]
                                                        Minamo rich events, boards & pages
  relay mem [init|status|sources|recall|save|supersede|lint]
                                                        Cross-harness shared memory bridge
  relay mcp                                             Run stdio MCP server
  relay harnesses                                       List all 25 supported harnesses & detection status
  relay skills [status|install|update]                  Inspect, install, or update SKILL.md files
  relay install-skill [--target all|detected|a,b]       Alias for 'relay skills install'
  relay update [--check] [--force] [--no-skills]        Self-update relay from GitHub Releases + refresh skills
  relay hook codex [--as codex]                         Print ~/.codex/config.toml Stop hook snippet
  relay version                                         Print version

Common flags:
  --room <slug>   Explicit room slug (cross-repo coordination)
  --dir <path>    Resolve room from directory / git root (default: cwd)
  --store <path>  Override store path (default: $RELAY_STORE or /tmp/relay)
  --gui           Force native GPU GUI (also --window, --menubar / --tray)
  --tui           Force terminal TUI
  --json          Structured JSON output
`)
}
