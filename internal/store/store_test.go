package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestResolveRoom(t *testing.T) {
	r1, err := ResolveRoom("Auth Refactor!", "")
	if err != nil {
		t.Fatalf("ResolveRoom explicit: %v", err)
	}
	if r1.ID != "room-auth-refactor" {
		t.Fatalf("unexpected explicit room id: %q", r1.ID)
	}

	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(tmp, "services", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	rootRoom, err := ResolveRoom("", tmp)
	if err != nil {
		t.Fatalf("ResolveRoom root: %v", err)
	}
	subRoom, err := ResolveRoom("", sub)
	if err != nil {
		t.Fatalf("ResolveRoom sub: %v", err)
	}
	if rootRoom.ID != subRoom.ID {
		t.Fatalf("expected subdir room %q to match root room %q", subRoom.ID, rootRoom.ID)
	}
}

func TestJoinWhoSendInboxLeave(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "test-room", Name: "test"}

	j1, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude", Model: "opus", Role: "backend"})
	if err != nil {
		t.Fatalf("join claude: %v", err)
	}
	if j1.Peer.ID != "claude" || j1.Cursor != 1 {
		t.Fatalf("unexpected join1: %+v", j1)
	}

	j2, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude"})
	if err != nil {
		t.Fatalf("join duplicate claude: %v", err)
	}
	if j2.Peer.ID != "claude-2" {
		t.Fatalf("expected disambiguated id claude-2, got %q", j2.Peer.ID)
	}

	j3, err := st.Join(room, JoinRequest{Name: "codex", Harness: "codex", Model: "gpt-5"})
	if err != nil {
		t.Fatalf("join codex: %v", err)
	}

	peers, lastSeq, err := st.Who(room)
	if err != nil {
		t.Fatalf("who: %v", err)
	}
	if len(peers) != 3 || lastSeq != 3 {
		t.Fatalf("expected 3 peers and seq 3, got %d peers seq %d", len(peers), lastSeq)
	}

	if _, err := st.Send(room, SendRequest{From: "claude", To: "codex", Kind: KindHandoff, Body: "API ready"}); err != nil {
		t.Fatalf("send direct: %v", err)
	}
	if _, err := st.Send(room, SendRequest{From: "claude", To: "claude-2", Body: "secret"}); err != nil {
		t.Fatalf("send other: %v", err)
	}

	peeked, _, err := st.Inbox(room, InboxOptions{As: j3.Peer.ID, After: -1, Peek: true})
	if err != nil {
		t.Fatalf("inbox peek: %v", err)
	}
	if len(peeked) != 1 || peeked[0].Body != "API ready" {
		t.Fatalf("unexpected peeked inbox: %+v", peeked)
	}

	consumed, _, err := st.Inbox(room, InboxOptions{As: j3.Peer.ID, After: -1, Peek: false})
	if err != nil {
		t.Fatalf("inbox consume: %v", err)
	}
	if len(consumed) != 1 || consumed[0].Body != "API ready" {
		t.Fatalf("unexpected consumed inbox: %+v", consumed)
	}

	empty, _, err := st.Inbox(room, InboxOptions{As: j3.Peer.ID, After: -1, Peek: true})
	if err != nil {
		t.Fatalf("inbox empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty inbox after consume, got %+v", empty)
	}

	if _, err := st.Leave(room, j2.Peer.ID); err != nil {
		t.Fatalf("leave: %v", err)
	}
	peers, _, err = st.Who(room)
	if err != nil {
		t.Fatalf("who after leave: %v", err)
	}
	if len(peers) != 2 {
		t.Fatalf("expected 2 peers after leave, got %d", len(peers))
	}
}

