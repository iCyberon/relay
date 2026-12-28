package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/store"
)

func cmdMinamo(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return cmdMinamoStatus(nil, stdout, stderr)
	}
	switch args[0] {
	case "status":
		return cmdMinamoStatus(args[1:], stdout, stderr)
	case "config":
		return cmdMinamoConfig(args[1:], stdout, stderr)
	case "on", "enable":
		return cmdMinamoConfig(append([]string{"--enable"}, args[1:]...), stdout, stderr)
	case "off", "disable":
		return cmdMinamoConfig(append([]string{"--disable"}, args[1:]...), stdout, stderr)
	case "send":
		return cmdMinamoSend(args[1:], stdout, stderr)
	case "sync":
		return cmdMinamoSync(args[1:], stdout, stderr)
	case "bridge":
		return cmdMinamoBridge(args[1:], stdout, stderr)
	case "board":
		return cmdMinamoBoard(args[1:], stdout, stderr)
	case "page":
		return cmdMinamoPage(args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: relay minamo [status|config|on|off|send|sync|bridge|board|page]")
		return ExitErr
	}
}

func minamoClient(st *store.Store) (*minamo.Client, minamo.ResolvedKey, store.MinamoConfig, error) {
	cfg := st.LoadConfig().Minamo
	resolved, err := minamo.ResolveKey(cfg)
	if err != nil {
		return nil, resolved, cfg, err
	}
	if resolved.Key == "" {
		return nil, resolved, cfg, fmt.Errorf("no Minamo key found (set MINAMO_KEY, 'relay minamo config --key ...', or run minamo-connect)")
	}
	return minamo.NewClient(resolved, cfg.StreamID), resolved, cfg, nil
}

func cmdMinamoStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("minamo status", stderr)
	var cf commonFlags
	addCommonFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	cfg := st.LoadConfig().Minamo
	resolved, resErr := minamo.ResolveKey(cfg)
	mode := minamo.NormalizeMode(cfg.Mode)

	var rs *minamo.RoomState
	var roomID string
	if room, err := store.ResolveRoom(cf.room, cf.dir); err == nil {
		roomID = room.ID
		state := minamo.LoadRoomState(st, room.ID)
		rs = &state
	}
	hs := minamo.LoadHubState(st)

	if cf.asJSON {
		out := map[string]any{
			"enabled":    cfg.Enabled || os.Getenv("RELAY_MINAMO") == "1",
			"mode":       mode,
			"api_url":    resolved.APIURL,
			"stream_id":  cfg.StreamID,
			"key_source": resolved.Source,
			"key_kind":   resolved.Kind,
			"hub":        hs,
		}
		if resErr != nil {
			out["error"] = resErr.Error()
		}
		if rs != nil {
			out["room_id"] = roomID
			out["room_state"] = rs
		}
		writeJSON(stdout, out)
		return ExitOK
	}

	fmt.Fprintf(stdout, "minamo integration:\n")
	fmt.Fprintf(stdout, "  enabled:    %v (mode=%s)\n", cfg.Enabled || os.Getenv("RELAY_MINAMO") == "1", mode)
	fmt.Fprintf(stdout, "  api_url:    %s\n", resolved.APIURL)
	if resErr != nil {
		fmt.Fprintf(stdout, "  key:        error (%s)\n", resErr.Error())
	} else if resolved.Source == "none" {
		fmt.Fprintf(stdout, "  key:        none (set MINAMO_KEY or run minamo-connect)\n")
	} else {
		fmt.Fprintf(stdout, "  key:        source=%s kind=%s\n", resolved.Source, resolved.Kind)
	}
	if cfg.StreamID != "" {
		fmt.Fprintf(stdout, "  stream_id:  %s\n", cfg.StreamID)
	}
	if rs != nil && (rs.BoardID != "" || rs.PageID != "" || rs.LastSyncedSeq > 0) {
		fmt.Fprintf(stdout, "  room:       %s (last_seq=%d)\n", roomID, rs.LastSyncedSeq)
		if rs.BoardID != "" {
			fmt.Fprintf(stdout, "  board:      %s key=%s state=%s\n", rs.BoardID, rs.BoardKey, rs.BoardState)
		}
		if rs.PageID != "" {
			fmt.Fprintf(stdout, "  room_page:  %s v%d\n", rs.PageID, rs.PageVersion)
		}
	}
	if hs.PageID != "" {
		fmt.Fprintf(stdout, "  hub_page:   %s v%d\n", hs.PageID, hs.PageVersion)
	}
	return ExitOK
}

