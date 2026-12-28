package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/store"
)

func TestSettingsNavigationAndPersistence(t *testing.T) {
	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "1")
	t.Setenv("MINAMO_KEY", "")

	st := store.New(t.TempDir())
	m := New(Config{
		Store:        st,
		InitialRoom:  store.RoomMeta{ID: "room-set", Name: "set"},
		NotifyMode:   "auto",
		RexMode:      "off",
	})
	m.width = 130
	m.height = 32

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}})
	m = next.(Model)
	if m.viewMode != viewSettings || m.prevViewMode != viewRoom {
		t.Fatalf("expected settings from room, got view=%d prev=%d", m.viewMode, m.prevViewMode)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if !st.LoadConfig().Minamo.Enabled {
		t.Fatal("expected minamo.enabled persisted true")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if got := st.LoadConfig().Minamo.Mode; got != "all" {
		t.Fatalf("expected mode cycled to all, got %q", got)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	for _, r := range "http://evil.example" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if !m.statusErr || st.LoadConfig().Minamo.APIURL != "" {
		t.Fatalf("expected invalid non-loopback http url rejected, err=%v url=%q", m.statusErr, st.LoadConfig().Minamo.APIURL)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	for _, r := range "http://127.0.0.1:8080" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if got := st.LoadConfig().Minamo.APIURL; got != "http://127.0.0.1:8080" {
		t.Fatalf("expected loopback url persisted, got %q", got)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	for _, r := range "stream_abc" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if got := st.LoadConfig().Minamo.StreamID; got != "stream_abc" {
		t.Fatalf("expected stream id persisted, got %q", got)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	secret := "mn_mcp_super_secret_987"
	for _, r := range secret {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if got := st.LoadConfig().Minamo.Key; got != secret {
		t.Fatalf("expected key saved in config")
	}
	view := m.View()
	if strings.Contains(view, secret) {
		t.Fatal("settings view leaked raw Minamo key")
	}
	if !strings.Contains(view, "configured (config/mcp)") {
		t.Fatalf("expected masked key status in view")
	}
	if got := lipgloss.Height(view); got > m.height {
		t.Fatalf("wide settings view height %d > %d", got, m.height)
	}

	m.width = 76
	m.height = 24
	narrowView := m.View()
	if got := lipgloss.Height(narrowView); got > m.height {
		t.Fatalf("narrow settings view height %d > %d", got, m.height)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.viewMode != viewRoom {
		t.Fatalf("expected Esc to return to room view, got %d", m.viewMode)
	}

	m.viewMode = viewDashboard
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{','}})
	m = next.(Model)
	if m.viewMode != viewSettings || m.prevViewMode != viewDashboard {
		t.Fatalf("expected ',' to open settings from dashboard, got view=%d prev=%d", m.viewMode, m.prevViewMode)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.viewMode != viewDashboard {
		t.Fatalf("expected Esc to return to dashboard, got %d", m.viewMode)
	}
}

func TestSettingsLiveTogglesAndDemoGuard(t *testing.T) {
	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "1")
	st := store.New(t.TempDir())
	m := New(Config{
		Store:        st,
		InitialRoom:  store.RoomMeta{ID: "room-live", Name: "live"},
		DemoMode:     true,
		NotifyMode:   "auto",
		RexMode:      "off",
	})
	m.width = 120
	m.height = 30
	m.openSettings()

	m.settingsIdx = settingIndexByID("ui.log_style")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.logStyle != logStyleGrouped {
		t.Fatalf("expected logStyle toggled to grouped, got %d", m.logStyle)
	}

	m.settingsIdx = settingIndexByID("ui.notify")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.notifyMode != "bell" {
		t.Fatalf("expected notifyMode cycled to bell, got %q", m.notifyMode)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	msg := cmd()
	res, ok := msg.(settingsActionDoneMsg)
	if !ok || res.err == nil || !strings.Contains(res.status, "demo") {
		t.Fatalf("expected demo mode guard on board action, got %+v", msg)
	}
}