func TestWaitCheckBeforeBlockAndLiveWakeup(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "wait-room", Name: "wait"}

	j1, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Join(room, JoinRequest{Name: "codex", Harness: "codex"}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.Send(room, SendRequest{From: "codex", To: "claude", Body: "already here"}); err != nil {
		t.Fatal(err)
	}
	evs, next, err := st.Wait(context.Background(), room, WaitOptions{
		As:      "claude",
		After:   j1.Cursor,
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("wait check-before-block error: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("expected 2 events (join+msg), got %+v", evs)
	}

	start := time.Now()
	go func() {
		time.Sleep(40 * time.Millisecond)
		_, _ = st.Send(room, SendRequest{From: "codex", To: "claude", Body: "live ping"})
	}()
	evs, _, err = st.Wait(context.Background(), room, WaitOptions{
		As:      "claude",
		After:   next,
		Timeout: 2 * time.Second,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("live wait error: %v", err)
	}
	if len(evs) != 1 || evs[0].Body != "live ping" {
		t.Fatalf("unexpected live events: %+v", evs)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("expected fast wakeup (<300ms), took %v", elapsed)
	}

	_, _, err = st.Wait(context.Background(), room, WaitOptions{
		As:      "claude",
		After:   evs[0].Seq,
		Timeout: 60 * time.Millisecond,
	})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout, got %v", err)
	}
}

func TestConcurrentSendSequentialSeq(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "conc-room", Name: "conc"}

	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			if _, err := st.Send(room, SendRequest{From: "worker", To: "@all", Body: "msg"}); err != nil {
				t.Errorf("send %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	evs, lastSeq, err := st.Log(room, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != n || lastSeq != n {
		t.Fatalf("expected %d events and lastSeq %d, got %d / %d", n, n, len(evs), lastSeq)
	}
	for i, ev := range evs {
		want := int64(i + 1)
		if ev.Seq != want {
			t.Fatalf("event %d has seq %d, want %d", i, ev.Seq, want)
		}
	}
}

func TestStalePeerPingAndPruning(t *testing.T) {
	st := New(t.TempDir())
	st.PingAfter = 35 * time.Millisecond
	st.PingGrace = 45 * time.Millisecond
	room := RoomMeta{ID: "ttl-room", Name: "ttl"}

	if _, err := st.Join(room, JoinRequest{Name: "ghost", Harness: "codex", Model: "gpt-5", Role: "tests"}); err != nil {
		t.Fatal(err)
	}

	time.Sleep(45 * time.Millisecond)
	peers, _, err := st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].Status != StatusPinged {
		t.Fatalf("expected ghost to be pinged before prune, got %+v", peers)
	}

	if _, err := st.Pong(room, "ghost", "running tests"); err != nil {
		t.Fatalf("pong: %v", err)
	}
	peers, _, err = st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].Status != StatusActive {
		t.Fatalf("expected ghost active after pong, got %+v", peers)
	}

	time.Sleep(45 * time.Millisecond)
	peers, _, err = st.Who(room)
	if err != nil || len(peers) != 1 || peers[0].Status != StatusPinged {
		t.Fatalf("expected second ping after idle, got %+v err=%v", peers, err)
	}

	time.Sleep(55 * time.Millisecond)
	peers, _, err = st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 0 {
		t.Fatalf("expected ghost pruned after unanswered ping, got %+v", peers)
	}
	evs, _, err := st.Log(room, 20)
	if err != nil {
		t.Fatal(err)
	}
	last := evs[len(evs)-1]
	if last.Type != EventTypePeerLeft || last.Meta["reason"] != "ping_timeout" {
		t.Fatalf("expected peer.left ping_timeout, got %+v", last)
	}

	if _, err := st.Pong(room, "ghost", "back online"); err != nil {
		t.Fatalf("restore via pong: %v", err)
	}
	peers, _, err = st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].Harness != "codex" || peers[0].Model != "gpt-5" || peers[0].Role != "tests" {
		t.Fatalf("expected ghost restored with metadata, got %+v", peers)
	}
}