func cmdMinamoConfig(args []string, stdout, stderr io.Writer) int {
	fs := newFS("minamo config", stderr)
	var cf commonFlags
	var enable, disable bool
	var apiURL, streamID, key, mode string
	addCommonFlags(fs, &cf)
	fs.BoolVar(&enable, "enable", false, "enable Minamo auto-publish")
	fs.BoolVar(&disable, "disable", false, "disable Minamo auto-publish")
	fs.StringVar(&apiURL, "api-url", "", "Minamo API origin (default https://api.minamo.live)")
	fs.StringVar(&streamID, "stream", "", "default Minamo stream id")
	fs.StringVar(&key, "key", "", "Minamo API/MCP key (stored in config.json)")
	fs.StringVar(&mode, "mode", "", "auto-publish mode: high-signal|all|manual")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)
	cfg := st.LoadConfig()
	if enable {
		cfg.Minamo.Enabled = true
	}
	if disable {
		cfg.Minamo.Enabled = false
	}
	if fs.Changed("api-url") {
		if strings.TrimSpace(apiURL) == "" {
			cfg.Minamo.APIURL = ""
		} else {
			norm, err := minamo.ValidateAPIURL(apiURL)
			if err != nil {
				fmt.Fprintf(stderr, "relay minamo config: %v\n", err)
				return ExitErr
			}
			cfg.Minamo.APIURL = norm
		}
	}
	if fs.Changed("stream") {
		cfg.Minamo.StreamID = strings.TrimSpace(streamID)
	}
	if fs.Changed("key") {
		cfg.Minamo.Key = strings.TrimSpace(key)
	}
	if fs.Changed("mode") {
		cfg.Minamo.Mode = minamo.NormalizeMode(mode)
	}
	if cfg.Minamo.Mode == "" {
		cfg.Minamo.Mode = "high-signal"
	}
	if err := st.SaveConfig(cfg); err != nil {
		fmt.Fprintf(stderr, "relay minamo config: %v\n", err)
		return ExitErr
	}
	resolved, _ := minamo.ResolveKey(cfg.Minamo)
	if cf.asJSON {
		writeJSON(stdout, map[string]any{
			"enabled":    cfg.Minamo.Enabled,
			"mode":       cfg.Minamo.Mode,
			"api_url":    resolved.APIURL,
			"stream_id":  cfg.Minamo.StreamID,
			"key_source": resolved.Source,
			"key_kind":   resolved.Kind,
		})
		return ExitOK
	}
	fmt.Fprintf(stdout, "minamo configured: enabled=%v mode=%s api=%s key_source=%s\n", cfg.Minamo.Enabled, cfg.Minamo.Mode, resolved.APIURL, resolved.Source)
	return ExitOK
}

