package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/store"
)

type settingsActionDoneMsg struct {
	status string
	err    error
}

type settingsSnapshot struct {
	Config      store.StoreConfig
	KeyInfo     minamo.ResolvedKey
	KeyErr      string
	RoomState   minamo.RoomState
	HubState    minamo.HubState
	RexEnv      rex.Env
	MemDetected int
	MemSources  int
}

type settingItem struct {
	ID      string
	Section string
	Label   string
	Hint    string
	Text    bool
	Secret  bool
}

var settingItems = []settingItem{
	{ID: "minamo.enabled", Section: "MINAMO", Label: "Auto-publish", Hint: "Stream high-signal events to Minamo"},
	{ID: "minamo.mode", Section: "MINAMO", Label: "Publish mode", Hint: "high-signal | all | manual"},
	{ID: "minamo.api_url", Section: "MINAMO", Label: "API URL", Hint: "HTTPS origin (empty = default)", Text: true},
	{ID: "minamo.stream_id", Section: "MINAMO", Label: "Stream ID", Hint: "Optional override (empty = auto)", Text: true},
	{ID: "minamo.key", Section: "MINAMO", Label: "API / MCP key", Hint: "Stored masked ('-' clears override)", Text: true, Secret: true},
	{ID: "mem.mode", Section: "MEMORY", Label: "Memory mode", Hint: "bridge | relay-md | disabled"},
	{ID: "mem.write_target", Section: "MEMORY", Label: "Write target", Hint: "relay-md | folder | command | none"},
	{ID: "mem.bridge_harnesses", Section: "MEMORY", Label: "Bridge harness files", Hint: "Read-only AGENTS/CLAUDE/Cursor/auto-mem"},
	{ID: "mem.folder", Section: "MEMORY", Label: "BYO folder path", Hint: "Markdown/Obsidian vault path", Text: true},
	{ID: "mem.recall_cmd", Section: "MEMORY", Label: "Custom recall cmd", Hint: "JSON stdin/stdout hook", Text: true},
	{ID: "clean.auto", Section: "CLEANUP", Label: "Auto-clean idle rooms", Hint: "Prune stale idle rooms every 6h"},
	{ID: "clean.older_than", Section: "CLEANUP", Label: "Stale threshold", Hint: "3d | 7d | 14d | 30d"},
	{ID: "ui.log_style", Section: "DISPLAY", Label: "Signal log layout", Hint: "split | grouped (session)"},
	{ID: "ui.notify", Section: "DISPLAY", Label: "Attention alerts", Hint: "auto | bell | osc9 | desktop | off"},
	{ID: "gui.mode", Section: "GUI", Label: "GUI mode", Hint: "window | menubar"},
	{ID: "gui.launch", Section: "GUI", Label: "Default launch", Hint: "auto | tui | gui"},
}

var (
	minamoModes       = []string{"high-signal", "all", "manual"}
	memoryModes       = []string{memory.ModeBridge, memory.ModeRelayMD, memory.ModeDisabled}
	memoryWriteTarget = []string{memory.WriteRelayMD, memory.WriteFolder, memory.WriteCommand, memory.WriteNone}
	cleanWindows      = []string{"3d", "7d", "14d", "30d"}
	notifyModeList    = []string{"auto", "bell", "osc9", "desktop", "off"}
	guiModeList       = []string{"window", "menubar"}
	guiLaunchList     = []string{"auto", "tui", "gui"}
)

func settingIndexByID(id string) int {
	for i, it := range settingItems {
		if it.ID == id {
			return i
		}
	}
	return 0
}

