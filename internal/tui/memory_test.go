package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/store"
)

func TestMemoryOnboardingModalAndDrawer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st := store.New(t.TempDir())
	room := store.RoomMeta{ID: "room-mem", Name: "mem", Dir: t.TempDir()}

	m := New(Config{
		Store:       st,
		InitialRoom: room,
		NotifyMode:  "off",
		RexMode:     "off",
	})
	m.width = 130
	m.height = 32

	next, _ := m.Update(memCheckMsg{needed: true, detected: 2})
	m = next.(Model)
	m.viewMode = viewDashboard
	if !strings.Contains(m.View(), "press M to configure") {
		t.Fatal("expected dashboard onboarding banner")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	m = next.(Model)
	modalView := m.View()
	if !strings.Contains(modalView, "SHARED MEMORY BRIDGE SETUP") {
		t.Fatal("expected onboarding modal")
	}
	if got := lipgloss.Height(modalView); got > m.height {
		t.Fatalf("modal height %d > %d", got, m.height)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = next.(Model)
	cfg := st.LoadConfig().Memory
	if !cfg.Onboarded || cfg.Mode != memory.ModeBridge || cfg.WriteTarget != memory.WriteRelayMD {
		t.Fatalf("unexpected memory config after choice 1: %+v", cfg)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	m = next.(Model)
	if got := st.LoadConfig().Memory.Mode; got != memory.ModeDisabled {
		t.Fatalf("expected choice 4 to disable memory, got %q", got)
	}

	m.viewMode = viewRoom
	m.contextOpen = true
	m.memNotes = []memory.Note{{ID: "n1", Title: "Always run race tests", Source: "claude-md"}}
	ctxView := m.View()
	if !strings.Contains(ctxView, "SHARED MEMORY (1)") || !strings.Contains(ctxView, "Always run race tests") {
		t.Fatal("expected context drawer to show shared memory note")
	}
	if got := lipgloss.Height(ctxView); got > m.height {
		t.Fatalf("context drawer height %d > %d", got, m.height)
	}

	m.openSettings()
	m.settingsIdx = settingIndexByID("mem.mode")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if got := st.LoadConfig().Memory.Mode; got != memory.ModeBridge {
		t.Fatalf("expected settings mem.mode cycled to bridge, got %q", got)
	}
}
