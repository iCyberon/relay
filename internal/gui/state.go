//go:build !nogui

package gui

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/icyberon/relay/internal/desktop"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/store"
)

const (
	tabDashboard = 0
	tabRoom      = 1
	tabSettings  = 2
)

var (
	composeKinds = []string{store.KindMsg, store.KindQuestion, store.KindAnswer, store.KindHandoff}
	cleanWindows = []option{{"3d", "3 days"}, {"7d", "7 days"}, {"14d", "14 days"}, {"30d", "30 days"}}
	minamoModes  = []option{{"high-signal", "Important only"}, {"all", "Everything"}, {"manual", "Only when asked"}}
	memoryModes  = []option{{memory.ModeBridge, "Existing notes and Relay"}, {memory.ModeRelayMD, "Relay notes only"}, {memory.ModeDisabled, "Off"}}
	writeTargets = []option{{memory.WriteRelayMD, "Relay notes"}, {memory.WriteFolder, "My folder"}, {memory.WriteCommand, "My command"}, {memory.WriteNone, "Nowhere"}}
)

type relayApp struct {
	cfg    Config
	st     *store.Store
	theme  ui.Theme
	mdOpts markdown.Options
	ctx    context.Context
	cancel context.CancelFunc

	mainWin  *mygo.Window
	flyout   *mygo.Window
	tray     *mygo.Tray
	mode     string
	quitting bool

	tab              int
	sidebarCollapsed bool
	idleRoomsOpen    bool

	rooms        []store.RoomSummary
	activeRoom   store.RoomMeta
	peers        []store.Peer
	events       []store.Event
	claims       []store.Claim
	pins         []store.Pin
	storeCfg     store.StoreConfig
	minamoKey    minamo.ResolvedKey
	minamoKeyErr string
	minamoRoom   minamo.RoomState
	minamoHub    minamo.HubState
	rexEnv       rex.Env

	memSources  []memory.SourceInfo
	memNotes    []memory.Note
	memDetected []memory.SourceInfo
	lastRefresh time.Time
	lastRead    time.Time
	lastStamp   uint64
	lastMemLoad time.Time

	selectedPeer string
	searchOpen   bool
	searchQuery  string
	kindFilter   string
	listState    ui.ListState
	popListState ui.ListState
	panelNarrow  bool
	panelOpen    bool
	jumpTo       int64
	pendingURL   string
	flashSeq     int64
	flashAt      time.Time
	expanded     map[int64]bool
	answers      map[string]*string
	// harnessSeen remembers each peer's real harness per room, for messages
	// stored with the "agent" fallback after the peer timed out.
	harnessSeen    map[string]string
	harnessScanned map[string]bool

	composeTo     string
	composeKind   string
	composeText   string
	popCompose    string
	popHeld       waitingQuestion
	popFocus      string // the field in use: popRoomField or a question's key
	popToRoom     bool
	replyToSeq    int64
	replyPrevTo   string
	focusComposer bool
	drafts        map[string]roomDraft
	// flush is a sheet without margins, where the system draws the window
	// controls into its corner: Windows and Linux.
	flush   bool
	lastTab int

	pinFormOpen  bool
	noteFormOpen bool

	pinKey string
	pinVal string

	memQuery string
	memTitle string
	memTags  string
	memBody  string

	roomPickerOpen   bool
	roomPickerQuery  string
	roomPickerIndex  int
	onboardModalOpen bool

	setMinamoURL    string
	setMinamoStream string
	setMinamoKey    string
	setMemFolder    string
	setMemRecallCmd string
	setMemSaveCmd   string
	setCleanWindow  string
	settingsSeen    [5]string

	statusMsg     string
	statusErr     bool
	statusUntil   time.Time
	desktopStatus desktop.StatusInfo
	desktopBusy   bool
}