func (m *Model) loadSettingsSnapshot() {
	cfg := m.store.LoadConfig()
	if strings.TrimSpace(cfg.Minamo.Mode) == "" {
		cfg.Minamo.Mode = minamo.NormalizeMode(cfg.Minamo.Mode)
	}
	snap := settingsSnapshot{
		Config:   cfg,
		HubState: minamo.LoadHubState(m.store),
		RexEnv:   rex.Detect(),
	}
	if m.activeRoom.ID != "" {
		snap.RoomState = minamo.LoadRoomState(m.store, m.activeRoom.ID)
	}
	if rk, err := minamo.ResolveKey(cfg.Minamo); err != nil {
		snap.KeyErr = err.Error()
		snap.KeyInfo = minamo.ResolvedKey{Source: "none", APIURL: minamo.DefaultAPIURL}
	} else {
		snap.KeyInfo = rk
	}
	snap.MemDetected = len(memory.DetectExisting(m.activeRoom.Dir, ""))
	snap.MemSources = len(memory.Open(m.store, m.activeRoom, "").Sources())
	m.settings = snap
}

func (m *Model) openSettings() {
	if m.viewMode != viewSettings {
		m.prevViewMode = m.viewMode
	}
	m.viewMode = viewSettings
	m.inspecting = false
	m.contextOpen = false
	m.settingsEditing = false
	m.settingsInput.Blur()
	if m.settingsIdx < 0 || m.settingsIdx >= len(settingItems) {
		m.settingsIdx = 0
	}
	m.loadSettingsSnapshot()
}

func (m *Model) closeSettings() {
	m.settingsEditing = false
	m.settingsInput.Blur()
	if m.prevViewMode == viewDashboard {
		m.viewMode = viewDashboard
	} else {
		m.viewMode = viewRoom
	}
	m.syncRexResume()
}

func (m Model) settingDisplayValue(id string) string {
	cfg := m.settings.Config
	switch id {
	case "minamo.enabled":
		if cfg.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1" {
			return "ON"
		}
		return "OFF"
	case "minamo.mode":
		return minamo.NormalizeMode(cfg.Minamo.Mode)
	case "minamo.api_url":
		if strings.TrimSpace(cfg.Minamo.APIURL) != "" {
			return cfg.Minamo.APIURL
		}
		if m.settings.KeyInfo.APIURL != "" {
			return m.settings.KeyInfo.APIURL + " (default)"
		}
		return minamo.DefaultAPIURL
	case "minamo.stream_id":
		if strings.TrimSpace(cfg.Minamo.StreamID) != "" {
			return cfg.Minamo.StreamID
		}
		return "auto (ensure_agent_stream)"
	case "minamo.key":
		if m.settings.KeyErr != "" {
			return "error"
		}
		if m.settings.KeyInfo.Source == "" || m.settings.KeyInfo.Source == "none" {
			return "not set"
		}
		if m.settings.KeyInfo.Kind != "" {
			return fmt.Sprintf("configured (%s/%s)", m.settings.KeyInfo.Source, m.settings.KeyInfo.Kind)
		}
		return fmt.Sprintf("configured (%s)", m.settings.KeyInfo.Source)
	case "mem.mode":
		return memory.NormalizeMode(cfg.Memory.Mode)
	case "mem.write_target":
		return memory.NormalizeWriteTarget(cfg.Memory.WriteTarget)
	case "mem.bridge_harnesses":
		if cfg.Memory.BridgeHarnesses {
			return "ON"
		}
		return "OFF"
	case "mem.folder":
		if strings.TrimSpace(cfg.Memory.FolderPath) != "" {
			return cfg.Memory.FolderPath
		}
		return "not set"
	case "mem.recall_cmd":
		if strings.TrimSpace(cfg.Memory.RecallCmd) != "" {
			return cfg.Memory.RecallCmd
		}
		return "not set"
	case "clean.auto":
		if cfg.AutoClean {
			return "ON"
		}
		return "OFF"
	case "clean.older_than":
		if strings.TrimSpace(cfg.CleanOlderThan) == "" {
			return "7d"
		}
		return cfg.CleanOlderThan
	case "ui.log_style":
		if m.logStyle == logStyleGrouped {
			return "grouped"
		}
		return "split"
	case "ui.notify":
		if strings.TrimSpace(m.notifyMode) == "" {
			return "auto"
		}
		return m.notifyMode
	case "gui.mode":
		return store.NormalizeGUIMode(cfg.GUI.Mode)
	case "gui.launch":
		return store.NormalizeLaunchDefault(cfg.GUI.LaunchDefault)
	default:
		return ""
	}
}

