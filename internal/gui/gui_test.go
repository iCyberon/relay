//go:build !nogui

package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/store"
)

type seedMsg struct {
	ago  time.Duration
	req  store.SendRequest
	join *store.JoinRequest
}

func say(ago time.Duration, from, h, to, kind, body string, files ...string) seedMsg {
	return seedMsg{ago: ago, req: store.SendRequest{From: from, FromHarness: h, To: to, Kind: kind, Body: body, Attachments: files}}
}

func reply(m seedMsg, to int64) seedMsg {
	m.req.ReplyTo = to
	return m
}

func joins(ago time.Duration, name, h, model, role string) seedMsg {
	return seedMsg{ago: ago, join: &store.JoinRequest{Name: name, Harness: h, Model: model, Role: role, Replace: true}}
}

// seedRoom plays msgs into a room, then dates its events as msgs say.
func seedRoom(t *testing.T, st *store.Store, room store.RoomMeta, msgs []seedMsg) {
	t.Helper()
	for _, m := range msgs {
		var err error
		if m.join != nil {
			_, err = st.Join(room, *m.join)
		} else {
			_, err = st.Send(room, m.req)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(st.RoomPath(room.ID), "events.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	if len(lines) != len(msgs) {
		t.Fatalf("seeded %d events, file has %d", len(msgs), len(lines))
	}
	now := time.Now().UTC()
	var out bytes.Buffer
	for i, line := range lines {
		var e store.Event
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		e.Timestamp = now.Add(-msgs[i].ago)
		if msgs[i].join == nil {
			e.FromHarness = msgs[i].req.FromHarness
		}
		b, _ := json.Marshal(e)
		out.Write(append(b, '\n'))
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func seedTestApp(t *testing.T) (*relayApp, *store.Store, store.RoomMeta) {
	t.Helper()
	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "1")
	t.Setenv("MINAMO_KEY", "")

	st := store.New(t.TempDir())
	room := store.RoomMeta{ID: "room-storefront", Name: "storefront", Dir: "/Users/sam/Work/storefront"}
	const m = time.Minute
	seedRoom(t, st, room, []seedMsg{
		joins(58*m, "lead", "claude", "opus-5.6", "Plans the work, merges and ships"),
		joins(57*m, "tester", "codex", "gpt-5.5-codex", "Tests and speed"),
		joins(56*m, "designer", "antigravity", "gemini-3-pro", "Screens and motion"),
		say(52*m, "lead", "claude", "@all", store.KindStatus, "Starting the sign-in rework. I take `internal/auth`, everyone else stays out of it until I hand over."),
		say(41*m, "lead", "claude", "tester", store.KindHandoff, "Signing keys now rotate every 24 hours.\n\n- New keys are **Ed25519**, old ones still verify for 30 seconds\n- Every token carries a key id\n- `POST /login` returns `expires_in` next to `expires_at`\n\nPlease run the race tests and check the expiry path.", "internal/auth/jwt.go", "internal/auth/keys.go"),
		say(33*m, "tester", "codex", "lead", store.KindQuestion, "Should an expired refresh token return 401 or 403? The old mobile app only retries on one of them."),
		reply(say(31*m, "lead", "agent", "tester", store.KindAnswer, "401, with `code: TOKEN_EXPIRED`. The old app retries on 401 only."), 6),
		say(22*m, "designer", "antigravity", "@all", store.KindStatus, "The session banner counts down from `expires_in` and turns into a sign-in button at zero."),
		say(21*m, "designer", "antigravity", "@all", store.KindStatus, "Checked at 390, 820 and 1440 wide."),
		joins(14*m, "reviewer", "cursor", "sonnet-5.6", "Reads every change"),
		reply(say(9*m, "tester", "codex", "lead", store.KindDone, "All 28 sign-in tests pass with `-race`.\n\n```go\nfor i := range 32 {\n\tgo rotate(ctx, keys[i%2])\n}\n```\n\nThe slowest one takes 0.4 s. See #6 for the 401 rule."), 5),
		say(5*m, "human", "human", "lead", store.KindMsg, "Good. Ship it once the reviewer is happy."),
		say(2*m, "lead", "claude", "human", store.KindQuestion, "The reviewer found one thing for you to decide. When a key rotates, people on slow connections can hold a token signed by the old key.\n\n1. **Keep the 30 second overlap.** Nobody is signed out.\n2. **Cut over at once.** Simpler, but a few people sign in again.\n\nI would keep the overlap. Which one?"),
	})
	seedRoom(t, st, store.RoomMeta{ID: "room-payments", Name: "payments-api", Dir: "/Users/sam/Work/payments-api"}, []seedMsg{
		joins(49*m, "pi", "pi", "sonnet-5.6", "Billing"),
		joins(48*m, "gemini", "gemini", "gemini-3-pro", "Webhooks"),
		say(44*m, "pi", "pi", "gemini", store.KindHandoff, "Refund amounts are now whole cents."),
		say(38*m, "gemini", "gemini", "pi", store.KindStatus, "Webhook retries are safe to repeat."),
		say(37*m, "gemini", "gemini", "pi", store.KindStatus, "Added a test for the double delivery."),
		say(12*m, "pi", "pi", "@all", store.KindDone, "The webhook migration is checked on staging. Nothing left on my side."),
	})
	seedRoom(t, st, store.RoomMeta{ID: "room-ios", Name: "mobile-ios", Dir: "/Users/sam/Work/mobile-ios"}, []seedMsg{
		joins(40*m, "kiro", "kiro", "", "SwiftUI"),
		joins(39*m, "goose", "goose", "", "Build and signing"),
		joins(39*m, "droid", "droid", "", "Release notes"),
		joins(39*m, "copilot", "copilot", "", "Tests"),
		say(26*m, "goose", "goose", "@all", store.KindStatus, "The build is green again on Xcode 27."),
	})
	for i, name := range []string{"docs-portal", "edge-proxy", "sdk-go"} {
		meta := store.RoomMeta{ID: "room-" + name, Name: name, Dir: "/Users/sam/Work/" + name}
		seedRoom(t, st, meta, []seedMsg{say(time.Duration(i+3)*24*time.Hour, "claude", "claude", "@all", store.KindDone, "Finished.")})
		if _, err := st.Leave(meta, "claude"); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = st.Claim(room, store.ClaimRequest{Path: "internal/auth/", Owner: "lead", Note: "Sign-in rework"})
	_, _ = st.Claim(room, store.ClaimRequest{Path: "web/src/components/SessionBanner.tsx", Owner: "designer"})
	_, _ = st.PinSet(room, "Login contract", "POST /login returns token, expires_in and expires_at", "lead")
	_, _ = st.PinSet(room, "Do not touch", "The old mobile app only retries on 401", "tester")

	br := memory.Open(st, room, "")
	_, _ = br.Save(context.Background(), memory.SaveRequest{
		Title: "Key rotation", Body: "Ed25519 keys, a new one each day, 30 seconds of overlap.", Tags: []string{"auth"},
	})
	cfg := st.LoadConfig()
	cfg.Memory.Onboarded = true
	_ = st.SaveConfig(cfg)

	return newRelayApp(Config{Store: st, InitialRoom: room, StartDashboard: true}), st, room
}

func settle(tt *ui.Tester) {
	tt.Frame()
	for range 6 {
		tt.Advance(120 * time.Millisecond)
	}
	tt.Frame()
}

func wantTexts(t *testing.T, tt *ui.Tester, where string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("%s: missing %q; texts=%q", where, s, tt.Texts())
		}
	}
}

func lastFromHuman(t *testing.T, st *store.Store, room store.RoomMeta) store.Event {
	t.Helper()
	evs, _, err := st.Log(room, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].From == "human" {
			return evs[i]
		}
	}
	t.Fatal("nothing sent by the human")
	return store.Event{}
}

func TestEveryHarnessHasItsLogo(t *testing.T) {
	n := 0
	for _, s := range harness.All() {
		if _, ok := logoFor(s.ID); !ok {
			t.Errorf("no logo for %s", s.ID)
		}
		n++
	}
	if n < 25 {
		t.Fatalf("only %d harnesses checked", n)
	}
}

func TestLostHarnessIsRecovered(t *testing.T) {
	app, _, _ := seedTestApp(t)
	e, ok := app.findEvent(7)
	if !ok || e.FromHarness != "agent" {
		t.Fatalf("the seed should store #7 as agent, got %+v", e)
	}
	if got := app.harnessOf(e.From, e.FromHarness); got != "claude" {
		t.Fatalf("lead joined as claude, shown as %q", got)
	}
}

func TestOverviewAnswersAQuestion(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	settle(tt)
	wantTexts(t, tt, "overview", "Waiting for you", "storefront", "payments-api", "Quiet")

	q := app.rooms[0].OpenQuestions
	if app.openQuestionCount() != 1 {
		t.Fatalf("want one open question, got %d (%+v)", app.openQuestionCount(), q)
	}
	for _, r := range app.rooms {
		for _, q := range r.OpenQuestions {
			app.answerQuestion(r.Meta, q, "Keep the overlap.")
		}
	}
	settle(tt)
	got := lastFromHuman(t, st, room)
	if got.Kind != store.KindAnswer || got.ReplyTo != 13 || got.To != "lead" || got.Body != "Keep the overlap." {
		t.Fatalf("wrong answer: %+v", got)
	}
	if app.openQuestionCount() != 0 || tt.HasText("Waiting for you") {
		t.Fatal("the answered question still waits")
	}
}

func TestRoomFiltersRepliesAndPanel(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	settle(tt)
	app.selectRoom(room)
	settle(tt)
	wantTexts(t, tt, "room", "Answer lead", "Agents", "Claimed files", "login-contract", "Key rotation")

	app.selectedPeer = "tester"
	for _, e := range app.filteredEvents() {
		if e.From != "tester" && e.To != "tester" {
			t.Fatalf("filter let through %+v", e)
		}
	}
	app.selectedPeer = ""

	if err := tt.Click("Answer lead"); err != nil {
		t.Fatal(err)
	}
	if app.replyToSeq != 13 || app.composeTo != "lead" || app.composeKind != store.KindAnswer {
		t.Fatalf("reply not set up: #%d to %s as %s", app.replyToSeq, app.composeTo, app.composeKind)
	}
	app.sendComposed("Keep it")
	if got := lastFromHuman(t, st, room); got.ReplyTo != 13 || got.Kind != store.KindAnswer {
		t.Fatalf("wrong reply: %+v", got)
	}
	if app.replyToSeq != 0 || app.composeTo != "@all" || app.composeKind != store.KindMsg {
		t.Fatalf("the reply stuck: #%d to %s as %s", app.replyToSeq, app.composeTo, app.composeKind)
	}

	app.panelOpen = false
	settle(tt)
	if tt.HasText("Claimed files") {
		t.Fatal("the panel is closed but still shows")
	}
	app.jump(6)
	settle(tt)
	wantTexts(t, tt, "after a jump", "401 or 403")
}

func TestSettingsSave(t *testing.T) {
	app, st, _ := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	app.showSettings()
	settle(tt)
	wantTexts(t, tt, "settings", "General", "Shared notes", "Menu bar")
	if !tt.HasText("Applications folder") && !tt.HasText("Application launcher") && !tt.HasText("Start Menu shortcut") {
		t.Fatalf("missing desktop launcher row in settings; texts=%q", tt.Texts())
	}
	if err := tt.Click("Menu bar"); err != nil {
		t.Fatal(err)
	}
	if got := st.LoadConfig().GUI.Mode; got != "menubar" {
		t.Fatalf("mode saved as %q", got)
	}
	// A field left by a shortcut never loses the focus, but keeps its text.
	app.setMemFolder = "/Users/sam/notes"
	app.tab = tabDashboard
	settle(tt)
	if got := st.LoadConfig().Memory.FolderPath; got != "/Users/sam/notes" {
		t.Fatalf("folder saved as %q", got)
	}
}

func TestPopover(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.popoverView, 400, 540)
	settle(tt)
	wantTexts(t, tt, "popover", "storefront", "lead asks in storefront")

	// A reply begun in the window survives a message sent from here.
	app.composeText, app.composeTo, app.replyToSeq, app.composeKind = "half a reply", "tester", 6, store.KindAnswer
	if err := tt.Click("Message storefront instead"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("From the menu bar")
	settle(tt)
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := lastFromHuman(t, st, room); got.Body != "From the menu bar" || got.To != "@all" || got.ReplyTo != 0 {
		t.Fatalf("wrong message: %+v", got)
	}
	if app.composeText != "half a reply" || app.composeTo != "tester" || app.replyToSeq != 6 {
		t.Fatalf("the window's draft changed: %q to %s, #%d", app.composeText, app.composeTo, app.replyToSeq)
	}

	// With nothing begun for the room, the field answers the question above it.
	shown, ok := app.popShown()
	if !ok || shown.ev.From != "lead" {
		t.Fatalf("expected lead's question, got %+v", shown)
	}
	q := shown.ev
	*app.answerDraft(room, q) = "Keep the overlap."
	settle(tt)
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	if got := lastFromHuman(t, st, room); got.ReplyTo != q.Seq || got.To != q.From || got.Kind != store.KindAnswer {
		t.Fatalf("not an answer: %+v", got)
	}
}

func ask(t *testing.T, st *store.Store, room store.RoomMeta, from, body string) store.Event {
	t.Helper()
	e, err := st.Send(room, store.SendRequest{From: from, FromHarness: "pi", To: "human", Kind: store.KindQuestion, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPopoverHoldsTheQuestionBeingAnswered(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.popoverView, 400, 540)
	settle(tt)
	field, ok := tt.Find("Answer lead")
	if !ok {
		t.Fatalf("no answer field: %q", tt.Texts())
	}
	tt.ClickAt(field.X+20, field.Y+field.H/2)
	tt.Type("Keep the")
	settle(tt)

	// Another room asks and moves to the top, then lead's question is settled elsewhere.
	other := store.RoomMeta{ID: "room-payments", Name: "payments-api"}
	ask(t, st, other, "pi", "Which currency?")
	app.refresh(true)
	settle(tt)
	if app.rooms[0].Meta.ID != other.ID {
		t.Fatalf("the test needs payments-api first, got %s", app.rooms[0].Meta.ID)
	}
	if _, err := st.Send(room, store.SendRequest{From: "human", FromHarness: "human", To: "lead", Kind: store.KindAnswer, ReplyTo: 13, Body: "elsewhere"}); err != nil {
		t.Fatal(err)
	}
	app.refresh(true)
	settle(tt)
	tt.Type(" overlap")
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := lastFromHuman(t, st, room); got.Body != "Keep the overlap" || got.To != "lead" || got.ReplyTo != 13 {
		t.Fatalf("the answer went astray: %+v", got)
	}
	wantTexts(t, tt, "after the answer", "pi asks in payments-api", "Answer pi")
}

func TestPopoverCanWriteToTheRoomWhileAQuestionWaits(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.popoverView, 400, 540)
	settle(tt)
	if err := tt.Click("Message storefront instead"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("x")
	settle(tt)
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	tt.Type("To the room")
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := lastFromHuman(t, st, room); got.Body != "To the room" || got.To != "@all" || got.ReplyTo != 0 {
		t.Fatalf("wrong message: %+v", got)
	}

	// Something begun for the room waits while the question is answered.
	tt.Type("half a message")
	settle(tt)
	if err := tt.Click("Answer lead"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("Yes")
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := lastFromHuman(t, st, room); got.Body != "Yes" || got.To != "lead" || got.ReplyTo != 13 {
		t.Fatalf("wrong answer: %+v", got)
	}
	if app.popCompose != "half a message" {
		t.Fatalf("the room message was lost: %q", app.popCompose)
	}
	app.selectRoom(store.RoomMeta{ID: "room-payments", Name: "payments-api"})
	settle(tt)
	app.selectRoom(room)
	settle(tt)
	if !app.popToRoom || app.popCompose != "half a message" {
		t.Fatalf("the room message did not come back: %v %q", app.popToRoom, app.popCompose)
	}
}

func TestSettingsKeepOutsideChanges(t *testing.T) {
	app, st, _ := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	app.showSettings()
	settle(tt)
	cfg := st.LoadConfig()
	cfg.Memory.FolderPath = "/from/the/command/line"
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	app.setMemRecallCmd = "find-notes"
	app.setMinamoURL = "not a url"
	app.tab = tabDashboard
	settle(tt)
	got := st.LoadConfig()
	if got.Memory.FolderPath != "/from/the/command/line" || got.Memory.RecallCmd != "find-notes" || got.Minamo.APIURL != "" {
		t.Fatalf("saved folder %q, command %q, address %q", got.Memory.FolderPath, got.Memory.RecallCmd, got.Minamo.APIURL)
	}
	if msg, isErr := app.currentStatus(); !isErr || !strings.Contains(msg, "address was not saved") {
		t.Fatalf("the bad address went unsaid: %q", msg)
	}
}

func TestDraftsStayInTheirRoom(t *testing.T) {
	app, _, room := seedTestApp(t)
	app.selectRoom(room)
	app.composeText, app.composeTo, app.pinVal, app.pinFormOpen = "for storefront", "lead", "a pin", true
	other := store.RoomMeta{ID: "room-payments", Name: "payments-api"}
	app.selectRoom(other)
	if app.composeText != "" || app.composeTo != "@all" || app.pinVal != "" || app.pinFormOpen {
		t.Fatalf("a draft followed into another room: %q to %s, pin %q", app.composeText, app.composeTo, app.pinVal)
	}
	app.selectRoom(room)
	if app.composeText != "for storefront" || app.composeTo != "lead" || app.pinVal != "a pin" {
		t.Fatalf("the draft was lost: %q to %s, pin %q", app.composeText, app.composeTo, app.pinVal)
	}
}

func TestFailedSendKeepsTheText(t *testing.T) {
	app, _, _ := seedTestApp(t)
	app.activeRoom = store.RoomMeta{}
	app.composeText = "do not lose me"
	if app.sendComposed(app.composeText) || app.composeText != "do not lose me" {
		t.Fatalf("the text is gone: %q", app.composeText)
	}
}

func TestThreadFollowsAgainAfterAJump(t *testing.T) {
	app, st, room := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 560)
	app.selectRoom(room)
	settle(tt)
	if !app.listState.AtEnd() {
		t.Fatal("a room should open at its end")
	}
	app.jump(4)
	settle(tt)
	if app.listState.AtEnd() {
		t.Fatal("the jump did not leave the end")
	}
	tt.Scroll(600, 300, 0, 9000)
	settle(tt)
	if !app.listState.AtEnd() {
		t.Fatal("could not scroll back to the end")
	}
	body := strings.Repeat("A new message that takes some room. ", 12)
	if _, err := st.Send(room, store.SendRequest{From: "lead", FromHarness: "claude", To: "@all", Kind: store.KindStatus, Body: body}); err != nil {
		t.Fatal(err)
	}
	app.refresh(true)
	settle(tt)
	settle(tt)
	if !app.listState.AtEnd() {
		t.Fatal("the thread stopped following new messages")
	}
}

func TestMessageActionsHoldUnderThePointer(t *testing.T) {
	app, _, room := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	app.selectRoom(room)
	settle(tt)
	at, ok := tt.Find("Checked at 390, 820 and 1440 wide.")
	if !ok {
		t.Fatalf("no such message: %q", tt.Texts())
	}
	tt.Move(at.X+20, at.Y+at.H/2)
	settle(tt)
	copyBtn, ok := tt.Access("Copy text")
	if !ok {
		t.Fatal("no actions on the row under the pointer")
	}
	b := copyBtn.Bounds
	for range 4 {
		tt.Move(b.X+b.W/2, b.Y+b.H/2)
		settle(tt)
		if _, ok := tt.Access("Copy text"); !ok {
			t.Fatal("the actions went away under the pointer")
		}
	}
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	if got := tt.Clipboard(); !strings.HasPrefix(got, "Checked at 390") {
		t.Fatalf("copied %q", got)
	}
}

func TestFoldMarkdown(t *testing.T) {
	if s, cut := foldMarkdown("short"); cut || s != "short" {
		t.Fatal("a short body must stay whole")
	}
	s, cut := foldMarkdown("Intro\n```go\n" + strings.Repeat("line of code here\n", 90) + "```\nEnd")
	if !cut || strings.Count(s, "```")%2 != 0 {
		t.Fatalf("a cut code block must be closed: %q", s[len(s)-40:])
	}
}

func TestNoticesAreToldInOneLine(t *testing.T) {
	now := time.Now()
	ev := func(seq int64, typ, from string) store.Event {
		return store.Event{Seq: seq, Type: typ, From: from, Timestamp: now}
	}
	rows := buildThread([]store.Event{
		ev(1, store.EventTypePeerJoined, "pi"),
		ev(2, store.EventTypePeerPing, "relay"),
		ev(3, store.EventTypePeerPong, "pi"),
		ev(4, store.EventTypeMsg, "pi"),
		ev(5, store.EventTypeMsg, "pi"),
	})
	if len(rows) != 3 || rows[1].joined || !rows[2].joined {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	if got := noticeSummary(rows[0].notices); got != "pi joined" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderPreview(t *testing.T) {
	outDir := os.Getenv("RELAY_GUI_SNAPSHOT_DIR")
	if outDir == "" {
		t.Skip("set RELAY_GUI_SNAPSHOT_DIR to render previews")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, tt *ui.Tester) {
		t.Helper()
		settle(tt)
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	app, _, room := seedTestApp(t)
	tt := ui.NewTester(app.view, 1200, 760)
	tt.SetScale(2)
	save("overview", tt)
	app.selectRoom(room)
	save("room", tt)
	app.jump(4)
	save("room-top", tt)
	app.showSettings()
	save("settings", tt)
	app.roomPickerOpen = true
	save("picker", tt)

	app.roomPickerOpen = false
	app.selectRoom(room)
	app.flush = true
	win := ui.NewTester(app.view, 1200, 760)
	win.SetScale(2)
	win.SetTitleBar(ui.TitleBar{Height: toolbarH, Right: 138, Bottom: toolbarH})
	save("room-windows", win)
	app.flush = false

	empty := store.RoomMeta{ID: "room-new", Name: "new-room", Dir: "/Users/sam/Work/new-room"}
	app.selectRoom(empty)
	save("room-empty", tt)

	small := ui.NewTester(app.view, 880, 560)
	small.SetScale(2)
	app.roomPickerOpen = false
	app.selectRoom(room)
	save("room-small", small)

	pop := ui.NewTester(app.popoverView, 400, 540)
	pop.SetScale(2)
	save("popover", pop)

	sheet := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(&app.theme)
		c.Root().Background(colPanel)
		ui.Row(c).Fill().Wrap().Gap(18).Padding(24).Children(func() {
			for _, s := range harness.All() {
				ui.Column(c.Key(s.ID)).Width(84).Gap(8).AlignItems(ui.Center).Children(func() {
					avatar(c, s.ID, s.ID, 44)
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						avatar(c, s.ID, s.ID, 18)
						ui.Text(c, s.ID).FontSize(12).TextColor(colMuted)
					})
				})
			}
		})
	}, 760, 480)
	sheet.SetScale(2)
	save("logos", sheet)
}