func cmdMinamoSend(args []string, stdout, stderr io.Writer) int {
	fs := newFS("minamo send", stderr)
	var cf commonFlags
	var title, body, kind string
	var attention int
	var seq int64
	var ask bool
	var choices []string
	addCommonFlags(fs, &cf)
	fs.StringVar(&title, "title", "", "event title")
	fs.StringVar(&body, "body", "", "rich Markdown description")
	fs.StringVar(&kind, "kind", store.KindStatus, "relay kind: msg|question|answer|handoff|status|done")
	fs.IntVar(&attention, "attention", -1, "attention value (0 or 1)")
	fs.Int64Var(&seq, "seq", 0, "publish an existing Relay event by seq")
	fs.BoolVar(&ask, "question", false, "attach a Minamo question")
	fs.StringArrayVar(&choices, "choice", nil, "choice option ID=LABEL[|DETAIL] (repeatable)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo send: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	client, _, _, err := minamoClient(st)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo send: %v\n", err)
		return ExitErr
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if seq > 0 {
		evs, _, err := st.Log(room, 500)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo send: %v\n", err)
			return ExitErr
		}
		var found *store.Event
		for i := range evs {
			if evs[i].Seq == seq {
				found = &evs[i]
				break
			}
		}
		if found == nil {
			fmt.Fprintf(stderr, "relay minamo send: seq #%d not found\n", seq)
			return ExitErr
		}
		res, err := minamo.PublishRelayEvent(ctx, client, st, room, *found)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo send: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, res)
			return ExitOK
		}
		fmt.Fprintf(stdout, "published #%d -> minamo id=%s stream=%s\n", seq, res.ExternalID, res.StreamID)
		return ExitOK
	}

	if title == "" {
		title = strings.Join(fs.Args(), " ")
	}
	if title == "" {
		fmt.Fprintln(stderr, "usage: relay minamo send --title <text> [--body <md>] [--question] [--seq <n>]")
		return ExitErr
	}
	if body == "" {
		body = title
	}
	ev := store.Event{
		Seq:         time.Now().UnixNano(),
		Timestamp:   time.Now().UTC(),
		Type:        store.EventTypeMsg,
		From:        "relay",
		FromHarness: "relay",
		To:          "@all",
		Kind:        kind,
		Body:        body,
	}
	peers, _, _ := st.Who(room)
	claims, _ := st.Claims(room)
	pins, _ := st.Pins(room)
	rs := minamo.LoadRoomState(st, room.ID)
	payload := minamo.BuildRichEvent(room, ev, peers, claims, pins, rs)
	payload.Data["title"] = title
	if attention >= 0 {
		payload.Data["attention"] = attention
	}
	if ask || len(choices) > 0 {
		q := &minamo.Question{Kind: "text", Placeholder: "Reply in Minamo"}
		if len(choices) > 0 {
			q.Kind = "choice"
			for _, raw := range choices {
				id, rest, ok := strings.Cut(raw, "=")
				if !ok || id == "" {
					fmt.Fprintf(stderr, "invalid --choice %q (want ID=LABEL[|DETAIL])\n", raw)
					return ExitErr
				}
				label, detail, _ := strings.Cut(rest, "|")
				q.Options = append(q.Options, minamo.QuestionOption{ID: id, Label: label, Detail: detail})
			}
		}
		payload.Question = q
		if attention < 0 {
			payload.Data["attention"] = 1
		}
	}
	res, err := client.PublishEvent(ctx, payload)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo send: %v\n", err)
		return ExitErr
	}
	if res.StreamID != "" {
		rs.StreamID = res.StreamID
	}
	if payload.Question != nil {
		if rs.OpenQuestions == nil {
			rs.OpenQuestions = map[string]int64{}
		}
		rs.OpenQuestions[payload.ID] = 0
	}
	_ = minamo.SaveRoomState(st, room.ID, rs)
	if cf.asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	fmt.Fprintf(stdout, "published to minamo: id=%s stream=%s\n", res.ExternalID, res.StreamID)
	return ExitOK
}

func cmdMinamoSync(args []string, stdout, stderr io.Writer) int {
	fs := newFS("minamo sync", stderr)
	var cf commonFlags
	var last int
	var all bool
	addCommonFlags(fs, &cf)
	fs.IntVar(&last, "last", 25, "inspect last N events")
	fs.BoolVar(&all, "all", false, "publish all events (not just high-signal)")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo sync: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	client, _, cfg, err := minamoClient(st)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo sync: %v\n", err)
		return ExitErr
	}
	evs, _, err := st.Log(room, last)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo sync: %v\n", err)
		return ExitErr
	}
	rs := minamo.LoadRoomState(st, room.ID)
	mode := cfg.Mode
	if all {
		mode = "all"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	sent := 0
	for _, ev := range evs {
		if ev.Seq <= rs.LastSyncedSeq {
			continue
		}
		if !minamo.ShouldAutoPublish(ev, mode) {
			continue
		}
		if _, err := minamo.PublishRelayEvent(ctx, client, st, room, ev); err != nil {
			fmt.Fprintf(stderr, "relay minamo sync: #%d: %v\n", ev.Seq, err)
			return ExitErr
		}
		sent++
	}
	if cf.asJSON {
		writeJSON(stdout, map[string]any{"room": room.ID, "published": sent})
		return ExitOK
	}
	fmt.Fprintf(stdout, "synced %d event(s) from room=%s to Minamo\n", sent, room.Name)
	return ExitOK
}