func newRelayApp(cfg Config) *relayApp {
	st := cfg.Store
	if st == nil {
		st = store.New(cfg.StoreDir)
	}
	mode := store.NormalizeGUIMode(cfg.Mode)
	if cfg.Mode == "" {
		mode = store.NormalizeGUIMode(st.LoadConfig().GUI.Mode)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &relayApp{
		cfg:            cfg,
		st:             st,
		theme:          relayTheme(),
		ctx:            ctx,
		cancel:         cancel,
		mode:           mode,
		activeRoom:     cfg.InitialRoom,
		composeTo:      "@all",
		composeKind:    "msg",
		panelOpen:      true,
		expanded:       make(map[int64]bool),
		answers:        make(map[string]*string),
		drafts:         make(map[string]roomDraft),
		flush:          runtime.GOOS != "darwin",
		harnessSeen:    make(map[string]string),
		harnessScanned: make(map[string]bool),
		setCleanWindow: "7d",
		desktopStatus:  desktop.Status(desktop.Options{}),
	}
	if cfg.StartDashboard || (!cfg.HasTarget && cfg.InitialRoom.ID == "") {
		a.tab = tabDashboard
	} else if cfg.HasTarget {
		a.tab = tabRoom
	} else {
		a.tab = tabDashboard
	}
	a.mdOpts = markdown.Options{
		Theme:   threadMarkdown(&a.theme, 13.5),
		Resolve: resolveSeqLink,
		OnLink:  a.openLink,
	}
	a.resetThread()
	a.refresh(true)
	if len(a.rooms) > 0 && a.totalPeers() == 0 {
		a.idleRoomsOpen = true
	}
	if !a.storeCfg.Memory.Onboarded && !cfg.DemoMode && len(a.memDetected) > 0 {
		a.onboardModalOpen = true
	}
	return a
}

func (a *relayApp) resetThread() {
	a.listState = ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}
	a.popListState = ui.ListState{FollowEnd: true}
}

func (a *relayApp) setStatus(msg string, isErr bool) {
	a.statusMsg = msg
	a.statusErr = isErr
	a.statusUntil = time.Now().Add(4 * time.Second)
}

func (a *relayApp) currentStatus() (string, bool) {
	if a.statusMsg == "" || (!a.statusUntil.IsZero() && time.Now().After(a.statusUntil)) {
		return "", false
	}
	return a.statusMsg, a.statusErr
}

func (a *relayApp) updateUI(fn func()) {
	if a.mainWin != nil {
		a.mainWin.Update(fn)
		return
	}
	if a.flyout != nil {
		a.flyout.Update(fn)
		return
	}
	fn()
}

// storeStamp sums up the names, sizes and times of the store's files.
func (a *relayApp) storeStamp() uint64 {
	h := fnv.New64a()
	add := func(dir string) []os.DirEntry {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() || strings.Contains(e.Name(), "lock") {
				continue
			}
			if info, err := e.Info(); err == nil {
				fmt.Fprint(h, dir, e.Name(), info.Size(), info.ModTime().UnixNano())
			}
		}
		return entries
	}
	add(a.st.BaseDir)
	root := filepath.Join(a.st.BaseDir, "rooms")
	for _, e := range add(root) {
		if e.IsDir() {
			add(filepath.Join(root, e.Name()))
		}
	}
	return h.Sum64()
}

func (a *relayApp) refresh(force bool) {
	if !force && !a.lastRefresh.IsZero() && time.Since(a.lastRefresh) < 350*time.Millisecond {
		return
	}
	a.lastRefresh = time.Now()
	// Reading a busy room means parsing its whole log, so look for a change
	// first; ages and silent peers still move on every few seconds.
	stamp := a.storeStamp()
	if !force && stamp == a.lastStamp && time.Since(a.lastRead) < 5*time.Second {
		return
	}
	a.lastStamp, a.lastRead = stamp, time.Now()
	a.storeCfg = a.st.LoadConfig()
	if rooms, err := a.st.ListRooms(); err == nil {
		a.rooms = rooms
		for _, r := range rooms {
			for _, p := range r.Peers {
				a.rememberHarness(r.Meta.ID, p.ID, p.Harness)
			}
		}
		if a.activeRoom.ID == "" && len(rooms) > 0 {
			a.activeRoom = rooms[0].Meta
		}
	}
	if a.activeRoom.ID != "" {
		if peers, _, err := a.st.Who(a.activeRoom); err == nil {
			a.peers = peers
		}
		if events, _, err := a.st.Log(a.activeRoom, 0); err == nil {
			a.learnHarnesses(a.activeRoom.ID, events)
			a.events = events[max(0, len(events)-eventWindow):]
		}
		if claims, err := a.st.Claims(a.activeRoom); err == nil {
			a.claims = claims
		}
		if pins, err := a.st.Pins(a.activeRoom); err == nil {
			a.pins = pins
		}
		a.minamoRoom = minamo.LoadRoomState(a.st, a.activeRoom.ID)
	} else {
		a.peers = nil
		a.events = nil
		a.claims = nil
		a.pins = nil
		a.minamoRoom = minamo.RoomState{}
	}
	a.minamoHub = minamo.LoadHubState(a.st)

	if force || time.Since(a.lastMemLoad) >= 2*time.Second {
		a.lastMemLoad = time.Now()
		a.rexEnv = rex.Detect()
		if rk, err := minamo.ResolveKey(a.storeCfg.Minamo); err != nil {
			a.minamoKeyErr = err.Error()
			a.minamoKey = minamo.ResolvedKey{Source: "none", APIURL: minamo.DefaultAPIURL}
		} else {
			a.minamoKeyErr = ""
			a.minamoKey = rk
		}
		br := memory.Open(a.st, a.activeRoom, "")
		a.memSources = br.Sources()
		a.memDetected = memory.DetectExisting(a.activeRoom.Dir, "")
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		if notes, err := br.Recall(ctx, memory.RecallQuery{Query: a.memQuery, Limit: 50}); err == nil {
			a.memNotes = notes
		}
		cancel()
	}

	a.syncSettings()
}

