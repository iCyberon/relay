package tui

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/store"
)

const (
	viewRoom      = 0
	viewDashboard = 1
	viewSettings  = 2

	logStyleSplit   = 0
	logStyleGrouped = 1
)

type tickMsg time.Time
type refreshTriggerMsg time.Time
type refreshMsg struct {
	rooms    []store.RoomSummary
	peers    []store.Peer
	events   []store.Event
	claims   []store.Claim
	pins     []store.Pin
	memNotes []memory.Note
	err      error
}
type memCheckMsg struct {
	needed   bool
	detected int
}
type clearAlertMsg struct{}
type cleanupAdviceMsg store.CleanupAdvice
type sendDoneMsg struct {
	ev  store.Event
	err error
}
type rexFocusDoneMsg struct {
	peerID string
	err    error
}

type Config struct {
	Store          *store.Store
	StoreDir       string
	InitialRoom    store.RoomMeta
	DemoMode       bool
	HasTarget      bool
	LogStyle       string
	StartDashboard bool
	NotifyMode     string
	RexMode        string
}

type Model struct {
	store     *store.Store
	demoMode  bool
	hasTarget bool

	viewMode      int
	prevViewMode  int
	logStyle      int
	selectedPeers map[string]bool

	rooms        []store.RoomSummary
	activeIdx    int
	activeRoom   store.RoomMeta
	peers        []store.Peer
	events       []store.Event
	claims       []store.Claim
	pins         []store.Pin
	memNotes     []memory.Note
	lastSeenSeq  int64
	activityHist []float64

	width         int
	height        int
	phase         float64
	pulses        []SignalPulse
	selected      int
	autoFollow    bool
	scrollOff     int
	filterMode    int
	inspecting    bool
	contextOpen   bool
	inspectScroll int

	searching   bool
	searchInput textinput.Model
	searchQuery string

	storeDir        string
	notifyMode      string
	lastNotifyAt    time.Time
	pendingAlertSeq string
	cleanupAdvice   store.CleanupAdvice

	rexEnabled     bool
	rexResumeToken string
	lastOSC7501    string
	lastOSC7577    string
	needsAttention bool
	attentionMsg   string

	pickerOpen  bool
	pickerInput textinput.Model
	pickerIdx   int

	dashSelected int

	settingsIdx     int
	settingsEditing bool
	settingsInput   textinput.Model
	settings        settingsSnapshot

	memOnboardNeeded bool
	memDetectedCount int
	memOnboardOpen   bool

	composing bool
	input     textinput.Model
	statusMsg string
	statusErr bool

	ctx    context.Context
	cancel context.CancelFunc
}

var filterLabels = []string{"ALL", "MSG", "ACTION"}

func New(cfg Config) Model {
	ti := textinput.New()
	ti.Placeholder = "message @all  (or @agent-id message...)"
	ti.CharLimit = 2000
	ti.Width = 60
	ti.Prompt = " @human ▸ "

	pi := textinput.New()
	pi.Placeholder = "Search rooms by name, path, or active agent…"
	pi.CharLimit = 120
	pi.Width = 48
	pi.Prompt = " ⌕ "

	si := textinput.New()
	si.Placeholder = "Search messages, sender, kind, attachment…"
	si.CharLimit = 120
	si.Width = 48
	si.Prompt = " / "

	seti := textinput.New()
	seti.CharLimit = 512
	seti.Width = 48
	seti.Prompt = " ▸ "

	ctx, cancel := context.WithCancel(context.Background())

	style := logStyleSplit
	if strings.EqualFold(strings.TrimSpace(cfg.LogStyle), "grouped") {
		style = logStyleGrouped
	}
	vm := viewRoom
	if cfg.StartDashboard {
		vm = viewDashboard
	}
	nm := strings.TrimSpace(cfg.NotifyMode)
	if nm == "" {
		nm = "auto"
	}
	rexOn := rex.InRex()
	switch strings.ToLower(strings.TrimSpace(cfg.RexMode)) {
	case "on", "true", "1":
		rexOn = true
	case "off", "false", "0":
		rexOn = false
	}

	m := Model{
		store:          cfg.Store,
		storeDir:       cfg.StoreDir,
		demoMode:       cfg.DemoMode,
		hasTarget:      cfg.HasTarget,
		viewMode:       vm,
		logStyle:       style,
		selectedPeers:  make(map[string]bool),
		activeRoom:     cfg.InitialRoom,
		activityHist:   make([]float64, 28),
		autoFollow:     true,
		input:          ti,
		pickerInput:    pi,
		searchInput:    si,
		settingsInput:  seti,
		notifyMode:     nm,
		rexEnabled:     rexOn,
		rexResumeToken: os.Getenv("OSC7577_TOKEN"),
		ctx:            ctx,
		cancel:         cancel,
	}
	if cfg.InitialRoom.ID != "" {
		m.rooms = []store.RoomSummary{{Meta: cfg.InitialRoom}}
	}
	m.pulses = append(m.pulses,
		SignalPulse{OriginX: 0.22, Age: 0.35, Intensity: 0.75, Color: ColPhosphor},
		SignalPulse{OriginX: 0.78, Age: 0.85, Intensity: 0.55, Color: harnessRGB("antigravity")},
	)
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.refreshCmd(),
		m.cleanupCheckCmd(),
		m.memCheckCmd(),
		animTickCmd(),
		pollTickCmd(),
	}
	if m.demoMode {
		go runDemoTraffic(m.ctx, m.store, m.activeRoom)
	}
	return tea.Batch(cmds...)
}

func (m Model) cleanupCheckCmd() tea.Cmd {
	st := m.store
	if m.demoMode {
		return nil
	}
	return func() tea.Msg {
		adv, err := st.CheckCleanupAdvice()
		if err != nil {
			return nil
		}
		return cleanupAdviceMsg(adv)
	}
}

func (m Model) memCheckCmd() tea.Cmd {
	st := m.store
	room := m.activeRoom
	if m.demoMode {
		return nil
	}
	return func() tea.Msg {
		cfg := st.LoadConfig().Memory
		if cfg.Onboarded {
			return memCheckMsg{needed: false}
		}
		return memCheckMsg{needed: true, detected: len(memory.DetectExisting(room.Dir, ""))}
	}
}