func cmdMinamoBridge(args []string, stdout, stderr io.Writer) int {
	fs := newFS("minamo bridge", stderr)
	var cf commonFlags
	var pollStr string
	addCommonFlags(fs, &cf)
	fs.StringVar(&pollStr, "poll", "5s", "poll interval for Minamo answers & events")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	interval, err := time.ParseDuration(pollStr)
	if err != nil || interval < time.Second {
		interval = 5 * time.Second
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo bridge: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)
	client, _, cfg, err := minamoClient(st)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo bridge: %v\n", err)
		return ExitErr
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "minamo bridge running for room=%s (poll=%s, ctrl+c to stop)\n", room.Name, interval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ExitOK
		case <-ticker.C:
			rs := minamo.LoadRoomState(st, room.ID)
			if evs, err := func() ([]store.Event, error) {
				out, _, err := st.Log(room, 40)
				return out, err
			}(); err == nil {
				for _, ev := range evs {
					if ev.Seq <= rs.LastSyncedSeq || !minamo.ShouldAutoPublish(ev, cfg.Mode) {
						continue
					}
					if _, err := minamo.PublishRelayEvent(ctx, client, st, room, ev); err != nil {
						fmt.Fprintf(stderr, "bridge publish #%d: %v\n", ev.Seq, err)
					} else {
						fmt.Fprintf(stdout, "-> minamo #%d (%s)\n", ev.Seq, ev.From)
					}
				}
			}
			if delivered, err := minamo.PollOpenQuestionsOnce(ctx, client, st, room, 0); err == nil {
				for _, ev := range delivered {
					fmt.Fprintf(stdout, "<- relay #%d answer from Minamo\n", ev.Seq)
				}
			}
		}
	}
}

func cmdMinamoBoard(args []string, stdout, stderr io.Writer) int {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	fs := newFS("minamo board "+sub, stderr)
	var cf commonFlags
	var title, until string
	addCommonFlags(fs, &cf)
	fs.StringVar(&title, "title", "", "board title")
	fs.StringVar(&until, "until", "", "optional RFC 3339 end timestamp")
	if err := fs.Parse(rest); err != nil {
		return ExitErr
	}
	room, err := store.ResolveRoom(cf.room, cf.dir)
	if err != nil {
		fmt.Fprintf(stderr, "relay minamo board: %v\n", err)
		return ExitErr
	}
	st := store.New(cf.storeDir)

	switch sub {
	case "status":
		rs := minamo.LoadRoomState(st, room.ID)
		if cf.asJSON {
			writeJSON(stdout, rs)
			return ExitOK
		}
		if rs.BoardID == "" {
			fmt.Fprintf(stdout, "no Minamo board recorded for room=%s\n", room.Name)
			return ExitOK
		}
		fmt.Fprintf(stdout, "board=%s key=%s state=%s rev=%d\n", rs.BoardID, rs.BoardKey, rs.BoardState, rs.BoardRevision)
		return ExitOK
	case "start", "create":
		client, _, _, err := minamoClient(st)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo board start: %v\n", err)
			return ExitErr
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		b, rs, err := minamo.StartRoomBoard(ctx, client, st, room, title, until)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo board start: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, map[string]any{"board": b, "state": rs})
			return ExitOK
		}
		fmt.Fprintf(stdout, "started board=%s key=%s (%s)\n", b.ID, rs.BoardKey, b.Title)
		return ExitOK
	case "end", "stop":
		client, _, _, err := minamoClient(st)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo board end: %v\n", err)
			return ExitErr
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		b, _, err := minamo.EndRoomBoard(ctx, client, st, room)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo board end: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, b)
			return ExitOK
		}
		fmt.Fprintf(stdout, "ended board=%s\n", b.ID)
		return ExitOK
	default:
		fmt.Fprintln(stderr, "usage: relay minamo board [start|status|end]")
		return ExitErr
	}
}