func cycleValue(list []string, cur string, dir int) string {
	idx := 0
	for i, v := range list {
		if strings.EqualFold(v, cur) {
			idx = i
			break
		}
	}
	next := (idx + dir + len(list)) % len(list)
	return list[next]
}

func (m *Model) saveSettingsConfig(cfg store.StoreConfig, msg string) {
	if err := m.store.SaveConfig(cfg); err != nil {
		m.statusMsg = "save failed: " + err.Error()
		m.statusErr = true
		return
	}
	m.loadSettingsSnapshot()
	m.statusMsg = msg
	m.statusErr = false
}

func (m *Model) applySettingAdjust(item settingItem, dir int) tea.Cmd {
	cfg := m.settings.Config
	switch item.ID {
	case "minamo.enabled":
		cfg.Minamo.Enabled = !cfg.Minamo.Enabled
		state := "off"
		if cfg.Minamo.Enabled {
			state = "on"
		}
		m.saveSettingsConfig(cfg, "minamo auto-publish: "+state)
	case "minamo.mode":
		cfg.Minamo.Mode = cycleValue(minamoModes, minamo.NormalizeMode(cfg.Minamo.Mode), dir)
		m.saveSettingsConfig(cfg, "minamo mode: "+cfg.Minamo.Mode)
	case "mem.mode":
		cfg.Memory.Onboarded = true
		cfg.Memory.Mode = cycleValue(memoryModes, memory.NormalizeMode(cfg.Memory.Mode), dir)
		m.memOnboardNeeded = false
		m.saveSettingsConfig(cfg, "memory mode: "+cfg.Memory.Mode)
	case "mem.write_target":
		cfg.Memory.Onboarded = true
		cfg.Memory.WriteTarget = cycleValue(memoryWriteTarget, memory.NormalizeWriteTarget(cfg.Memory.WriteTarget), dir)
		m.memOnboardNeeded = false
		m.saveSettingsConfig(cfg, "memory write target: "+cfg.Memory.WriteTarget)
	case "mem.bridge_harnesses":
		cfg.Memory.Onboarded = true
		cfg.Memory.BridgeHarnesses = !cfg.Memory.BridgeHarnesses
		m.memOnboardNeeded = false
		state := "off"
		if cfg.Memory.BridgeHarnesses {
			state = "on"
		}
		m.saveSettingsConfig(cfg, "harness memory bridge: "+state)
	case "clean.auto":
		cfg.AutoClean = !cfg.AutoClean
		state := "off"
		if cfg.AutoClean {
			state = "on"
		}
		m.saveSettingsConfig(cfg, "auto-clean: "+state)
	case "clean.older_than":
		cfg.CleanOlderThan = cycleValue(cleanWindows, cfg.CleanOlderThan, dir)
		m.saveSettingsConfig(cfg, "stale threshold: "+cfg.CleanOlderThan)
	case "ui.log_style":
		if m.logStyle == logStyleSplit {
			m.logStyle = logStyleGrouped
			m.statusMsg = "log view: grouped"
		} else {
			m.logStyle = logStyleSplit
			m.statusMsg = "log view: split"
		}
		m.statusErr = false
		m.syncRexResume()
	case "ui.notify":
		m.notifyMode = cycleValue(notifyModeList, m.notifyMode, dir)
		m.statusMsg = "alerts: " + m.notifyMode
		m.statusErr = false
		m.syncRexResume()
	case "gui.mode":
		cfg.GUI.Mode = cycleValue(guiModeList, store.NormalizeGUIMode(cfg.GUI.Mode), dir)
		m.saveSettingsConfig(cfg, "gui mode: "+cfg.GUI.Mode)
	case "gui.launch":
		cfg.GUI.LaunchDefault = cycleValue(guiLaunchList, store.NormalizeLaunchDefault(cfg.GUI.LaunchDefault), dir)
		m.saveSettingsConfig(cfg, "default launch: "+cfg.GUI.LaunchDefault)
	}
	return nil
}