func TestLiveWaitNeverPingedOrPruned(t *testing.T) {
	st := New(t.TempDir())
	st.PingAfter = 30 * time.Millisecond
	st.PingGrace = 30 * time.Millisecond
	st.HeartbeatInterval = 15 * time.Millisecond
	room := RoomMeta{ID: "wait-alive-room", Name: "wait-alive"}

	j, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude"})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = st.Wait(ctx, room, WaitOptions{As: "claude", After: j.Cursor, Timeout: 250 * time.Millisecond})
	}()

	time.Sleep(120 * time.Millisecond)
	peers, _, err := st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].Status != StatusWaiting {
		t.Fatalf("expected waiting peer to stay alive, got %+v", peers)
	}
	evs, _, err := st.Log(room, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Type == EventTypePeerPing || ev.Type == EventTypePeerLeft {
			t.Fatalf("live waiting peer must not be pinged or evicted, saw %+v", ev)
		}
	}
	cancel()
	<-done
}

func TestMatchesPeerPingPong(t *testing.T) {
	pingClaude := Event{Type: EventTypePeerPing, From: "relay", To: "claude"}
	if !MatchesPeer(pingClaude, "claude", nil, false) {
		t.Fatal("expected claude ping to match claude")
	}
	if MatchesPeer(pingClaude, "codex", nil, false) {
		t.Fatal("expected claude ping not to match codex")
	}
	pongAll := Event{Type: EventTypePeerPong, From: "claude", To: "@all"}
	if MatchesPeer(pongAll, "codex", nil, false) {
		t.Fatal("expected broadcast pong not to wake unrelated peer")
	}
	pongDirect := Event{Type: EventTypePeerPong, From: "claude", To: "codex"}
	if !MatchesPeer(pongDirect, "codex", nil, false) {
		t.Fatal("expected direct pong to match target peer")
	}
}

func TestListRoomsRichSummary(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "room-rich", Name: "rich", Dir: "/tmp/rich"}
	if _, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude", Model: "opus"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Send(room, SendRequest{From: "claude", To: "codex", Kind: KindQuestion, Body: "ready to merge?"}); err != nil {
		t.Fatal(err)
	}
	rooms, err := st.ListRooms()
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 1 {
		t.Fatalf("expected 1 room, got %d", len(rooms))
	}
	r := rooms[0]
	if len(r.Peers) != 1 || r.LastEvent == nil || r.LastEvent.Body != "ready to merge?" {
		t.Fatalf("unexpected rich summary: %+v", r)
	}
	if !r.NeedsAttention {
		t.Fatal("expected NeedsAttention=true for open question")
	}
	if len(r.RecentTimestamps) != 2 {
		t.Fatalf("expected 2 recent timestamps, got %d", len(r.RecentTimestamps))
	}
}

func TestClaimsConflictsAndAutoRelease(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "room-claims", Name: "claims"}
	_, _ = st.Join(room, JoinRequest{Name: "claude", Harness: "claude"})
	_, _ = st.Join(room, JoinRequest{Name: "codex", Harness: "codex"})

	if _, err := st.Claim(room, ClaimRequest{Path: "internal/auth/", Owner: "claude", Note: "jwt refactor"}); err != nil {
		t.Fatalf("claim dir: %v", err)
	}
	res, err := st.Claim(room, ClaimRequest{Path: "internal/auth/jwt.go", Owner: "codex"})
	if !errors.Is(err, ErrClaimConflict) || res.Conflict == nil || res.Conflict.Owner != "claude" {
		t.Fatalf("expected conflict with claude, got res=%+v err=%v", res, err)
	}
	if _, err := st.Claim(room, ClaimRequest{Path: "internal/auth/jwt.go", Owner: "codex", Force: true}); err != nil {
		t.Fatalf("force claim: %v", err)
	}
	claims, err := st.Claims(room)
	if err != nil || len(claims) != 1 || claims[0].Owner != "codex" {
		t.Fatalf("unexpected claims after force: %+v err=%v", claims, err)
	}

	if _, err := st.Leave(room, "codex"); err != nil {
		t.Fatal(err)
	}
	claims, _ = st.Claims(room)
	if len(claims) != 0 {
		t.Fatalf("expected claim auto-released on leave, got %+v", claims)
	}
}

