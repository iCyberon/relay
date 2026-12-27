package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/store"
)

func TestRexOSC7501Transitions(t *testing.T) {
	t.Setenv("OSC7577_TOKEN", "")
	now := time.Now()
	room := store.RoomMeta{ID: "room-rex", Name: "rex-room", Dir: t.TempDir()}
	m := New(Config{
		Store:        store.New(t.TempDir()),
		InitialRoom:  room,
		GraphicsMode: "off",
		NotifyMode:   "auto",
		RexMode:      "on",
	})
	m.width = 128
	m.height = 30

	next, _ := m.Update(refreshMsg{
		rooms: []store.RoomSummary{{Meta: room, ActivePeers: 0}},
	})
	m = next.(Model)
	if !strings.Contains(m.pendingAlertSeq, "\x1b]7501;state=idle") {
		t.Fatalf("expected idle OSC 7501, got %q", m.pendingAlertSeq)
	}
	next, _ = m.Update(clearAlertMsg{})
	m = next.(Model)
	if m.pendingAlertSeq != "" {
		t.Fatalf("expected clearAlertMsg to clear pendingAlertSeq, got %q", m.pendingAlertSeq)
	}

	next, _ = m.Update(refreshMsg{
		rooms: []store.RoomSummary{{Meta: room, ActivePeers: 1}},
		peers: []store.Peer{{ID: "claude", Harness: "claude", Status: store.StatusActive, RexBlock: "block:abc123456", LastSeen: now}},
		events: []store.Event{
			{Seq: 1, Timestamp: now, Type: store.EventTypePeerJoined, From: "claude", FromHarness: "claude", Body: "claude joined"},
		},
	})
	m = next.(Model)
	if !strings.Contains(m.pendingAlertSeq, "\x1b]7501;state=working") {
		t.Fatalf("expected working OSC 7501, got %q", m.pendingAlertSeq)
	}
	next, _ = m.Update(clearAlertMsg{})
	m = next.(Model)

	next, _ = m.Update(refreshMsg{
		rooms: []store.RoomSummary{{Meta: room, ActivePeers: 1}},
		peers: []store.Peer{{ID: "claude", Harness: "claude", Status: store.StatusActive, RexBlock: "block:abc123456", LastSeen: now}},
		events: []store.Event{
			{Seq: 1, Timestamp: now, Type: store.EventTypePeerJoined, From: "claude", FromHarness: "claude", Body: "claude joined"},
			{Seq: 2, Timestamp: now.Add(time.Second), Type: store.EventTypeMsg, From: "claude", FromHarness: "claude", To: "human", Body: "approve deploy?"},
		},
	})
	m = next.(Model)
	if !strings.Contains(m.pendingAlertSeq, "\x1b]7501;state=blocked:kind=question") {
		t.Fatalf("expected blocked OSC 7501 on @human msg, got %q", m.pendingAlertSeq)
	}
	view := m.View()
	if !strings.Contains(view, "REX") || !strings.Contains(view, "◫") || !strings.Contains(view, "o pane") {
		t.Fatalf("expected REX badge, pane marker, and footer hint in view")
	}
	if got := lipgloss.Height(view); got > m.height {
		t.Fatalf("rex view height %d > %d", got, m.height)
	}

	next, _ = m.Update(clearAlertMsg{})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.needsAttention {
		t.Fatal("expected Enter to clear attention")
	}
	if !strings.Contains(m.pendingAlertSeq, "\x1b]7501;state=working") {
		t.Fatalf("expected transition back to working after clearing attention, got %q", m.pendingAlertSeq)
	}
}

func TestRexOSC7577AndDemoSuppression(t *testing.T) {
	t.Setenv("OSC7577_TOKEN", "test-token-12345678901234567890")
	room := store.RoomMeta{ID: "room-resume", Name: "resume", Dir: t.TempDir()}

	m := New(Config{
		Store:        store.New(t.TempDir()),
		InitialRoom:  room,
		GraphicsMode: "off",
		RexMode:      "on",
	})
	next, _ := m.Update(refreshMsg{rooms: []store.RoomSummary{{Meta: room}}})
	m = next.(Model)
	if !strings.Contains(m.pendingAlertSeq, "\x1b]7577;") || !strings.Contains(m.pendingAlertSeq, ":mac=") {
		t.Fatalf("expected OSC 7577 resume sequence, got %q", m.pendingAlertSeq)
	}

	demo := New(Config{
		Store:        store.New(t.TempDir()),
		InitialRoom:  room,
		DemoMode:     true,
		GraphicsMode: "off",
		RexMode:      "on",
	})
	next, _ = demo.Update(refreshMsg{rooms: []store.RoomSummary{{Meta: room}}})
	demo = next.(Model)
	if strings.Contains(demo.pendingAlertSeq, "\x1b]7577;") {
		t.Fatalf("expected demo mode to suppress OSC 7577, got %q", demo.pendingAlertSeq)
	}
}

func TestRexJumpKeyWithoutBlockAndNotifyAuto(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	t.Setenv("REX_BLOCK", "block:host-1")
	if got := SendNotification("auto", "title", "body"); got != "\a" {
		t.Fatalf("expected auto notify inside Rex to emit bell only, got %q", got)
	}

	now := time.Now()
	m := New(Config{
		Store:        store.New(t.TempDir()),
		InitialRoom:  store.RoomMeta{ID: "room-jump", Name: "jump"},
		GraphicsMode: "off",
		RexMode:      "on",
	})
	m.peers = []store.Peer{{ID: "codex", Harness: "codex", Status: store.StatusActive, LastSeen: now}}
	m.events = []store.Event{{Seq: 1, Timestamp: now, Type: store.EventTypeMsg, From: "codex", To: "@all", Body: "hi"}}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = next.(Model)
	if !m.statusErr || !strings.Contains(m.statusMsg, "no Rex pane") {
		t.Fatalf("expected missing Rex pane error, got err=%v msg=%q", m.statusErr, m.statusMsg)
	}
}
