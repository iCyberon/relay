package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/store"
)

func TestNotifyFormatting(t *testing.T) {
	if _, _, ok := ShouldNotifyEvent(store.Event{Type: store.EventTypeMsg, From: "claude", To: "codex", Kind: store.KindMsg, Body: "fyi"}); ok {
		t.Fatal("expected ordinary peer-to-peer msg not to notify human")
	}
	title, body, ok := ShouldNotifyEvent(store.Event{Type: store.EventTypeMsg, From: "claude", To: "human", Body: "need review"})
	if !ok || !strings.Contains(title, "claude") {
		t.Fatalf("expected @human message to notify, got %q %q %v", title, body, ok)
	}
	osc := FormatOSC9("relay\nping", "line\x07two")
	if !strings.HasPrefix(osc, "\x1b]9;") || !strings.HasSuffix(osc, "\x07") || strings.Contains(osc, "\n") {
		t.Fatalf("unexpected OSC 9 sequence: %q", osc)
	}
}

func TestSearchContextDrawerAndYank(t *testing.T) {
	now := time.Now()
	m := New(Config{
		Store:        store.New(t.TempDir()),
		InitialRoom:  store.RoomMeta{ID: "room-v03", Name: "v03"},
		GraphicsMode: "off",
		NotifyMode:   "off",
	})
	m.width = 130
	m.height = 32
	m.events = []store.Event{
		{Seq: 1, Timestamp: now, Type: store.EventTypeMsg, From: "claude", FromHarness: "claude", To: "codex", Body: "rotated Ed25519 signing key"},
		{Seq: 2, Timestamp: now.Add(time.Second), Type: store.EventTypeMsg, From: "codex", FromHarness: "codex", To: "claude", Body: "all UI tests pass"},
	}
	m.pins = []store.Pin{{Key: "branch", Value: "feat/v030", Author: "claude", UpdatedAt: now}}
	m.claims = []store.Claim{{Path: "internal/auth/", Owner: "claude", OwnerHarness: "claude", Note: "jwt", ClaimedAt: now}}
	m.selected = 1
	m.lastSeenSeq = 2

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = next.(Model)
	for _, r := range "ed25519" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	if got := m.filteredEvents(); len(got) != 1 || got[0].Seq != 1 {
		t.Fatalf("expected search 'ed25519' to match seq 1, got %+v", got)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.searching || m.searchQuery != "ed25519" {
		t.Fatalf("expected Enter to lock search query, got searching=%v q=%q", m.searching, m.searchQuery)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.searchQuery != "" || len(m.filteredEvents()) != 2 {
		t.Fatalf("expected Esc to clear search, got q=%q len=%d", m.searchQuery, len(m.filteredEvents()))
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = next.(Model)
	view := m.View()
	if !strings.Contains(view, "ROOM CONTEXT") || !strings.Contains(view, "feat/v030") || !strings.Contains(view, "internal/auth/") {
		t.Fatalf("expected context drawer to show pins and claims")
	}
	if got := lipgloss.Height(view); got > m.height {
		t.Fatalf("context view height %d > %d", got, m.height)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if !strings.Contains(m.statusMsg, "copied #1") {
		t.Fatalf("expected yank status to confirm copied #1, got %q", m.statusMsg)
	}
}