func TestPinsAndJoinSurfacesContext(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "room-pins", Name: "pins"}
	if _, err := st.PinSet(room, "api-contract", "POST /login -> {token, expires_in}", "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Claim(room, ClaimRequest{Path: "cmd/api/main.go", Owner: "claude"}); err != nil {
		t.Fatal(err)
	}
	j, err := st.Join(room, JoinRequest{Name: "codex", Harness: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Pins) != 1 || j.Pins[0].Key != "api-contract" || len(j.Claims) != 1 {
		t.Fatalf("expected join to surface pins and claims, got %+v", j)
	}
	if err := st.PinDelete(room, "api-contract", "claude"); err != nil {
		t.Fatal(err)
	}
	pins, _ := st.Pins(room)
	if len(pins) != 0 {
		t.Fatalf("expected pin removed, got %+v", pins)
	}
}

func TestCleanAndAdvice(t *testing.T) {
	st := New(t.TempDir())
	if d, err := ParseDurationDays("7d"); err != nil || d != 7*24*time.Hour {
		t.Fatalf("ParseDurationDays(7d) = %v %v", d, err)
	}

	activeRoom := RoomMeta{ID: "room-active", Name: "active"}
	_, _ = st.Join(activeRoom, JoinRequest{Name: "claude", Harness: "claude"})

	for i := 0; i < 3; i++ {
		idleRoom := RoomMeta{ID: "room-idle-" + string(rune('a'+i)), Name: "idle"}
		_, _ = st.Send(idleRoom, SendRequest{From: "claude", To: "@all", Body: "done"})
		_, _ = st.Leave(idleRoom, "claude")
	}

	cfg := StoreConfig{CleanOlderThan: "1ms"}
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)

	adv, err := st.CheckCleanupAdvice()
	if err != nil {
		t.Fatal(err)
	}
	if !adv.Suggest || adv.StaleCount != 3 {
		t.Fatalf("expected cleanup suggestion for 3 stale rooms, got %+v", adv)
	}
	adv2, _ := st.CheckCleanupAdvice()
	if adv2.Suggest {
		t.Fatalf("expected suggestion throttled within 24h, got %+v", adv2)
	}

	dry, err := st.Clean(CleanOptions{OlderThan: time.Millisecond, DryRun: true})
	if err != nil || len(dry.Removed) != 3 || dry.Kept != 1 {
		t.Fatalf("unexpected dry-run clean: %+v err=%v", dry, err)
	}

	cfg.AutoClean = true
	cfg.LastAutoClean = time.Time{}
	_ = st.SaveConfig(cfg)
	adv3, err := st.CheckCleanupAdvice()
	if err != nil || adv3.AutoCleaned != 3 {
		t.Fatalf("expected auto-clean of 3 idle rooms, got %+v err=%v", adv3, err)
	}
	rooms, _ := st.ListRooms()
	if len(rooms) != 1 || rooms[0].Meta.ID != "room-active" {
		t.Fatalf("expected only active room kept, got %+v", rooms)
	}
}

func TestPeerRexBlockPreserved(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "room-rex", Name: "rex"}
	j, err := st.Join(room, JoinRequest{Name: "claude", Harness: "claude", RexBlock: "block:01a2b3ca-test"})
	if err != nil {
		t.Fatal(err)
	}
	if j.Peer.RexBlock != "block:01a2b3ca-test" {
		t.Fatalf("expected rex block on join, got %q", j.Peer.RexBlock)
	}
	peers, _, err := st.Who(room)
	if err != nil || len(peers) != 1 || peers[0].RexBlock != "block:01a2b3ca-test" {
		t.Fatalf("expected rex block in who, got %+v err=%v", peers, err)
	}

	if _, err := st.Leave(room, "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pong(room, "claude", "back"); err != nil {
		t.Fatal(err)
	}
	peers, _, err = st.Who(room)
	if err != nil || len(peers) != 1 || peers[0].RexBlock != "block:01a2b3ca-test" {
		t.Fatalf("expected rex block preserved on restore, got %+v err=%v", peers, err)
	}
}

