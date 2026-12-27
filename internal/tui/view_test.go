package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/store"
)

func TestWrapText(t *testing.T) {
	in := "first line wraps cleanly across multiple words here\n\nsecond\nvery/long/unbroken/path/without/any/spaces/at/all/for/testing"
	lines := wrapText(in, 24)
	if len(lines) < 6 {
		t.Fatalf("expected wrapped multi-line output, got %v", lines)
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w > 24 {
			t.Fatalf("line %d exceeds width 24 (%d): %q", i, w, l)
		}
	}
}

func TestSidebarPinnedAndHeightsClampedOnScroll(t *testing.T) {
	now := time.Now()
	m := New(Config{
		Store:       store.New(t.TempDir()),
		InitialRoom: store.RoomMeta{ID: "room-test", Name: "test"},
	})
	m.width = 120
	m.height = 36

	harnesses := []string{"claude", "codex", "antigravity", "cursor", "pi", "grok", "opencode", "gemini"}
	for i, h := range harnesses {
		st := store.StatusActive
		if i%3 == 0 {
			st = store.StatusWaiting
		} else if i%3 == 1 {
			st = store.StatusPinged
		}
		m.peers = append(m.peers, store.Peer{
			ID:       fmt.Sprintf("%s-%d", h, i),
			Harness:  h,
			Model:    "model-x",
			Role:     "engineer",
			Status:   st,
			LastSeen: now.Add(-time.Duration(i*5) * time.Second),
		})
	}

	for i := 1; i <= 60; i++ {
		ev := store.Event{
			Seq:         int64(i),
			Timestamp:   now.Add(time.Duration(i) * time.Second),
			Type:        store.EventTypeMsg,
			From:        "claude-0",
			FromHarness: "claude",
			To:          "codex-1",
			Kind:        store.KindHandoff,
			Body:        fmt.Sprintf("message body number %d with extra detail for layout testing", i),
		}
		if i%10 == 0 {
			ev.Type = store.EventTypePeerJoined
			ev.Body = fmt.Sprintf("peer-%d joined", i)
		} else if i%7 == 0 {
			ev.Type = store.EventTypePeerPing
			ev.From = "relay"
			ev.FromHarness = ""
			ev.Body = fmt.Sprintf("liveness ping %d", i)
		} else if i%5 == 0 {
			ev.Attachments = []string{"internal/tui/view.go", "internal/tui/model.go"}
		}
		m.events = append(m.events, ev)
	}
	m.selected = len(m.events) - 1
	m.autoFollow = true
	m.lastSeenSeq = int64(len(m.events))

	sizes := [][2]int{{120, 36}, {100, 24}, {86, 20}, {70, 20}}
	for _, sz := range sizes {
		m.width = sz[0]
		m.height = sz[1]
		view := m.View()
		if got := lipgloss.Height(view); got > sz[1] {
			t.Fatalf("View height %d exceeds terminal height %d at %dx%d", got, sz[1], sz[0], sz[1])
		}
		bodyH := max(6, sz[1]-lipgloss.Height(m.renderHeader(sz[0]))-lipgloss.Height(m.renderFooter(sz[0])))
		if sz[0] >= 86 {
			leftW := clampInt(sz[0]*30/100, 28, 38)
			rightW := sz[0] - leftW - 1
			if got := lipgloss.Height(m.renderSidebar(leftW, bodyH)); got > bodyH {
				t.Fatalf("sidebar height %d exceeds bodyH %d at %dx%d", got, bodyH, sz[0], sz[1])
			}
			if got := lipgloss.Height(m.renderFeed(rightW, bodyH)); got > bodyH {
				t.Fatalf("feed height %d exceeds bodyH %d at %dx%d", got, bodyH, sz[0], sz[1])
			}
		}
	}

	m.width = 120
	m.height = 36
	bodyH := max(6, m.height-lipgloss.Height(m.renderHeader(m.width))-lipgloss.Height(m.renderFooter(m.width)))
	leftW := 36
	rightW := m.width - leftW - 1
	leftBefore := m.renderSidebar(leftW, bodyH)
	rightBefore := m.renderFeed(rightW, bodyH)

	for i := 0; i < 4; i++ {
		next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
		m = next.(Model)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = next.(Model)

	if m.autoFollow {
		t.Fatal("expected autoFollow=false after scrolling up")
	}
	if m.renderSidebar(leftW, bodyH) != leftBefore {
		t.Fatal("expected left sidebar to remain unchanged while scrolling feed")
	}
	if m.renderFeed(rightW, bodyH) == rightBefore {
		t.Fatal("expected right feed to change after scrolling up")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	m = next.(Model)
	if !m.autoFollow || m.selected != len(m.events)-1 {
		t.Fatalf("expected G to restore autoFollow at newest event, got autoFollow=%v selected=%d", m.autoFollow, m.selected)
	}
}

func TestLongRoomSelectionAlwaysVisible(t *testing.T) {
	now := time.Now()
	m := New(Config{
		Store:       store.New(t.TempDir()),
		InitialRoom: store.RoomMeta{ID: "room-long", Name: "long"},
	})
	for i := 1; i <= 150; i++ {
		ev := store.Event{
			Seq:         int64(i),
			Timestamp:   now.Add(time.Duration(i) * time.Second),
			Type:        store.EventTypeMsg,
			From:        "claude",
			FromHarness: "claude",
			To:          "codex",
			Kind:        store.KindMsg,
			Body:        fmt.Sprintf("event %d detail line explaining changes across multiple modules in the repo", i),
		}
		if i%12 == 0 {
			ev.Type = store.EventTypePeerJoined
			ev.Body = fmt.Sprintf("peer-%d joined", i)
		} else if i%9 == 0 {
			ev.Body = strings.Repeat(fmt.Sprintf("LONG-%d ", i), 28)
			ev.Attachments = []string{"internal/tui/view.go"}
		}
		m.events = append(m.events, ev)
	}
	m.lastSeenSeq = 150

	for _, sz := range [][2]int{{120, 30}, {100, 22}, {80, 18}} {
		m.width = sz[0]
		m.height = sz[1]
		bodyH := max(6, sz[1]-lipgloss.Height(m.renderHeader(sz[0]))-lipgloss.Height(m.renderFooter(sz[0])))
		feedW := sz[0]
		var leftBefore string
		leftW := 0
		if sz[0] >= 86 {
			leftW = clampInt(sz[0]*30/100, 28, 38)
			feedW = sz[0] - leftW - 1
			leftBefore = m.renderSidebar(leftW, bodyH)
		}

		for idx := len(m.events) - 1; idx >= 0; idx -= 5 {
			m.selected = idx
			m.autoFollow = idx == len(m.events)-1
			view := m.View()
			if got := lipgloss.Height(view); got > sz[1] {
				t.Fatalf("View height %d > %d at %dx%d idx=%d", got, sz[1], sz[0], sz[1], idx)
			}
			feed := m.renderFeed(feedW, bodyH)
			wantSeq := fmt.Sprintf("#%03d", m.events[idx].Seq)
			if !strings.Contains(feed, wantSeq) {
				t.Fatalf("selected %s not visible at %dx%d (idx=%d)", wantSeq, sz[0], sz[1], idx)
			}
			if !strings.Contains(feed, "┃") {
				t.Fatalf("selection rail missing at %dx%d (idx=%d)", sz[0], sz[1], idx)
			}
			if leftW > 0 && m.renderSidebar(leftW, bodyH) != leftBefore {
				t.Fatalf("sidebar shifted at %dx%d idx=%d", sz[0], sz[1], idx)
			}
		}
	}
}

func TestInspectorDrawerAndArrowNavigation(t *testing.T) {
	now := time.Now()
	m := New(Config{
		Store:       store.New(t.TempDir()),
		InitialRoom: store.RoomMeta{ID: "room-insp", Name: "insp"},
	})

	longLines := make([]string, 0, 24)
	for i := 1; i <= 24; i++ {
		longLines = append(longLines, fmt.Sprintf("detail line %02d unique-token-%02d", i, i))
	}
	m.events = []store.Event{
		{Seq: 1, Timestamp: now, Type: store.EventTypeMsg, From: "codex", FromHarness: "codex", To: "claude", Body: "parent question text"},
		{Seq: 2, Timestamp: now.Add(time.Second), Type: store.EventTypeMsg, From: "claude", FromHarness: "claude", To: "codex", Kind: store.KindAnswer, ReplyTo: 1, Attachments: []string{"auth/jwt.go"}, Body: strings.Join(longLines, "\n")},
	}
	m.selected = 1
	m.autoFollow = true
	m.lastSeenSeq = 2

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if !m.inspecting {
		t.Fatal("expected Enter to open inspector drawer")
	}

	for _, sz := range [][2]int{{130, 34}, {100, 26}, {76, 24}} {
		m.width = sz[0]
		m.height = sz[1]
		view := m.View()
		if got := lipgloss.Height(view); got > sz[1] {
			t.Fatalf("inspecting View height %d > %d at %dx%d", got, sz[1], sz[0], sz[1])
		}
		if !strings.Contains(view, "INSPECT #2") {
			t.Fatalf("expected INSPECT #2 drawer at %dx%d", sz[0], sz[1])
		}
	}

	m.width = 130
	m.height = 34
	for i := 0; i < 4; i++ {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
		m = next.(Model)
	}
	if m.inspectScroll == 0 {
		t.Fatal("expected ] to scroll inspector body")
	}
	insp := m.renderInspector(44, 24)
	if !strings.Contains(insp, "unique-token-24") {
		t.Fatalf("expected scrolled inspector to show final line, got:\n%s", insp)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	if m.selected != 0 || m.inspectScroll != 0 {
		t.Fatalf("expected Up inside inspector to move to event 0 and reset scroll, got sel=%d scroll=%d", m.selected, m.inspectScroll)
	}
	if !strings.Contains(m.View(), "INSPECT #1") {
		t.Fatal("expected inspector drawer to live-update to #1")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.inspecting {
		t.Fatal("expected Esc to close inspector drawer")
	}
}
