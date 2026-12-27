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
	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/mcp"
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
	if len(args) == 0 {
		return cmdWatch(nil, stdout, stderr)
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "watch", "tui", "ui":
		return cmdWatch(rest, stdout, stderr)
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
			return cmdWatch(args, stdout, stderr)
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

func cmdWatch(args []string, stdout, stderr io.Writer) int {
	fs := newFS("watch", stderr)
	var cf commonFlags
	var demo, startDash bool
	var graphicsMode, logStyle string
	addCommonFlags(fs, &cf)
	fs.BoolVar(&demo, "demo", false, "launch TUI with simulated multi-agent traffic in an isolated temp store")
	fs.StringVar(&graphicsMode, "graphics", "auto", "graphics mode: auto|kitty|off")
	fs.StringVar(&logStyle, "style", "split", "signal log style: split|grouped")
	fs.BoolVar(&startDash, "dashboard", false, "start in multi-room dashboard view")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	var st *store.Store
	var room store.RoomMeta
	hasTarget := false

	if demo {
		demoDir, err := os.MkdirTemp("", "relay-demo-*")
		if err != nil {
			fmt.Fprintf(stderr, "relay watch: create demo store: %v\n", err)
			return ExitErr
		}
		defer os.RemoveAll(demoDir)
		st = store.New(demoDir)
		room = store.RoomMeta{ID: "room-demo-auth", Name: "auth-refactor", Dir: filepath.Join(demoDir, "repo"), CreatedAt: time.Now().UTC()}
		hasTarget = true
	} else {
		st = store.New(cf.storeDir)
		if cf.room != "" || cf.dir != "" {
			r, err := store.ResolveRoom(cf.room, cf.dir)
			if err != nil {
				fmt.Fprintf(stderr, "relay watch: %v\n", err)
				return ExitErr
			}
			room = r
			hasTarget = true
		} else if rooms, err := st.ListRooms(); err == nil && len(rooms) > 0 {
			room = rooms[0].Meta
		} else if r, err := store.ResolveRoom("", "."); err == nil {
			room = r
		}
	}

	if err := tui.Run(tui.Config{
		Store:          st,
		InitialRoom:    room,
		DemoMode:       demo,
		HasTarget:      hasTarget,
		GraphicsMode:   graphicsMode,
		LogStyle:       logStyle,
		StartDashboard: startDash,
	}); err != nil {
		fmt.Fprintf(stderr, "relay watch: %v\n", err)
		return ExitErr
	}
	return ExitOK
}

func cmdJoin(args []string, stdout, stderr io.Writer) int {
	fs := newFS("join", stderr)
	var cf commonFlags
	var name, harness, model, role string
	var replace bool
	addCommonFlags(fs, &cf)
	fs.StringVar(&name, "name", "", "peer name")
	fs.StringVar(&harness, "harness", "agent", "agent harness (claude, codex, antigravity, human, ...)")
	fs.StringVar(&model, "model", "", "model identifier")
	fs.StringVar(&role, "role", "", "short role description")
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
		Name:    name,
		Harness: harness,
		Model:   model,
		Role:    role,
		Dir:     cf.dir,
		Replace: replace,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay join: %v\n", err)
		return ExitErr
	}

	if cf.asJSON {
		writeJSON(stdout, res)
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
			fmt.Fprintln(stdout)
		}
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
	ev, err := store.New(cf.storeDir).Send(room, store.SendRequest{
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
	if cf.asJSON {
		writeJSON(stdout, ev)
		return ExitOK
	}
	fmt.Fprintf(stdout, "sent seq=%d from=%s to=%s kind=%s", ev.Seq, ev.From, ev.To, ev.Kind)
	if ev.NoReply {
		fmt.Fprint(stdout, " [no-reply]")
	}
	fmt.Fprintln(stdout)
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
	ev, err := store.New(cf.storeDir).Ping(room, from, target)
	if err != nil {
		fmt.Fprintf(stderr, "relay ping: %v\n", err)
		return ExitErr
	}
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
	var checkOnly, force, skipChecksum, noSkills, asJSON bool
	var repo string
	fs.BoolVar(&checkOnly, "check", false, "check for updates without installing")
	fs.BoolVar(&force, "force", false, "reinstall even if already on the latest version")
	fs.StringVar(&repo, "repo", "", "override GitHub repository (owner/repo)")
	fs.BoolVar(&skipChecksum, "skip-checksum", false, "skip SHA-256 verification against checksums.txt")
	fs.BoolVar(&noSkills, "no-skills", false, "do not refresh installed skills after updating")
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
		case store.EventTypePeerJoined, store.EventTypePeerLeft, store.EventTypePeerPing, store.EventTypePeerPong:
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
  relay [watch] [--demo] [--dashboard] [--style split|grouped] [--graphics auto|kitty|off]
  relay join --name <id> --harness <h> [--model <m>]    Join a room and print roster + cursor
  relay leave --as <id>                                 Leave a room
  relay send <target|@all> <message...> --from <id>     Send a message (--kind, --no-reply, --reply-to, --attach)
  relay ping <target|@all> [--from <id>]                Ping idle peer(s) for liveness
  relay pong --as <id> [--note "<status>"]              Respond alive and keep peer active
  relay wait --as <id> [--after <seq>] [--timeout 10m]  Exit-on-event blocking wait (0=event, 124=timeout)
  relay inbox --as <id> [--peek] [--exit-if-unread]     Non-blocking unread check (2=unread with flag)
  relay who                                             List active peers
  relay log [--last 20]                                 Show recent room transcript
  relay rooms                                           List known rooms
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
  --json          Structured JSON output
`)
}