func animTickCmd() tea.Cmd {
	return tea.Tick(65*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func pollTickCmd() tea.Cmd {
	return tea.Tick(260*time.Millisecond, func(t time.Time) tea.Msg {
		return refreshTriggerMsg(t)
	})
}

func (m Model) refreshCmd() tea.Cmd {
	st := m.store
	active := m.activeRoom
	hasTarget := m.hasTarget
	return func() tea.Msg {
		if hasTarget && active.ID != "" {
			_, _ = st.EnsureRoom(active)
		}
		rooms, err := st.ListRooms()
		if err != nil {
			return refreshMsg{err: err}
		}
		if active.ID == "" && len(rooms) > 0 {
			active = rooms[0].Meta
		}
		if active.ID == "" {
			return refreshMsg{rooms: rooms}
		}
		peers, _, err := st.Who(active)
		if err != nil {
			return refreshMsg{rooms: rooms, err: err}
		}
		evs, _, err := st.Log(active, 200)
		if err != nil {
			return refreshMsg{rooms: rooms, peers: peers, err: err}
		}
		claims, _ := st.Claims(active)
		pins, _ := st.Pins(active)
		var memNotes []memory.Note
		if br := memory.Open(st, active, ""); br.Enabled() && br.Config.Onboarded {
			mctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			memNotes, _ = br.Recall(mctx, memory.RecallQuery{Limit: 5})
			cancel()
		}
		return refreshMsg{
			rooms:    rooms,
			peers:    peers,
			events:   evs,
			claims:   claims,
			pins:     pins,
			memNotes: memNotes,
		}
	}
}

func (m Model) sendMessageCmd(raw string) tea.Cmd {
	st := m.store
	room := m.activeRoom
	return func() tea.Msg {
		to := "@all"
		body := strings.TrimSpace(raw)
		if strings.HasPrefix(body, "@") {
			parts := strings.SplitN(body, " ", 2)
			if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
				to = parts[0]
				body = strings.TrimSpace(parts[1])
			}
		}
		if body == "" {
			return sendDoneMsg{err: fmt.Errorf("empty message")}
		}
		ev, err := st.Send(room, store.SendRequest{
			From:        "human",
			FromHarness: "human",
			To:          to,
			Kind:        store.KindMsg,
			Body:        body,
		})
		return sendDoneMsg{ev: ev, err: err}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if msg.Width > 20 {
			m.input.Width = msg.Width - 18
		}
		m.pickerInput.Width = max(20, min(60, msg.Width-18))
		return m, nil

	case tickMsg:
		m.phase += 0.085
		next := m.pulses[:0]
		for _, p := range m.pulses {
			p.Age += 0.065
			if p.Age < 3.6 {
				next = append(next, p)
			}
		}
		m.pulses = next
		if len(m.activityHist) > 0 {
			m.activityHist[len(m.activityHist)-1] *= 0.965
		}
		return m, animTickCmd()

	case refreshTriggerMsg:
		return m, tea.Batch(m.refreshCmd(), pollTickCmd())

	case clearAlertMsg:
		m.pendingAlertSeq = ""
		return m, nil

	case rexFocusDoneMsg:
		if msg.err != nil {
			m.statusMsg = "rex focus failed: " + msg.err.Error()
			m.statusErr = true
		} else {
			m.statusMsg = fmt.Sprintf("focused Rex pane for %s", msg.peerID)
			m.statusErr = false
		}
		return m, nil

	case settingsActionDoneMsg:
		if msg.err != nil {
			if msg.status != "" {
				m.statusMsg = msg.status
			} else {
				m.statusMsg = msg.err.Error()
			}
			m.statusErr = true
		} else {
			m.statusMsg = msg.status
			m.statusErr = false
		}
		m.loadSettingsSnapshot()
		return m, nil

	case cleanupAdviceMsg:
		m.cleanupAdvice = store.CleanupAdvice(msg)
		if msg.Suggest || msg.AutoCleaned > 0 {
			m.statusMsg = msg.Message
			m.statusErr = false
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
		return m, nil

	case memCheckMsg:
		m.memOnboardNeeded = msg.needed
		m.memDetectedCount = msg.detected
		return m, nil

	case refreshMsg:
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.rooms = msg.rooms
		if m.activeRoom.ID == "" && len(m.rooms) > 0 {
			m.activeRoom = m.rooms[0].Meta
			m.activeIdx = 0
		} else {
			for i, r := range m.rooms {
				if r.Meta.ID == m.activeRoom.ID {
					m.activeIdx = i
					m.activeRoom = r.Meta
					break
				}
			}
		}
		m.peers = msg.peers
		m.claims = msg.claims
		m.pins = msg.pins
		m.memNotes = msg.memNotes

		prevSeq := m.lastSeenSeq
		m.events = msg.events
		if len(m.events) > 0 {
			newest := m.events[len(m.events)-1]
			if prevSeq > 0 && newest.Seq > prevSeq {
				for _, ev := range m.events {
					if ev.Seq > prevSeq {
						m.spawnPulseForEvent(ev)
						m.bumpActivity(ev)
						if title, body, ok := ShouldNotifyEvent(ev); ok {
							m.needsAttention = true
							attn := strings.TrimPrefix(title, "relay: ")
							if b := strings.TrimSpace(body); b != "" {
								attn += " — " + b
							}
							m.attentionMsg = attn
							if time.Since(m.lastNotifyAt) >= 5*time.Second {
								m.lastNotifyAt = time.Now()
								m.pendingAlertSeq += SendNotification(m.notifyMode, title, body)
							}
						}
					}
				}
			} else if prevSeq == 0 {
				m.recomputeActivity()
			}
			m.lastSeenSeq = newest.Seq
		}

		filtered := m.filteredEvents()
		if m.autoFollow && len(filtered) > 0 {
			m.selected = len(filtered) - 1
			m.scrollOff = 0
		} else if m.selected >= len(filtered) {
			m.selected = max(0, len(filtered)-1)
		}
		if m.dashSelected >= len(m.rooms) {
			m.dashSelected = max(0, len(m.rooms)-1)
		}
		m.syncRexStatus()
		m.syncRexResume()
		if m.pendingAlertSeq != "" {
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
		return m, nil

	case sendDoneMsg:
		if msg.err != nil {
			m.statusMsg = "send failed: " + msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.statusMsg = fmt.Sprintf("sent #%d → %s", msg.ev.Seq, msg.ev.To)
		m.statusErr = false
		m.clearAttention()
		m.spawnPulseForEvent(msg.ev)
		if m.pendingAlertSeq != "" {
			return m, tea.Batch(m.refreshCmd(), func() tea.Msg { return clearAlertMsg{} })
		}
		return m, m.refreshCmd()

	case tea.MouseMsg:
		if m.composing {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			if m.pickerOpen {
				if m.pickerIdx > 0 {
					m.pickerIdx--
				}
			} else if m.viewMode == viewSettings {
				if m.settingsIdx > 0 {
					m.settingsIdx--
				}
			} else if m.viewMode == viewDashboard {
				if m.dashSelected > 0 {
					m.dashSelected--
				}
			} else {
				m.moveSelection(-3)
			}
		case tea.MouseButtonWheelDown:
			if m.pickerOpen {
				matches := m.filteredRooms()
				if m.pickerIdx < len(matches)-1 {
					m.pickerIdx++
				}
			} else if m.viewMode == viewSettings {
				if m.settingsIdx < len(settingItems)-1 {
					m.settingsIdx++
				}
			} else if m.viewMode == viewDashboard {
				if m.dashSelected < len(m.rooms)-1 {
					m.dashSelected++
				}
			} else {
				m.moveSelection(3)
			}
		case tea.MouseButtonLeft:
			if msg.Action == tea.MouseActionPress {
				return m, m.handleMouseClick(msg.X, msg.Y)
			}
		}
		return m, nil

	case tea.KeyMsg:
		if m.composing {
			switch msg.String() {
			case "esc":
				m.composing = false
				m.input.Blur()
				return m, nil
			case "enter":
				val := m.input.Value()
				m.input.SetValue("")
				m.composing = false
				m.input.Blur()
				if strings.TrimSpace(val) == "" {
					return m, nil
				}
				return m, m.sendMessageCmd(val)
			case "ctrl+c":
				m.cancel()
				return m, tea.Quit
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}

		if m.searching {
			switch msg.String() {
			case "esc":
				m.searching = false
				m.searchQuery = ""
				m.searchInput.SetValue("")
				m.searchInput.Blur()
				m.ensureValidSelection()
				return m, nil
			case "enter":
				m.searching = false
				m.searchQuery = strings.TrimSpace(m.searchInput.Value())
				m.searchInput.Blur()
				m.ensureValidSelection()
				return m, nil
			case "ctrl+c":
				m.cancel()
				return m, tea.Quit
			}
			var cmd tea.Cmd
			m.searchInput, cmd = m.searchInput.Update(msg)
			m.searchQuery = strings.TrimSpace(m.searchInput.Value())
			m.ensureValidSelection()
			return m, cmd
		}

		if m.settingsEditing {
			switch msg.String() {
			case "esc":
				m.settingsEditing = false
				m.settingsInput.Blur()
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoNormal
				return m, nil
			case "enter":
				m.commitSettingEdit()
				return m, nil
			case "ctrl+c":
				m.cancel()
				return m, tea.Quit
			}
			var cmd tea.Cmd
			m.settingsInput, cmd = m.settingsInput.Update(msg)
			return m, cmd
		}

		if msg.String() == "ctrl+c" {
			m.cancel()
			return m, tea.Quit
		}

		if msg.String() == "ctrl+k" {
			if m.pickerOpen {
				m.closePicker()
			} else {
				m.openPicker()
				return m, textinput.Blink
			}
			return m, nil
		}

		if m.memOnboardOpen {
			switch msg.String() {
			case "esc", "M":
				m.memOnboardOpen = false
				return m, nil
			case "1":
				cfg := m.store.LoadConfig()
				cfg.Memory.Onboarded = true
				cfg.Memory.Mode = memory.ModeBridge
				cfg.Memory.WriteTarget = memory.WriteRelayMD
				cfg.Memory.BridgeHarnesses = true
				_ = m.store.SaveConfig(cfg)
				m.memOnboardOpen = false
				m.memOnboardNeeded = false
				m.statusMsg = "memory bridge enabled (relay-md + harness sources)"
				m.statusErr = false
				return m, m.refreshCmd()
			case "2":
				m.memOnboardOpen = false
				m.openSettings()
				m.settingsIdx = settingIndexByID("mem.folder")
				return m, m.beginSettingEdit(settingItems[m.settingsIdx])
			case "3":
				m.memOnboardOpen = false
				m.openSettings()
				m.settingsIdx = settingIndexByID("mem.recall_cmd")
				return m, m.beginSettingEdit(settingItems[m.settingsIdx])
			case "4":
				cfg := m.store.LoadConfig()
				cfg.Memory.Onboarded = true
				cfg.Memory.Mode = memory.ModeDisabled
				cfg.Memory.WriteTarget = memory.WriteNone
				_ = m.store.SaveConfig(cfg)
				m.memOnboardOpen = false
				m.memOnboardNeeded = false
				m.memNotes = nil
				m.statusMsg = "memory bridge disabled"
				m.statusErr = false
				return m, nil
			}
			return m, nil
		}

		if m.pickerOpen {
			matches := m.filteredRooms()
			switch msg.String() {
			case "esc":
				m.closePicker()
				return m, nil
			case "up", "ctrl+p":
				if m.pickerIdx > 0 {
					m.pickerIdx--
				}
				return m, nil
			case "down", "ctrl+n":
				if m.pickerIdx < len(matches)-1 {
					m.pickerIdx++
				}
				return m, nil
			case "enter":
				if len(matches) > 0 {
					idx := clampInt(m.pickerIdx, 0, len(matches)-1)
					m.switchRoom(matches[idx].Room.Meta)
					m.viewMode = viewRoom
					m.closePicker()
					return m, m.refreshCmd()
				}
				m.closePicker()
				return m, nil
			}
			var cmd tea.Cmd
			m.pickerInput, cmd = m.pickerInput.Update(msg)
			m.pickerIdx = 0
			return m, cmd
		}

		switch msg.String() {
		case "q":
			m.cancel()
			return m, tea.Quit
		case "r":
			m.openPicker()
			return m, textinput.Blink
		case "D":
			m.toggleDashboard()
			m.syncRexResume()
			if m.pendingAlertSeq != "" {
				return m, tea.Batch(m.refreshCmd(), func() tea.Msg { return clearAlertMsg{} })
			}
			return m, m.refreshCmd()
		case "S", ",":
			if m.viewMode == viewSettings {
				m.closeSettings()
			} else {
				m.openSettings()
			}
			if m.pendingAlertSeq != "" {
				return m, func() tea.Msg { return clearAlertMsg{} }
			}
			return m, nil
		case "M":
			m.memOnboardOpen = true
			if m.memDetectedCount == 0 && !m.demoMode {
				m.memDetectedCount = len(memory.DetectExisting(m.activeRoom.Dir, ""))
			}
			return m, nil
		case "d":
			if m.viewMode == viewDashboard {
				m.viewMode = viewRoom
				return m, nil
			}
		case "esc":
			if m.viewMode == viewSettings {
				m.closeSettings()
				if m.pendingAlertSeq != "" {
					return m, func() tea.Msg { return clearAlertMsg{} }
				}
				return m, nil
			}
			if m.inspecting {
				m.inspecting = false
				m.inspectScroll = 0
				return m, nil
			}
			if m.contextOpen {
				m.contextOpen = false
				return m, nil
			}
			if m.searchQuery != "" {
				m.searchQuery = ""
				m.searchInput.SetValue("")
				m.ensureValidSelection()
				return m, nil
			}
			if m.viewMode == viewDashboard {
				m.viewMode = viewRoom
				return m, nil
			}
		case "/":
			if m.viewMode == viewRoom {
				m.searching = true
				m.searchInput.SetValue(m.searchQuery)
				m.searchInput.Focus()
				return m, textinput.Blink
			}
		case "i":
			if m.viewMode == viewRoom {
				if m.activeRoom.ID == "" {
					m.statusMsg = "no active room"
					m.statusErr = true
					return m, nil
				}
				m.clearAttention()
				m.composing = true
				m.input.Focus()
				if m.pendingAlertSeq != "" {
					return m, tea.Batch(textinput.Blink, func() tea.Msg { return clearAlertMsg{} })
				}
				return m, textinput.Blink
			}
		case "p":
			m.pulses = append(m.pulses, SignalPulse{
				OriginX:   0.15 + rand.Float64()*0.70,
				Age:       0,
				Intensity: 1.0,
				Color:     ColPhosphor,
			})
			m.bumpActivity(store.Event{Type: store.EventTypeMsg})
		}

		if m.viewMode == viewSettings {
			return m.updateSettingsKeys(msg)
		}
		if m.viewMode == viewDashboard {
			return m.updateDashboardKeys(msg)
		}
		return m.updateRoomKeys(msg)
	}
	return m, nil
}

func (m Model) updateDashboardKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	active, _ := m.splitRooms()
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		if idx < len(active) {
			m.switchRoom(active[idx].Meta)
			m.viewMode = viewRoom
			return m, m.refreshCmd()
		}
		return m, nil
	}
	ordered := append(append([]store.RoomSummary{}, active...), m.idleRooms()...)
	cols := dashboardCols(m.width)
	switch k {
	case "left", "h":
		if m.dashSelected > 0 {
			m.dashSelected--
		}
	case "right", "l":
		if m.dashSelected < len(ordered)-1 {
			m.dashSelected++
		}
	case "up", "k":
		if m.dashSelected-cols >= 0 {
			m.dashSelected -= cols
		} else {
			m.dashSelected = 0
		}
	case "down", "j":
		if m.dashSelected+cols < len(ordered) {
			m.dashSelected += cols
		} else if len(ordered) > 0 {
			m.dashSelected = len(ordered) - 1
		}
	case "enter":
		if m.dashSelected >= 0 && m.dashSelected < len(ordered) {
			m.switchRoom(ordered[m.dashSelected].Meta)
			m.viewMode = viewRoom
			return m, m.refreshCmd()
		}
	}
	return m, nil
}

func (m Model) updateRoomKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		idx := int(k[0] - '1')
		if idx < len(m.peers) {
			m.togglePeerFilter(m.peers[idx].ID)
		}
		return m, nil
	}
	switch k {
	case "0":
		if len(m.selectedPeers) > 0 {
			m.selectedPeers = make(map[string]bool)
			m.ensureValidSelection()
			m.statusMsg = "peer filter cleared"
			m.statusErr = false
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
	case "v":
		if m.logStyle == logStyleSplit {
			m.logStyle = logStyleGrouped
			m.statusMsg = "log view: grouped"
		} else {
			m.logStyle = logStyleSplit
			m.statusMsg = "log view: split"
		}
		m.statusErr = false
	case "tab":
		if len(m.rooms) > 1 {
			m.activeIdx = (m.activeIdx + 1) % len(m.rooms)
			m.switchRoom(m.rooms[m.activeIdx].Meta)
			return m, m.refreshCmd()
		}
	case "shift+tab":
		if len(m.rooms) > 1 {
			m.activeIdx = (m.activeIdx - 1 + len(m.rooms)) % len(m.rooms)
			m.switchRoom(m.rooms[m.activeIdx].Meta)
			return m, m.refreshCmd()
		}
	case "f":
		m.filterMode = (m.filterMode + 1) % len(filterLabels)
		m.ensureValidSelection()
		m.autoFollow = true
		m.inspectScroll = 0
		m.statusMsg = "filter: " + filterLabels[m.filterMode]
		m.statusErr = false
	case "up", "k":
		m.moveSelection(-1)
		if m.pendingAlertSeq != "" {
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
	case "down", "j":
		m.moveSelection(1)
		if m.pendingAlertSeq != "" {
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
	case "pgup", "ctrl+u":
		m.moveSelection(-8)
	case "pgdown", "ctrl+d":
		m.moveSelection(8)
	case "[", "K":
		if m.inspecting && m.inspectScroll > 0 {
			m.inspectScroll = max(0, m.inspectScroll-3)
		}
	case "]", "J":
		if m.inspecting {
			m.inspectScroll += 3
		}
	case "g", "home":
		if len(m.filteredEvents()) > 0 {
			m.selected = 0
			m.autoFollow = false
			m.inspectScroll = 0
		}
	case "G", "end":
		filtered := m.filteredEvents()
		m.selected = max(0, len(filtered)-1)
		m.autoFollow = true
		m.scrollOff = 0
		m.inspectScroll = 0
	case "c":
		m.contextOpen = !m.contextOpen
		if m.contextOpen {
			m.inspecting = false
		}
	case "y":
		filtered := m.filteredEvents()
		if len(filtered) > 0 {
			ev := filtered[clampInt(m.selected, 0, len(filtered)-1)]
			osc52, err := CopyToClipboard(ev.Body)
			m.pendingAlertSeq += osc52
			if err != nil {
				m.statusMsg = fmt.Sprintf("yanked #%d (osc52)", ev.Seq)
			} else {
				m.statusMsg = fmt.Sprintf("copied #%d to clipboard", ev.Seq)
			}
			m.statusErr = false
			return m, func() tea.Msg { return clearAlertMsg{} }
		}
	case "o":
		m.clearAttention()
		if !m.rexEnabled {
			m.statusMsg = "not running inside Rex terminal"
			m.statusErr = true
			return m, nil
		}
		peer, ok := m.targetRexPeer()
		if !ok || peer.RexBlock == "" {
			m.statusMsg = "selected peer has no Rex pane"
			m.statusErr = true
			if m.pendingAlertSeq != "" {
				return m, func() tea.Msg { return clearAlertMsg{} }
			}
			return m, nil
		}
		ctx := m.ctx
		cmds := []tea.Cmd{func() tea.Msg {
			err := rex.FocusBlock(ctx, peer.RexBlock)
			return rexFocusDoneMsg{peerID: peer.ID, err: err}
		}}
		if m.pendingAlertSeq != "" {
			cmds = append(cmds, func() tea.Msg { return clearAlertMsg{} })
		}
		return m, tea.Batch(cmds...)
	case "enter":
		if len(m.filteredEvents()) > 0 {
			m.clearAttention()
			m.inspecting = !m.inspecting
			if m.inspecting {
				m.contextOpen = false
			}
			m.inspectScroll = 0
			if m.pendingAlertSeq != "" {
				return m, func() tea.Msg { return clearAlertMsg{} }
			}
		}
	}
	return m, nil
}

func (m *Model) handleMouseClick(x, y int) tea.Cmd {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 110
	}
	if h <= 0 {
		h = 32
	}

	if m.pickerOpen {
		boxW := min(72, w-6)
		boxH := min(h-6, 22)
		topY := max(0, (h-boxH)/2)
		leftX := max(0, (w-boxW)/2)
		if x < leftX || x >= leftX+boxW || y < topY || y >= topY+boxH {
			m.closePicker()
			return nil
		}
		listStartY := topY + 4
		rel := y - listStartY
		if rel >= 0 {
			idx := rel / 2
			matches := m.filteredRooms()
			if idx >= 0 && idx < len(matches) {
				m.switchRoom(matches[idx].Room.Meta)
				m.viewMode = viewRoom
				m.closePicker()
				return m.refreshCmd()
			}
		}
		return nil
	}

	if y == 3 {
		if x < w/2 {
			m.openPicker()
			return textinput.Blink
		}
		m.toggleDashboard()
		return m.refreshCmd()
	}

	headerH := 5
	bodyY := y - headerH
	if bodyY < 0 {
		return nil
	}

	if m.viewMode == viewDashboard {
		active, idle := m.splitRooms()
		cols := dashboardCols(w)
		gridTop := 10
		if bodyY >= gridTop && len(active) > 0 {
			cardH := 6
			gridRows := (len(active) + cols - 1) / cols
			relRow := (bodyY - gridTop) / cardH
			if relRow >= 0 && relRow < gridRows {
				colW := max(1, (w-2)/cols)
				col := clampInt((x-1)/colW, 0, cols-1)
				idx := relRow*cols + col
				if idx < len(active) {
					m.switchRoom(active[idx].Meta)
					m.viewMode = viewRoom
					return m.refreshCmd()
				}
			}
			idleTop := gridTop + gridRows*cardH + 2
			if bodyY >= idleTop && len(idle) > 0 {
				idx := bodyY - idleTop
				if idx >= 0 && idx < len(idle) {
					m.switchRoom(idle[idx].Meta)
					m.viewMode = viewRoom
					return m.refreshCmd()
				}
			}
		}
		return nil
	}

	if w >= 86 {
		leftW := clampInt(w*30/100, 28, 38)
		if m.inspecting && len(m.filteredEvents()) > 0 {
			if w >= 116 {
				leftW = clampInt(w*24/100, 26, 32)
			} else {
				leftW = 0
			}
		}
		if leftW > 0 && x < leftW {
			peerY := bodyY - 3
			if peerY >= 0 {
				acc := 0
				for _, p := range m.peers {
					ch := peerCardLineCount(p)
					if peerY >= acc && peerY < acc+ch {
						m.togglePeerFilter(p.ID)
						return nil
					}
					acc += ch
				}
			}
			return nil
		}
	}

	return nil
}

func (m *Model) openPicker() {
	m.pickerOpen = true
	m.pickerIdx = 0
	m.pickerInput.SetValue("")
	m.pickerInput.Focus()
}

func (m *Model) closePicker() {
	m.pickerOpen = false
	m.pickerInput.Blur()
}

func (m *Model) toggleDashboard() {
	if m.viewMode == viewDashboard {
		m.viewMode = viewRoom
		return
	}
	m.viewMode = viewDashboard
	m.inspecting = false
}

func (m *Model) togglePeerFilter(peerID string) {
	if peerID == "" {
		return
	}
	if m.selectedPeers[peerID] {
		delete(m.selectedPeers, peerID)
	} else {
		m.selectedPeers[peerID] = true
	}
	m.ensureValidSelection()
	m.inspectScroll = 0
	h := "agent"
	for _, p := range m.peers {
		if p.ID == peerID {
			h = p.Harness
			break
		}
	}
	m.pulses = append(m.pulses, SignalPulse{
		OriginX:   0.2 + rand.Float64()*0.6,
		Age:       0,
		Intensity: 0.75,
		Color:     harnessRGB(h),
	})
}

func (m *Model) ensureValidSelection() {
	filtered := m.filteredEvents()
	if len(filtered) == 0 {
		m.selected = 0
		m.autoFollow = true
		return
	}
	if m.selected >= len(filtered) {
		m.selected = len(filtered) - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

func (m *Model) moveSelection(delta int) {
	filtered := m.filteredEvents()
	if len(filtered) == 0 {
		m.selected = 0
		m.autoFollow = true
		return
	}
	next := m.selected + delta
	if next < 0 {
		next = 0
	}
	if next >= len(filtered) {
		next = len(filtered) - 1
	}
	if next != m.selected {
		m.inspectScroll = 0
	}
	m.selected = next
	if delta < 0 {
		m.autoFollow = next == len(filtered)-1
	} else {
		m.autoFollow = next >= len(filtered)-1
	}
	m.clearAttention()
}

func (m *Model) clearAttention() {
	if !m.needsAttention {
		return
	}
	m.needsAttention = false
	m.attentionMsg = ""
	m.syncRexStatus()
}

func (m *Model) syncRexStatus() {
	if !m.rexEnabled {
		return
	}
	roomName := m.activeRoom.Name
	if roomName == "" {
		roomName = "relay"
	}
	rep := rex.StatusReport{
		App:      "relay",
		Progress: -1,
	}
	if m.needsAttention {
		rep.State = rex.StateBlocked
		rep.Kind = rex.KindQuestion
		rep.Msg = m.attentionMsg
	} else {
		activeCount := len(m.peers)
		if m.viewMode == viewDashboard {
			activeCount = 0
			for _, r := range m.rooms {
				activeCount += r.ActivePeers
			}
		}
		if activeCount > 0 {
			rep.State = rex.StateWorking
			if m.viewMode == viewDashboard {
				rep.Msg = fmt.Sprintf("dashboard: %d active peers", activeCount)
			} else {
				rep.Msg = fmt.Sprintf("%s: %d peers", roomName, activeCount)
			}
		} else {
			rep.State = rex.StateIdle
			rep.Msg = fmt.Sprintf("%s: idle", roomName)
		}
	}
	seq := rex.FormatOSC7501(rep)
	if seq != "" && seq != m.lastOSC7501 {
		m.lastOSC7501 = seq
		m.pendingAlertSeq += seq
	}
}

func (m *Model) syncRexResume() {
	if m.demoMode || m.rexResumeToken == "" {
		return
	}
	argv := []string{"relay", "watch"}
	if m.viewMode == viewDashboard {
		argv = append(argv, "--dashboard")
	} else if m.activeRoom.ID != "" {
		argv = append(argv, "--room", m.activeRoom.ID)
	}
	if m.storeDir != "" {
		argv = append(argv, "--store", m.storeDir)
	}
	if m.logStyle == logStyleGrouped {
		argv = append(argv, "--style", "grouped")
	}
	if m.notifyMode != "" && m.notifyMode != "auto" {
		argv = append(argv, "--notify", m.notifyMode)
	}
	cwd := m.activeRoom.Dir
	if cwd == "" || !strings.HasPrefix(cwd, "/") {
		cwd, _ = os.Getwd()
	}
	key := strings.Join(argv, "\x00") + "\x01" + cwd
	if key == m.lastOSC7577 {
		return
	}
	seq := rex.FormatOSC7577(argv, cwd, os.Getpid(), time.Now(), m.rexResumeToken)
	if seq != "" {
		m.lastOSC7577 = key
		m.pendingAlertSeq += seq
	}
}

func (m Model) targetRexPeer() (store.Peer, bool) {
	if len(m.selectedPeers) == 1 {
		for id := range m.selectedPeers {
			for _, p := range m.peers {
				if p.ID == id {
					return p, true
				}
			}
		}
	}
	if filtered := m.filteredEvents(); len(filtered) > 0 {
		ev := filtered[clampInt(m.selected, 0, len(filtered)-1)]
		for _, p := range m.peers {
			if p.ID == ev.From && p.RexBlock != "" {
				return p, true
			}
		}
	}
	var match store.Peer
	count := 0
	for _, p := range m.peers {
		if p.RexBlock != "" {
			match = p
			count++
		}
	}
	if count == 1 {
		return match, true
	}
	return store.Peer{}, false
}

func (m *Model) switchRoom(room store.RoomMeta) {
	m.activeRoom = room
	m.lastSeenSeq = 0
	m.events = nil
	m.peers = nil
	m.selected = 0
	m.selectedPeers = make(map[string]bool)
	m.autoFollow = true
	m.scrollOff = 0
	m.inspectScroll = 0
	m.inspecting = false
	m.needsAttention = false
	m.attentionMsg = ""
	m.pulses = append(m.pulses, SignalPulse{
		OriginX:   0.5,
		Age:       0,
		Intensity: 0.9,
		Color:     ColAmber,
	})
	m.syncRexStatus()
	m.syncRexResume()
}

func (m *Model) spawnPulseForEvent(ev store.Event) {
	origin := float64((ev.Seq*37)%80+10) / 100.0
	if ev.FromHarness == "human" {
		origin = 0.50
	} else if spec, ok := harness.Lookup(ev.FromHarness); ok {
		origin = spec.PulseOrigin + float64(ev.Seq%5)*0.015 - 0.03
		if origin < 0.06 {
			origin = 0.06
		}
		if origin > 0.94 {
			origin = 0.94
		}
	}
	intensity := 0.85
	if ev.Type == store.EventTypeMsg {
		intensity = 1.0
	}
	m.pulses = append(m.pulses, SignalPulse{
		OriginX:   origin,
		Age:       0,
		Intensity: intensity,
		Color:     harnessRGB(ev.FromHarness),
	})
	if len(m.pulses) > 10 {
		m.pulses = m.pulses[len(m.pulses)-10:]
	}
}

func (m *Model) bumpActivity(ev store.Event) {
	if len(m.activityHist) == 0 {
		return
	}
	copy(m.activityHist, m.activityHist[1:])
	val := 0.45
	if ev.Type == store.EventTypeMsg {
		val = 0.88
	}
	if ev.Kind == store.KindHandoff || ev.Kind == store.KindQuestion {
		val = 1.0
	}
	m.activityHist[len(m.activityHist)-1] = val
}

func (m *Model) recomputeActivity() {
	n := len(m.activityHist)
	if n == 0 {
		return
	}
	for i := range m.activityHist {
		m.activityHist[i] = 0.06
	}
	start := max(0, len(m.events)-n)
	offset := n - (len(m.events) - start)
	for i := start; i < len(m.events); i++ {
		idx := offset + (i - start)
		if idx < 0 || idx >= n {
			continue
		}
		ev := m.events[i]
		v := 0.38
		if ev.Type == store.EventTypeMsg {
			v = 0.72
		}
		if ev.Kind == store.KindHandoff || ev.Kind == store.KindQuestion {
			v = 0.96
		}
		m.activityHist[idx] = v
	}
}

func (m Model) filteredEvents() []store.Event {
	var base []store.Event
	switch m.filterMode {
	case 1:
		for _, ev := range m.events {
			if ev.Type == store.EventTypeMsg {
				base = append(base, ev)
			}
		}
	case 2:
		for _, ev := range m.events {
			if ev.Kind == store.KindQuestion || ev.Kind == store.KindHandoff || ev.Kind == store.KindDone {
				base = append(base, ev)
			}
		}
	default:
		base = m.events
	}
	if len(m.selectedPeers) > 0 {
		peerFiltered := make([]store.Event, 0, len(base))
		for _, ev := range base {
			if m.selectedPeers[ev.From] || (ev.To != "" && ev.To != "@all" && m.selectedPeers[ev.To]) {
				peerFiltered = append(peerFiltered, ev)
			}
		}
		base = peerFiltered
	}
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	if q == "" {
		return base
	}
	out := make([]store.Event, 0, len(base))
	for _, ev := range base {
		if strings.Contains(strings.ToLower(ev.Body), q) ||
			strings.Contains(strings.ToLower(ev.From), q) ||
			strings.Contains(strings.ToLower(ev.To), q) ||
			strings.Contains(strings.ToLower(ev.Kind), q) {
			out = append(out, ev)
			continue
		}
		for _, a := range ev.Attachments {
			if strings.Contains(strings.ToLower(a), q) {
				out = append(out, ev)
				break
			}
		}
	}
	return out
}

func (m Model) splitRooms() ([]store.RoomSummary, []store.RoomSummary) {
	var active, idle []store.RoomSummary
	for _, r := range m.rooms {
		if r.ActivePeers > 0 {
			active = append(active, r)
		} else {
			idle = append(idle, r)
		}
	}
	return active, idle
}

func (m Model) idleRooms() []store.RoomSummary {
	_, idle := m.splitRooms()
	return idle
}

func (m Model) globalActivityBuckets(numBuckets int) ([]float64, int, int) {
	if numBuckets < 4 {
		numBuckets = 4
	}
	counts := make([]int, numBuckets)
	now := time.Now()
	window := 60 * time.Minute
	totalMsgs := 0
	for _, r := range m.rooms {
		for _, ts := range r.RecentTimestamps {
			age := now.Sub(ts)
			if age < 0 || age > window {
				continue
			}
			totalMsgs++
			idx := numBuckets - 1 - int(float64(age)/float64(window)*float64(numBuckets))
			idx = clampInt(idx, 0, numBuckets-1)
			counts[idx]++
		}
	}
	peak := 0
	for _, c := range counts {
		if c > peak {
			peak = c
		}
	}
	out := make([]float64, numBuckets)
	for i, c := range counts {
		if peak > 0 {
			out[i] = math.Min(1.0, float64(c)/float64(peak))
		} else {
			out[i] = 0.06
		}
	}
	return out, totalMsgs, peak
}

type pickerMatch struct {
	Room  store.RoomSummary
	Score int
}

func (m Model) filteredRooms() []pickerMatch {
	q := strings.ToLower(strings.TrimSpace(m.pickerInput.Value()))
	matches := make([]pickerMatch, 0, len(m.rooms))
	for _, r := range m.rooms {
		if q == "" {
			bonus := 0
			if r.ActivePeers > 0 {
				bonus = 100
			}
			matches = append(matches, pickerMatch{Room: r, Score: bonus})
			continue
		}
		score := 0
		ok := false
		if s, _, hit := fuzzyMatch(r.Meta.Name, q); hit {
			score += s * 3
			ok = true
		}
		if s, _, hit := fuzzyMatch(r.Meta.Dir, q); hit {
			score += s
			ok = true
		}
		for _, p := range r.Peers {
			if strings.Contains(strings.ToLower(p.ID), q) || strings.Contains(strings.ToLower(p.Harness), q) {
				score += 12
				ok = true
				break
			}
		}
		if ok {
			if r.ActivePeers > 0 {
				score += 10
			}
			matches = append(matches, pickerMatch{Room: r, Score: score})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		return matches[i].Room.LastActivity.After(matches[j].Room.LastActivity)
	})
	return matches
}

func fuzzyMatch(text, query string) (int, []int, bool) {
	if query == "" {
		return 1, nil, true
	}
	tr := []rune(strings.ToLower(text))
	qr := []rune(strings.ToLower(query))
	var idxs []int
	qi := 0
	score := 0
	last := -2
	for i, r := range tr {
		if qi < len(qr) && r == qr[qi] {
			score += 2
			if i == last+1 {
				score += 5
			}
			if i == 0 || tr[i-1] == '-' || tr[i-1] == '_' || tr[i-1] == '/' {
				score += 4
			}
			idxs = append(idxs, i)
			last = i
			qi++
		}
	}
	if qi != len(qr) {
		return 0, nil, false
	}
	return score, idxs, true
}

func Run(cfg Config) error {
	m := New(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	if m.rexEnabled {
		_, _ = os.Stdout.WriteString(rex.ClearOSC7501(""))
	}
	if !m.demoMode && m.rexResumeToken != "" {
		_, _ = os.Stdout.WriteString(rex.ClearOSC7577(os.Getpid(), time.Now(), m.rexResumeToken))
	}
	m.cancel()
	return err
}

func runDemoTraffic(ctx context.Context, st *store.Store, room store.RoomMeta) {
	_, _ = st.Join(room, store.JoinRequest{Name: "claude", Harness: "claude", Model: "opus-4", Role: "backend & API", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "codex", Harness: "codex", Model: "gpt-5-codex", Role: "tests & perf", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "antigravity", Harness: "antigravity", Model: "gemini-pro", Role: "UI & TUI", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "cursor", Harness: "cursor", Model: "sonnet-4", Role: "frontend & types", Replace: true})

	extraActive := []struct {
		meta store.RoomMeta
		peer store.JoinRequest
		msg  store.SendRequest
	}{
		{
			meta: store.RoomMeta{ID: "room-payments-api", Name: "payments-api", Dir: "~/Work/payments-api"},
			peer: store.JoinRequest{Name: "claude", Harness: "claude", Model: "opus-4", Role: "webhooks", Replace: true},
			msg:  store.SendRequest{From: "codex", FromHarness: "codex", To: "claude", Kind: store.KindQuestion, Body: "Should Stripe webhook idempotency keys expire after 24h or 72h?"},
		},
		{
			meta: store.RoomMeta{ID: "room-mobile-ios", Name: "mobile-ios", Dir: "~/Work/mobile-ios"},
			peer: store.JoinRequest{Name: "antigravity", Harness: "antigravity", Model: "gemini-pro", Role: "SwiftUI", Replace: true},
			msg:  store.SendRequest{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: store.KindStatus, NoReply: true, Body: "Regenerated Swift DTOs for expires_in countdown."},
		},
		{
			meta: store.RoomMeta{ID: "room-infra-tf", Name: "infra-tf", Dir: "~/Work/infra-tf"},
			peer: store.JoinRequest{Name: "pi", Harness: "pi", Model: "sonnet", Role: "terraform", Replace: true},
			msg:  store.SendRequest{From: "pi", FromHarness: "pi", To: "@all", Kind: store.KindHandoff, Body: "Staging RDS parameter group diff ready for review."},
		},
	}
	for _, r := range extraActive {
		_, _ = st.Join(r.meta, r.peer)
		_, _ = st.Send(r.meta, r.msg)
	}

	idle := []struct {
		meta store.RoomMeta
		body string
	}{
		{store.RoomMeta{ID: "room-analytics-etl", Name: "analytics-etl", Dir: "~/Work/analytics-etl"}, "Partition pruning benchmark +3.2x."},
		{store.RoomMeta{ID: "room-docs-portal", Name: "docs-portal", Dir: "~/Work/docs-portal"}, "Published v2 API migration guide."},
		{store.RoomMeta{ID: "room-sdk-go", Name: "sdk-go", Dir: "~/Work/sdk-go"}, "Context cancellation tests green."},
		{store.RoomMeta{ID: "room-edge-proxy", Name: "edge-proxy", Dir: "~/Work/edge-proxy"}, "Rate limiter sliding window verified."},
	}
	for _, r := range idle {
		_, _ = st.Send(r.meta, store.SendRequest{From: "claude", FromHarness: "claude", To: "@all", Kind: store.KindDone, NoReply: true, Body: r.body})
		_, _ = st.Leave(r.meta, "claude")
	}

	script := []store.SendRequest{
		{From: "claude", FromHarness: "claude", To: "@all", Kind: store.KindStatus, NoReply: true, Body: "Starting auth token rotation refactor across internal/auth."},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: store.KindHandoff, Attachments: []string{"internal/auth/jwt.go"}, Body: "Rotated signing keys to Ed25519 in jwt.go:42-98.\nKey ID header added on every issued token.\nReady for race + expiry tests."},
		{From: "cursor", FromHarness: "cursor", To: "claude", Kind: store.KindQuestion, Body: "Are we keeping expires_at as Unix seconds or ISO-8601 in the shared TS types?"},
		{From: "claude", FromHarness: "claude", To: "cursor", Kind: store.KindAnswer, Body: "Keep Unix seconds plus expires_in for clock-skew-safe countdowns."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: store.KindQuestion, ReplyTo: 5, Body: "Should expired refresh tokens return 401 or 403 for legacy mobile clients?"},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: store.KindAnswer, ReplyTo: 6, Body: "Return 401 with code=TOKEN_EXPIRED; legacy clients only retry on 401."},
		{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: store.KindStatus, NoReply: true, Body: "Wired session expiry banner + phosphor pulse state in src/components/AuthGate.tsx."},
		{From: "cursor", FromHarness: "cursor", To: "antigravity", Kind: store.KindHandoff, NoReply: true, Attachments: []string{"src/types/session.ts"}, Body: "Updated SessionDTO with expires_in: number in session.ts:14."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: store.KindDone, ReplyTo: 7, NoReply: true, Attachments: []string{"internal/auth/jwt_test.go"}, Body: "All 28 auth tests pass with -race.\n- Ed25519 sign/verify\n- 30s refresh grace window\n- Concurrent rotation under 32 goroutines\n- Legacy 401 contract\n- Clock skew handling\nZero regressions."},
		{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: store.KindDone, NoReply: true, Body: "UI countdown synced and verified across desktop + mobile viewports."},
	}

	i := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1700*time.Millisecond + time.Duration(rand.Intn(900))*time.Millisecond):
			req := script[i%len(script)]
			_, _ = st.Send(room, req)
			i++
		}
	}
}