func (m *Model) beginSettingEdit(item settingItem) tea.Cmd {
	m.settingsEditing = true
	m.settingsInput.EchoMode = textinput.EchoNormal
	m.settingsInput.Prompt = fmt.Sprintf(" %s ▸ ", item.Label)
	switch item.ID {
	case "minamo.api_url":
		m.settingsInput.Placeholder = minamo.DefaultAPIURL
		m.settingsInput.SetValue(m.settings.Config.Minamo.APIURL)
	case "minamo.stream_id":
		m.settingsInput.Placeholder = "optional stream id (empty = auto)"
		m.settingsInput.SetValue(m.settings.Config.Minamo.StreamID)
	case "minamo.key":
		m.settingsInput.EchoMode = textinput.EchoPassword
		m.settingsInput.Placeholder = "paste key (or '-' to clear config override)"
		m.settingsInput.SetValue("")
	case "mem.folder":
		m.settingsInput.Placeholder = "/path/to/markdown/vault"
		m.settingsInput.SetValue(m.settings.Config.Memory.FolderPath)
	case "mem.recall_cmd":
		m.settingsInput.Placeholder = "custom recall CLI command (JSON stdin/stdout)"
		m.settingsInput.SetValue(m.settings.Config.Memory.RecallCmd)
	}
	m.settingsInput.Focus()
	return textinput.Blink
}

func (m *Model) commitSettingEdit() {
	item := settingItems[clampInt(m.settingsIdx, 0, len(settingItems)-1)]
	raw := strings.TrimSpace(m.settingsInput.Value())
	m.settingsEditing = false
	m.settingsInput.Blur()
	m.settingsInput.SetValue("")
	m.settingsInput.EchoMode = textinput.EchoNormal

	cfg := m.settings.Config
	switch item.ID {
	case "minamo.api_url":
		if raw == "" {
			cfg.Minamo.APIURL = ""
			m.saveSettingsConfig(cfg, "minamo API URL reset to default")
			return
		}
		norm, err := minamo.ValidateAPIURL(raw)
		if err != nil {
			m.statusMsg = err.Error()
			m.statusErr = true
			return
		}
		cfg.Minamo.APIURL = norm
		m.saveSettingsConfig(cfg, "minamo API URL updated")
	case "minamo.stream_id":
		cfg.Minamo.StreamID = raw
		if raw == "" {
			m.saveSettingsConfig(cfg, "minamo stream ID set to auto")
		} else {
			m.saveSettingsConfig(cfg, "minamo stream ID updated")
		}
	case "minamo.key":
		if raw == "" || raw == "-" {
			cfg.Minamo.Key = ""
			m.saveSettingsConfig(cfg, "minamo config key cleared")
			return
		}
		cfg.Minamo.Key = raw
		m.saveSettingsConfig(cfg, "minamo key saved (masked)")
	case "mem.folder":
		cfg.Memory.Onboarded = true
		cfg.Memory.FolderPath = raw
		if raw != "" {
			cfg.Memory.Mode = memory.ModeBridge
		}
		m.memOnboardNeeded = false
		m.saveSettingsConfig(cfg, "memory folder updated")
	case "mem.recall_cmd":
		cfg.Memory.Onboarded = true
		cfg.Memory.RecallCmd = raw
		if raw != "" {
			cfg.Memory.Mode = memory.ModeBridge
		}
		m.memOnboardNeeded = false
		m.saveSettingsConfig(cfg, "memory recall command updated")
	}
}