// settingsField ties a text field to the setting behind it. seen is the
// value the field was last filled with: text that differs from it is typed.
type settingsField struct {
	typed  *string
	seen   *string
	stored func(cfg *store.StoreConfig) *string
}

func (a *relayApp) settingsFields() []settingsField {
	s := &a.settingsSeen
	return []settingsField{
		{&a.setMemFolder, &s[0], func(cfg *store.StoreConfig) *string { return &cfg.Memory.FolderPath }},
		{&a.setMemRecallCmd, &s[1], func(cfg *store.StoreConfig) *string { return &cfg.Memory.RecallCmd }},
		{&a.setMemSaveCmd, &s[2], func(cfg *store.StoreConfig) *string { return &cfg.Memory.SaveCmd }},
		{&a.setMinamoStream, &s[3], func(cfg *store.StoreConfig) *string { return &cfg.Minamo.StreamID }},
		{&a.setMinamoURL, &s[4], func(cfg *store.StoreConfig) *string { return &cfg.Minamo.APIURL }},
	}
}

// syncSettings fills the fields the person has not typed in from the file,
// which the command line can change while the settings are open.
func (a *relayApp) syncSettings() {
	for _, f := range a.settingsFields() {
		now := *f.stored(&a.storeCfg)
		if *f.typed == *f.seen {
			*f.typed = now
		}
		*f.seen = now
	}
	a.setCleanWindow = firstOf(strings.TrimSpace(a.storeCfg.CleanOlderThan), "7d")
}

// roomDraft is what the person has begun in a room and not sent or saved.
type roomDraft struct {
	text, to, kind, popText       string
	replyTo                       int64
	replyPrevTo                   string
	pinKey, pinVal                string
	noteTitle, noteTags, noteBody string
	pinFormOpen, noteFormOpen     bool
}

func (a *relayApp) keepDraft() {
	a.drafts[a.activeRoom.ID] = roomDraft{
		text: a.composeText, to: a.composeTo, kind: a.composeKind, popText: a.popCompose,
		replyTo: a.replyToSeq, replyPrevTo: a.replyPrevTo, pinKey: a.pinKey, pinVal: a.pinVal,
		noteTitle: a.memTitle, noteTags: a.memTags, noteBody: a.memBody,
		pinFormOpen: a.pinFormOpen, noteFormOpen: a.noteFormOpen,
	}
}

func (a *relayApp) takeDraft() {
	d := a.drafts[a.activeRoom.ID]
	a.composeText, a.composeTo, a.composeKind, a.popCompose = d.text, firstOf(d.to, "@all"), firstOf(d.kind, store.KindMsg), d.popText
	a.popToRoom = d.popText != ""
	a.replyToSeq, a.replyPrevTo, a.pinKey, a.pinVal = d.replyTo, d.replyPrevTo, d.pinKey, d.pinVal
	a.memTitle, a.memTags, a.memBody = d.noteTitle, d.noteTags, d.noteBody
	a.pinFormOpen, a.noteFormOpen = d.pinFormOpen, d.noteFormOpen
}

