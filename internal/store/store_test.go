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

func TestStalePeerPruning(t *testing.T) {
	st := New(t.TempDir())
	st.PeerTTL = 30 * time.Millisecond
	room := RoomMeta{ID: "ttl-room", Name: "ttl"}

	if _, err := st.Join(room, JoinRequest{Name: "ghost", Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)

	peers, _, err := st.Who(room)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 0 {
		t.Fatalf("expected ghost peer to be pruned, got %+v", peers)
	}
	evs, _, err := st.Log(room, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[1].Type != EventTypePeerLeft || evs[1].Meta["reason"] != "timeout" {
		t.Fatalf("expected peer.left timeout event, got %+v", evs)
	}
}