func cmdMinamoPage(args []string, stdout, stderr io.Writer) int {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	fs := newFS("minamo page "+sub, stderr)
	var cf commonFlags
	var hub, notify bool
	var after string
	addCommonFlags(fs, &cf)
	fs.BoolVar(&hub, "hub", false, "sync the multi-room workspace hub page instead of a single room")
	fs.BoolVar(&notify, "notify", false, "send one push notification on update")
	fs.StringVar(&after, "after", "", "comment cursor")
	if err := fs.Parse(rest); err != nil {
		return ExitErr
	}
	st := store.New(cf.storeDir)

	switch sub {
	case "status":
		if hub {
			hs := minamo.LoadHubState(st)
			if cf.asJSON {
				writeJSON(stdout, hs)
				return ExitOK
			}
			fmt.Fprintf(stdout, "hub_page=%s v%d\n", hs.PageID, hs.PageVersion)
			return ExitOK
		}
		room, err := store.ResolveRoom(cf.room, cf.dir)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page: %v\n", err)
			return ExitErr
		}
		rs := minamo.LoadRoomState(st, room.ID)
		if cf.asJSON {
			writeJSON(stdout, rs)
			return ExitOK
		}
		fmt.Fprintf(stdout, "room_page=%s v%d\n", rs.PageID, rs.PageVersion)
		return ExitOK
	case "sync":
		client, _, _, err := minamoClient(st)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page sync: %v\n", err)
			return ExitErr
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var res minamo.PageSyncResult
		if hub {
			res, err = minamo.SyncHubPage(ctx, client, st, notify)
		} else {
			room, rErr := store.ResolveRoom(cf.room, cf.dir)
			if rErr != nil {
				fmt.Fprintf(stderr, "relay minamo page sync: %v\n", rErr)
				return ExitErr
			}
			res, err = minamo.SyncRoomPage(ctx, client, st, room, notify)
		}
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page sync: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, res)
			return ExitOK
		}
		action := "updated"
		if res.Created {
			action = "created"
		}
		fmt.Fprintf(stdout, "%s Minamo page=%s changed=%v warnings=%d\n", action, res.PageID, res.ChangedSections, len(res.Warnings))
		for _, w := range res.Warnings {
			fmt.Fprintf(stderr, "⚠ %s: %s (%s)\n", w.Rule, w.Message, w.Where)
		}
		return ExitOK
	case "comments":
		client, _, _, err := minamoClient(st)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page comments: %v\n", err)
			return ExitErr
		}
		pageID := ""
		if hub {
			pageID = minamo.LoadHubState(st).PageID
		} else if room, rErr := store.ResolveRoom(cf.room, cf.dir); rErr == nil {
			pageID = minamo.LoadRoomState(st, room.ID).PageID
		}
		if pageID == "" {
			fmt.Fprintln(stderr, "relay minamo page comments: no synced page id found")
			return ExitErr
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := client.ListPageComments(ctx, pageID, after)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page comments: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, res)
			return ExitOK
		}
		for _, c := range res.Comments {
			fmt.Fprintf(stdout, "%s [%s] (%s): %s\n", c.ID, c.AuthorName, c.Anchor, c.Text)
		}
		return ExitOK
	case "reply":
		if fs.NArg() < 2 {
			fmt.Fprintln(stderr, "usage: relay minamo page reply <comment-id> <text...>")
			return ExitErr
		}
		client, _, _, err := minamoClient(st)
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page reply: %v\n", err)
			return ExitErr
		}
		pageID := ""
		if hub {
			pageID = minamo.LoadHubState(st).PageID
		} else if room, rErr := store.ResolveRoom(cf.room, cf.dir); rErr == nil {
			pageID = minamo.LoadRoomState(st, room.ID).PageID
		}
		if pageID == "" {
			fmt.Fprintln(stderr, "relay minamo page reply: no synced page id found")
			return ExitErr
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		c, err := client.ReplyPageComment(ctx, pageID, fs.Arg(0), strings.Join(fs.Args()[1:], " "))
		if err != nil {
			fmt.Fprintf(stderr, "relay minamo page reply: %v\n", err)
			return ExitErr
		}
		if cf.asJSON {
			writeJSON(stdout, c)
			return ExitOK
		}
		fmt.Fprintf(stdout, "replied comment=%s\n", c.ID)
		return ExitOK
	default:
		fmt.Fprintln(stderr, "usage: relay minamo page [sync|status|comments|reply]")
		return ExitErr
	}
}