func (m Model) minamoActionCmd(action string) tea.Cmd {
	if m.demoMode {
		return func() tea.Msg {
			return settingsActionDoneMsg{status: "disabled in --demo mode", err: fmt.Errorf("demo mode")}
		}
	}
	st := m.store
	room := m.activeRoom
	cfg := m.settings.Config.Minamo
	rs := m.settings.RoomState
	return func() tea.Msg {
		resolved, err := minamo.ResolveKey(cfg)
		if err != nil {
			return settingsActionDoneMsg{err: err}
		}
		if resolved.Key == "" {
			return settingsActionDoneMsg{err: fmt.Errorf("no Minamo key configured")}
		}
		client := minamo.NewClient(resolved, cfg.StreamID)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		switch action {
		case "board":
			if room.ID == "" {
				return settingsActionDoneMsg{err: fmt.Errorf("no active room selected")}
			}
			if rs.BoardID != "" && rs.BoardState == "live" {
				b, _, err := minamo.EndRoomBoard(ctx, client, st, room)
				if err != nil {
					return settingsActionDoneMsg{err: err}
				}
				return settingsActionDoneMsg{status: "ended Minamo board " + b.ID}
			}
			b, _, err := minamo.StartRoomBoard(ctx, client, st, room, "", "")
			if err != nil {
				return settingsActionDoneMsg{err: err}
			}
			return settingsActionDoneMsg{status: "started Minamo board " + b.ID}
		case "room_page":
			if room.ID == "" {
				return settingsActionDoneMsg{err: fmt.Errorf("no active room selected")}
			}
			res, err := minamo.SyncRoomPage(ctx, client, st, room, false)
			if err != nil {
				return settingsActionDoneMsg{err: err}
			}
			verb := "updated"
			if res.Created {
				verb = "created"
			}
			return settingsActionDoneMsg{status: fmt.Sprintf("%s room page %s", verb, res.PageID)}
		case "hub_page":
			res, err := minamo.SyncHubPage(ctx, client, st, false)
			if err != nil {
				return settingsActionDoneMsg{err: err}
			}
			verb := "updated"
			if res.Created {
				verb = "created"
			}
			return settingsActionDoneMsg{status: fmt.Sprintf("%s hub page %s", verb, res.PageID)}
		default:
			return settingsActionDoneMsg{err: fmt.Errorf("unknown action %q", action)}
		}
	}
}

func (m Model) updateSettingsKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.settingsIdx > 0 {
			m.settingsIdx--
		}
	case "down", "j":
		if m.settingsIdx < len(settingItems)-1 {
			m.settingsIdx++
		}
	case "left", "h":
		item := settingItems[clampInt(m.settingsIdx, 0, len(settingItems)-1)]
		if !item.Text {
			return m, m.applySettingAdjust(item, -1)
		}
	case "right", "l", "enter", " ":
		item := settingItems[clampInt(m.settingsIdx, 0, len(settingItems)-1)]
		if item.Text {
			if msg.String() == "enter" || msg.String() == " " {
				return m, m.beginSettingEdit(item)
			}
		} else {
			return m, m.applySettingAdjust(item, 1)
		}
	case "b":
		m.statusMsg = "updating Minamo board…"
		m.statusErr = false
		return m, m.minamoActionCmd("board")
	case "P":
		m.statusMsg = "syncing Minamo room page…"
		m.statusErr = false
		return m, m.minamoActionCmd("room_page")
	case "H":
		m.statusMsg = "syncing Minamo hub page…"
		m.statusErr = false
		return m, m.minamoActionCmd("hub_page")
	}
	return m, nil
}

func (m Model) renderSettings(w, h int) string {
	if w >= 96 {
		leftW := clampInt(w*56/100, 50, 76)
		rightW := w - leftW - 1
		left := m.renderSettingsList(leftW, h)
		right := m.renderSettingsStatus(rightW, h)
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}
	bar := m.renderSettingsMiniBar(w)
	barH := lipgloss.Height(bar)
	list := m.renderSettingsList(w, max(4, h-barH))
	out := lipgloss.JoinVertical(lipgloss.Left, bar, list)
	if lines := strings.Split(out, "\n"); len(lines) > h {
		out = strings.Join(lines[:h], "\n")
	}
	return out
}