// endReply goes back to what the composer was before Reply set it up.
func (a *relayApp) endReply() {
	if a.replyToSeq != 0 {
		a.composeTo = firstOf(a.replyPrevTo, "@all")
	}
	a.replyToSeq, a.replyPrevTo, a.composeKind = 0, "", store.KindMsg
}

func (a *relayApp) selectRoom(meta store.RoomMeta) {
	a.keepDraft()
	a.activeRoom = meta
	a.takeDraft()
	a.selectedPeer = ""
	a.searchQuery = ""
	a.searchOpen = false
	a.kindFilter = ""
	a.jumpTo = 0
	a.expanded = make(map[int64]bool)
	a.resetThread()
	a.roomPickerOpen = false
	a.roomPickerQuery = ""
	a.roomPickerIndex = 0
	a.tab = tabRoom
	a.refresh(true)
}

func (a *relayApp) saveConfig(cfg store.StoreConfig, msg string) {
	if err := a.st.SaveConfig(cfg); err != nil {
		a.setStatus("save failed: "+err.Error(), true)
		return
	}
	a.storeCfg = cfg
	a.setStatus(msg, false)
	a.refresh(true)
}

func (a *relayApp) filteredEvents() []store.Event {
	q := strings.ToLower(strings.TrimSpace(a.searchQuery))
	kind := a.kindFilter
	out := make([]store.Event, 0, len(a.events))
	for _, ev := range a.events {
		if a.selectedPeer != "" && ev.From != a.selectedPeer && ev.To != a.selectedPeer {
			continue
		}
		if kind != "" && ev.Kind != kind {
			continue
		}
		if q != "" {
			hay := strings.ToLower(ev.From + " " + ev.To + " " + ev.Body + " " + ev.Kind)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func (a *relayApp) findEvent(seq int64) (store.Event, bool) {
	for i := len(a.events) - 1; i >= 0; i-- {
		if a.events[i].Seq == seq {
			return a.events[i], true
		}
	}
	return store.Event{}, false
}

func (a *relayApp) peerOptions() []string {
	opts := []string{"@all"}
	for _, p := range a.peers {
		if p.ID != "" && p.ID != "human" {
			opts = append(opts, p.ID)
		}
	}
	return opts
}

func (a *relayApp) claimsByOwner() map[string]int {
	counts := make(map[string]int)
	for _, c := range a.claims {
		counts[c.Owner]++
	}
	return counts
}

// post sends as the person and reports whether it went out, so that callers
// keep the text when it did not.
func (a *relayApp) post(room store.RoomMeta, to, kind string, replyTo int64, body string) bool {
	body = strings.TrimSpace(body)
	if body == "" {
		return false
	}
	if room.ID == "" {
		a.setStatus("Choose a room first", true)
		return false
	}
	ev, err := a.st.Send(room, store.SendRequest{
		From: "human", FromHarness: "human",
		To: firstOf(strings.TrimSpace(to), "@all"), Kind: firstOf(kind, store.KindMsg),
		ReplyTo: replyTo, Body: body,
	})
	if err != nil {
		a.setStatus("Could not send: "+err.Error(), true)
		return false
	}
	a.refresh(true)
	if !a.cfg.DemoMode && (a.storeCfg.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1") {
		go minamo.MaybeAutoPublish(a.st, room, ev)
	}
	return true
}

func (a *relayApp) sendComposed(body string) bool {
	if !a.post(a.activeRoom, a.composeTo, a.composeKind, a.replyToSeq, body) {
		return false
	}
	a.composeText = ""
	a.endReply()
	a.listState.ScrollToEnd()
	return true
}

func (a *relayApp) savePin() {
	k := strings.TrimSpace(a.pinKey)
	v := strings.TrimSpace(a.pinVal)
	if k == "" || v == "" || a.activeRoom.ID == "" {
		a.setStatus("pin requires key and value", true)
		return
	}
	if _, err := a.st.PinSet(a.activeRoom, k, v, "human"); err != nil {
		a.setStatus("pin failed: "+err.Error(), true)
		return
	}
	a.pinKey = ""
	a.pinVal = ""
	a.setStatus("pinned "+k, false)
	a.refresh(true)
}

func (a *relayApp) deletePin(key string) {
	if a.activeRoom.ID == "" {
		return
	}
	if err := a.st.PinDelete(a.activeRoom, key, "human"); err != nil {
		a.setStatus("unpin failed: "+err.Error(), true)
		return
	}
	a.setStatus("removed pin "+key, false)
	a.refresh(true)
}

func (a *relayApp) focusRexPane(blockID string) {
	if blockID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := rex.FocusBlock(ctx, blockID)
		a.updateUI(func() {
			if err != nil {
				a.setStatus("rex focus failed: "+err.Error(), true)
			} else {
				a.setStatus("Focused pane "+rex.ShortBlockID(blockID), false)
			}
		})
	}()
}

func (a *relayApp) saveMemoryNote() {
	title := strings.TrimSpace(a.memTitle)
	body := strings.TrimSpace(a.memBody)
	if title == "" || body == "" {
		a.setStatus("note requires title and body", true)
		return
	}
	var tags []string
	for _, part := range strings.Split(a.memTags, ",") {
		if t := strings.TrimSpace(part); t != "" {
			tags = append(tags, t)
		}
	}
	room := a.activeRoom
	br := memory.Open(a.st, room, "")
	if !br.Enabled() {
		a.setStatus("memory bridge is disabled", true)
		return
	}
	req := memory.SaveRequest{
		Title:  title,
		Body:   body,
		Tags:   tags,
		Author: "human",
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		note, err := br.Save(ctx, req)
		a.updateUI(func() {
			if err != nil {
				a.setStatus("memory save failed: "+err.Error(), true)
				return
			}
			if a.activeRoom.ID == room.ID {
				a.memTitle, a.memTags, a.memBody, a.noteFormOpen = "", "", "", false
			} else {
				d := a.drafts[room.ID]
				d.noteTitle, d.noteTags, d.noteBody, d.noteFormOpen = "", "", "", false
				a.drafts[room.ID] = d
			}
			_, _ = a.st.EmitMemoryEvent(room, "human", "human", "saved", note.ID, note.Title, memory.NormalizeWriteTarget(br.Config.WriteTarget))
			a.setStatus("saved memory note "+note.ID, false)
			a.refresh(true)
		})
	}()
}

func (a *relayApp) applyMemoryOnboarding(preset string) {
	cfg := a.st.LoadConfig()
	cfg.Memory.Onboarded = true
	switch preset {
	case "bridge+relay":
		cfg.Memory.Mode = memory.ModeBridge
		cfg.Memory.BridgeHarnesses = true
		cfg.Memory.WriteTarget = memory.WriteRelayMD
	case "bridge-ro":
		cfg.Memory.Mode = memory.ModeBridge
		cfg.Memory.BridgeHarnesses = true
		cfg.Memory.WriteTarget = memory.WriteNone
	case "relay-md":
		cfg.Memory.Mode = memory.ModeRelayMD
		cfg.Memory.BridgeHarnesses = false
		cfg.Memory.WriteTarget = memory.WriteRelayMD
	case "disabled":
		cfg.Memory.Mode = memory.ModeDisabled
		cfg.Memory.BridgeHarnesses = false
		cfg.Memory.WriteTarget = memory.WriteNone
	}
	a.onboardModalOpen = false
	a.saveConfig(cfg, "memory configured: "+preset)
}

func (a *relayApp) runMinamoAction(kind string) {
	if a.cfg.DemoMode {
		a.setStatus("minamo actions disabled in demo mode", true)
		return
	}
	cfg := a.st.LoadConfig()
	rk, err := minamo.ResolveKey(cfg.Minamo)
	if err != nil {
		a.setStatus("minamo key: "+err.Error(), true)
		return
	}
	room := a.activeRoom
	if (kind == "board" || kind == "room-page") && room.ID == "" {
		a.setStatus("select a room first", true)
		return
	}
	client := minamo.NewClient(rk, cfg.Minamo.StreamID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var msg string
		var actionErr error
		switch kind {
		case "board":
			rs := minamo.LoadRoomState(a.st, room.ID)
			if rs.BoardID != "" && rs.BoardState == "live" {
				_, _, actionErr = minamo.EndRoomBoard(ctx, client, a.st, room)
				msg = "ended room board"
			} else {
				b, _, err := minamo.StartRoomBoard(ctx, client, a.st, room, "", "")
				actionErr = err
				msg = "started board " + b.ID
			}
		case "room-page":
			res, err := minamo.SyncRoomPage(ctx, client, a.st, room, true)
			actionErr = err
			msg = fmt.Sprintf("room page synced (%s)", res.PageID)
		case "hub-page":
			res, err := minamo.SyncHubPage(ctx, client, a.st, true)
			actionErr = err
			msg = fmt.Sprintf("hub page synced (%s)", res.PageID)
		}
		a.updateUI(func() {
			if actionErr != nil {
				a.setStatus("minamo: "+actionErr.Error(), true)
				return
			}
			a.setStatus(msg, false)
			a.refresh(true)
		})
	}()
}

func (a *relayApp) runCleanStale() {
	d, err := store.ParseDurationDays(a.storeCfg.CleanOlderThan)
	if err != nil {
		d = 7 * 24 * time.Hour
	}
	res, err := a.st.Clean(store.CleanOptions{OlderThan: d, IncludeEmpty: true})
	if err != nil {
		a.setStatus("clean failed: "+err.Error(), true)
		return
	}
	a.setStatus(fmt.Sprintf("cleaned %d idle room(s), kept %d", len(res.Removed), res.Kept), false)
	a.refresh(true)
}

func (a *relayApp) refreshDesktopStatus() {
	a.desktopStatus = desktop.Status(desktop.Options{})
}

func (a *relayApp) runDesktopAction(install bool) {
	if a.desktopBusy {
		return
	}
	a.desktopBusy = true
	go func() {
		var (
			res desktop.Result
			err error
		)
		if install {
			res, err = desktop.Install(desktop.Options{})
		} else {
			res, err = desktop.Uninstall(desktop.Options{})
		}
		st := desktop.Status(desktop.Options{})
		a.updateUI(func() {
			a.desktopBusy = false
			a.desktopStatus = st
			if err != nil {
				a.setStatus("launcher: "+err.Error(), true)
				return
			}
			msg := res.Action
			if res.Path != "" {
				msg += " " + shortDir(res.Path)
			}
			if res.Note != "" {
				msg += " (" + res.Note + ")"
			}
			a.setStatus(msg, false)
		})
	}()
}

func (a *relayApp) copyText(c *ui.Context, text, label string) {
	c.WriteClipboard(text)
	a.setStatus("copied "+label, false)
}

func (a *relayApp) switchMode(next string) {
	next = store.NormalizeGUIMode(next)
	cfg := a.st.LoadConfig()
	cfg.GUI.Mode = next
	_ = a.st.SaveConfig(cfg)
	a.storeCfg = cfg
	a.mode = next

	if a.mainWin == nil {
		a.setStatus("GUI mode: "+next, false)
		return
	}
	if next == "menubar" {
		if err := a.ensureTray(); err != nil {
			a.setStatus("tray error: "+err.Error(), true)
			return
		}
		a.mainWin.Hide()
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		a.showPopover()
		a.setStatus("switched to menubar mode", false)
		return
	}
	if a.flyout != nil {
		a.flyout.Close()
	}
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	a.mainWin.Show()
	a.mainWin.Focus()
	a.setStatus("switched to window mode", false)
}

func (a *relayApp) openFullWindow() {
	if a.flyout != nil {
		a.flyout.Close()
	}
	if a.mainWin == nil {
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	a.mainWin.Show()
	a.mainWin.Focus()
}

func (a *relayApp) openQuestionCount() int {
	n := 0
	for _, r := range a.rooms {
		n += len(r.OpenQuestions)
	}
	return n
}

func (a *relayApp) totalPeers() int {
	n := 0
	for _, r := range a.rooms {
		n += r.ActivePeers
	}
	return n
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "1 day"
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

func shortDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
		dir = "~" + strings.TrimPrefix(dir, home)
	}
	if idx := strings.Index(dir, "/relay-demo-"); idx != -1 {
		tail := dir[idx+1:]
		if slash := strings.Index(tail, "/"); slash != -1 {
			return "demo/" + tail[slash+1:]
		}
		return "demo"
	}
	parts := strings.Split(strings.TrimSuffix(dir, "/"), "/")
	if len(parts) > 2 {
		return parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	return dir
}