func TestSendRestoresHarnessAfterPruneAndOverridesAgentFallback(t *testing.T) {
	st := New(t.TempDir())
	room := RoomMeta{ID: "room-harness", Name: "harness"}
	_, err := st.Join(room, JoinRequest{
		Name:     "worker",
		Harness:  "codex",
		Model:    "gpt-5-codex",
		Role:     "tests",
		RexBlock: "block:codex-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.Leave(room, "worker"); err != nil {
		t.Fatal(err)
	}

	ev, err := st.Send(room, SendRequest{From: "worker", To: "@all", Body: "after prune"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.FromHarness != "codex" {
		t.Fatalf("expected event harness codex, got %q", ev.FromHarness)
	}
	peers, _, err := st.Who(room)
	if err != nil || len(peers) != 1 {
		t.Fatalf("expected 1 peer, got %+v err=%v", peers, err)
	}
	p := peers[0]
	if p.Harness != "codex" || p.Model != "gpt-5-codex" || p.Role != "tests" || p.RexBlock != "block:codex-1" {
		t.Fatalf("expected restored codex metadata, got %+v", p)
	}

	// Simulate an existing peer entry stored with generic "agent" harness.
	roomPath := st.RoomPath(room.ID)
	err = withRoomLock(roomPath, func() error {
		pm := st.readPeersLocked(roomPath)
		w := pm["worker"]
		w.Harness = "agent"
		w.Model = ""
		w.Role = ""
		w.RexBlock = ""
		pm["worker"] = w
		return st.writePeersLocked(roomPath, pm)
	})
	if err != nil {
		t.Fatal(err)
	}

	ev2, err := st.Send(room, SendRequest{From: "worker", To: "@all", Body: "upgrade from agent"})
	if err != nil {
		t.Fatal(err)
	}
	if ev2.FromHarness != "codex" {
		t.Fatalf("expected event harness upgraded to codex, got %q", ev2.FromHarness)
	}
	peers, _, err = st.Who(room)
	if err != nil || len(peers) != 1 {
		t.Fatalf("expected 1 peer, got %+v err=%v", peers, err)
	}
	if peers[0].Harness != "codex" || peers[0].Model != "gpt-5-codex" || peers[0].Role != "tests" || peers[0].RexBlock != "block:codex-1" {
		t.Fatalf("expected stored agent peer upgraded to codex metadata, got %+v", peers[0])
	}
}

func TestOpenQuestions(t *testing.T) {
	now := time.Now()
	ev := func(seq int64, from, to, kind string, replyTo int64, age time.Duration) Event {
		return Event{Seq: seq, Type: EventTypeMsg, From: from, To: to, Kind: kind, ReplyTo: replyTo, Timestamp: now.Add(-age)}
	}
	evs := []Event{
		ev(1, "claude", "human", KindQuestion, 0, 30*time.Hour),
		ev(2, "codex", "@human", KindQuestion, 0, 3*time.Hour),
		ev(3, "pi", "human", KindQuestion, 0, 2*time.Hour),
		ev(4, "claude", "codex", KindQuestion, 0, 2*time.Hour),
		ev(5, "human", "codex", KindAnswer, 2, time.Hour),
		ev(6, "cursor", "human", KindQuestion, 0, time.Minute),
		ev(7, "human", "@all", KindAnswer, 6, time.Second),
	}
	got := OpenQuestions(evs, now)
	if len(got) != 1 || got[0].Seq != 3 {
		t.Fatalf("expected only #3 to be open, got %+v", got)
	}

	// Answering one of an agent's questions leaves its other one open.
	two := []Event{
		ev(1, "claude", "human", KindQuestion, 0, time.Hour),
		ev(2, "claude", "human", KindQuestion, 0, time.Hour),
		ev(3, "human", "claude", KindAnswer, 1, time.Minute),
	}
	if got := OpenQuestions(two, now); len(got) != 1 || got[0].Seq != 2 {
		t.Fatalf("expected #2 to stay open, got %+v", got)
	}
}