func (m Model) renderSettingsMiniBar(w int) string {
	en := "OFF"
	col := HexMuted
	if m.settings.Config.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1" {
		en = "ON"
		col = HexCodex
	}
	key := m.settingDisplayValue("minamo.key")
	txt := lipgloss.NewStyle().Foreground(col).Bold(true).Render("MINAMO "+en) +
		lipgloss.NewStyle().Foreground(HexMuted).Render(" · key: "+key)
	return lipgloss.NewStyle().Background(HexSurface).Width(w).MaxWidth(w).Padding(0, 1).Render(txt)
}

func (m Model) renderSettingsList(w, h int) string {
	innerW := max(16, w-4)
	innerH := max(2, h-2)

	headLeft := lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render("⚙ SETTINGS")
	headRight := lipgloss.NewStyle().Foreground(HexMuted).Render("enter edit · esc back")
	gap := innerW - lipgloss.Width(headLeft) - lipgloss.Width(headRight)
	if gap < 1 {
		gap = 1
	}
	lines := []string{
		lipgloss.NewStyle().MaxWidth(innerW).Render(headLeft + strings.Repeat(" ", gap) + headRight),
		RenderDitherRule(innerW, ColPhosphor),
	}

	var bodyLines []string
	selLine := 0
	lastSection := ""
	for i, item := range settingItems {
		if item.Section != lastSection {
			lastSection = item.Section
			if len(bodyLines) > 0 {
				bodyLines = append(bodyLines, "")
			}
			bodyLines = append(bodyLines, lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render(item.Section))
		}

		val := m.settingDisplayValue(item.ID)
		selected := i == m.settingsIdx
		if selected {
			selLine = len(bodyLines)
		}
		bg := HexObsidian
		rail := "  "
		labelCol := HexText
		valCol := HexCodex
		if val == "OFF" || val == "off" || val == "not set" {
			valCol = HexMuted
		} else if val == "error" {
			valCol = HexDanger
		}
		if selected {
			bg = HexElevatedHot
			rail = "┃ "
			labelCol = HexBright
		}

		leftTxt := lipgloss.NewStyle().Background(bg).Foreground(labelCol).Bold(selected).Render(item.Label)
		valTxt := lipgloss.NewStyle().Background(bg).Foreground(valCol).Bold(true).Render(truncate(val, max(10, innerW/2)))
		igap := innerW - 2 - lipgloss.Width(leftTxt) - lipgloss.Width(valTxt)
		if igap < 1 {
			igap = 1
		}
		row := leftTxt + strings.Repeat(" ", igap) + valTxt
		pad := innerW - 2 - lipgloss.Width(row)
		if pad < 0 {
			pad = 0
		}
		railStyle := lipgloss.NewStyle().Background(bg).Foreground(HexCodex).Bold(true)
		bodyLines = append(bodyLines, railStyle.Render(rail)+row+lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad)))
		if selected && item.Hint != "" {
			hint := lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render(truncate(item.Hint, innerW-2))
			hpad := innerW - 2 - lipgloss.Width(hint)
			if hpad < 0 {
				hpad = 0
			}
			bodyLines = append(bodyLines, lipgloss.NewStyle().Background(bg).Render("  ")+hint+lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", hpad)))
		}
	}

	avail := max(1, innerH-len(lines))
	start := 0
	if len(bodyLines) > avail {
		start = clampInt(selLine-avail/2, 0, len(bodyLines)-avail)
	}
	end := min(len(bodyLines), start+avail)
	lines = append(lines, bodyLines[start:end]...)

	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderAct).
		Background(HexObsidian).
		Width(w - 2).
		Height(innerH).
		MaxHeight(h).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
}

func (m Model) renderSettingsStatus(w, h int) string {
	innerW := max(14, w-4)
	innerH := max(2, h-2)

	kv := func(k, v string, vCol lipgloss.Color) string {
		label := lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("%-11s", k))
		val := lipgloss.NewStyle().Foreground(vCol).Render(truncate(v, max(4, innerW-12)))
		return lipgloss.NewStyle().MaxWidth(innerW).Render(label + " " + val)
	}

	rs := m.settings.RoomState
	hs := m.settings.HubState
	boardTxt := "none"
	boardCol := HexMuted
	if rs.BoardID != "" {
		boardTxt = fmt.Sprintf("%s (%s)", rs.BoardID, rs.BoardState)
		if rs.BoardState == "live" {
			boardCol = HexCodex
		}
	}
	roomPageTxt := "none"
	if rs.PageID != "" {
		roomPageTxt = fmt.Sprintf("%s v%d", rs.PageID, rs.PageVersion)
	}
	hubPageTxt := "none"
	if hs.PageID != "" {
		hubPageTxt = fmt.Sprintf("%s v%d", hs.PageID, hs.PageVersion)
	}

	keyCol := HexCodex
	keyTxt := m.settingDisplayValue("minamo.key")
	if keyTxt == "not set" {
		keyCol = HexMuted
	} else if keyTxt == "error" {
		keyCol = HexDanger
	}
	enCol := HexMuted
	enTxt := "disabled"
	if m.settings.Config.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1" {
		enCol = HexCodex
		enTxt = "enabled (" + minamo.NormalizeMode(m.settings.Config.Minamo.Mode) + ")"
	}
	rexTxt := "not detected"
	rexCol := HexMuted
	if m.settings.RexEnv.InRex {
		rexCol = HexCodex
		rexTxt = "connected"
		if m.settings.RexEnv.BlockID != "" {
			rexTxt += " (" + rex.ShortBlockID(m.settings.RexEnv.BlockID) + ")"
		}
	}

	roomName := m.activeRoom.Name
	if roomName == "" {
		roomName = "—"
	}

	lines := []string{
		lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render("◈ MINAMO & SYSTEM STATUS"),
		RenderDitherRule(innerW, ColBorderDim),
		kv("status", enTxt, enCol),
		kv("api", m.settings.KeyInfo.APIURL, HexText),
		kv("key", keyTxt, keyCol),
		kv("room", roomName, HexBright),
		kv("synced", fmt.Sprintf("#%d", rs.LastSyncedSeq), HexText),
		kv("board", boardTxt, boardCol),
		kv("room page", roomPageTxt, HexText),
		kv("hub page", hubPageTxt, HexText),
		"",
		lipgloss.NewStyle().Foreground(HexCodex).Bold(true).MaxWidth(innerW).Render("ACTIONS"),
		RenderDitherRule(innerW, ColBorderDim),
		lipgloss.NewStyle().Foreground(HexText).MaxWidth(innerW).Render("  b   start/end room board"),
		lipgloss.NewStyle().Foreground(HexText).MaxWidth(innerW).Render("  P   sync room page"),
		lipgloss.NewStyle().Foreground(HexText).MaxWidth(innerW).Render("  H   sync multi-room hub page"),
		"",
		lipgloss.NewStyle().Foreground(HexCodex).Bold(true).MaxWidth(innerW).Render("MEMORY BRIDGE"),
		RenderDitherRule(innerW, ColBorderDim),
		kv("onboarded", fmt.Sprintf("%v", m.settings.Config.Memory.Onboarded), HexText),
		kv("mode", memory.NormalizeMode(m.settings.Config.Memory.Mode), HexCodex),
		kv("write", memory.NormalizeWriteTarget(m.settings.Config.Memory.WriteTarget), HexText),
		kv("sources", fmt.Sprintf("%d active (%d local)", m.settings.MemSources, m.settings.MemDetected), HexText),
		"",
		lipgloss.NewStyle().Foreground(HexCodex).Bold(true).MaxWidth(innerW).Render("ENVIRONMENT"),
		RenderDitherRule(innerW, ColBorderDim),
		kv("store", m.store.BaseDir, HexText),
		kv("rex", rexTxt, rexCol),
		kv("resume", fmt.Sprintf("%v", m.settings.RexEnv.ResumeReady), HexText),
	}
	if m.settings.KeyErr != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(HexDanger).MaxWidth(innerW).Render(truncate("key error: "+m.settings.KeyErr, innerW)))
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderDim).
		Background(HexObsidian).
		Width(w - 2).
		Height(innerH).
		MaxHeight(h).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
}
