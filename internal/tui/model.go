package tui

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/store"
)

type tickMsg time.Time
type refreshMsg struct {
	rooms  []store.RoomSummary
	peers  []store.Peer
	events []store.Event
	err    error
}
type sendDoneMsg struct {
	ev  store.Event
	err error
}

type Config struct {
	Store       *store.Store
	InitialRoom store.RoomMeta
	DemoMode    bool
	HasTarget   bool
}

type Model struct {
	store     *store.Store
	demoMode  bool
	hasTarget bool

	rooms        []store.RoomSummary
	activeIdx    int
	activeRoom   store.RoomMeta
	peers        []store.Peer
	events       []store.Event
	lastSeenSeq  int64
	activityHist []float64

	width      int
	height     int
	phase      float64
	pulses     []SignalPulse
	selected   int
	autoFollow bool
	scrollOff  int
	filterMode    int
	inspecting    bool
	inspectScroll int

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

	ctx, cancel := context.WithCancel(context.Background())

	m := Model{
		store:        cfg.Store,
		demoMode:     cfg.DemoMode,
		hasTarget:    cfg.HasTarget,
		activeRoom:   cfg.InitialRoom,
		activityHist: make([]float64, 28),
		autoFollow:   true,
		input:        ti,
		ctx:          ctx,
		cancel:       cancel,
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
		animTickCmd(),
		pollTickCmd(),
	}
	if m.demoMode {
		go runDemoTraffic(m.ctx, m.store, m.activeRoom)
	}
	return tea.Batch(cmds...)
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

type refreshTriggerMsg time.Time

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
		return refreshMsg{
			rooms:  rooms,
			peers:  peers,
			events: evs,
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

		prevSeq := m.lastSeenSeq
		m.events = msg.events
		if len(m.events) > 0 {
			newest := m.events[len(m.events)-1]
			if prevSeq > 0 && newest.Seq > prevSeq {
				for _, ev := range m.events {
					if ev.Seq > prevSeq {
						m.spawnPulseForEvent(ev)
						m.bumpActivity(ev)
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
		return m, nil

	case sendDoneMsg:
		if msg.err != nil {
			m.statusMsg = "send failed: " + msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.statusMsg = fmt.Sprintf("sent #%d → %s", msg.ev.Seq, msg.ev.To)
		m.statusErr = false
		m.spawnPulseForEvent(msg.ev)
		return m, m.refreshCmd()

	case tea.MouseMsg:
		if m.composing {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.moveSelection(-3)
		case tea.MouseButtonWheelDown:
			m.moveSelection(3)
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

		switch msg.String() {
		case "q", "ctrl+c":
			m.cancel()
			return m, tea.Quit
		case "esc":
			if m.inspecting {
				m.inspecting = false
				m.inspectScroll = 0
				return m, nil
			}
		case "i", "/":
			if m.activeRoom.ID == "" {
				m.statusMsg = "no active room"
				m.statusErr = true
				return m, nil
			}
			m.composing = true
			m.input.Focus()
			return m, textinput.Blink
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
			filtered := m.filteredEvents()
			m.selected = max(0, len(filtered)-1)
			m.autoFollow = true
			m.inspectScroll = 0
			m.statusMsg = "filter: " + filterLabels[m.filterMode]
			m.statusErr = false
		case "p":
			m.pulses = append(m.pulses, SignalPulse{
				OriginX:   0.15 + rand.Float64()*0.70,
				Age:       0,
				Intensity: 1.0,
				Color:     ColPhosphor,
			})
			m.bumpActivity(store.Event{Type: store.EventTypeMsg})
		case "up", "k":
			m.moveSelection(-1)
		case "down", "j":
			m.moveSelection(1)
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
		case "enter":
			if len(m.filteredEvents()) > 0 {
				m.inspecting = !m.inspecting
				m.inspectScroll = 0
			}
		}
	}
	return m, nil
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
}

func (m *Model) switchRoom(room store.RoomMeta) {
	m.activeRoom = room
	m.lastSeenSeq = 0
	m.events = nil
	m.peers = nil
	m.selected = 0
	m.autoFollow = true
	m.scrollOff = 0
	m.inspectScroll = 0
	m.pulses = append(m.pulses, SignalPulse{
		OriginX:   0.5,
		Age:       0,
		Intensity: 0.9,
		Color:     ColAmber,
	})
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
	switch m.filterMode {
	case 1:
		var out []store.Event
		for _, ev := range m.events {
			if ev.Type == store.EventTypeMsg {
				out = append(out, ev)
			}
		}
		return out
	case 2:
		var out []store.Event
		for _, ev := range m.events {
			if ev.Kind == store.KindQuestion || ev.Kind == store.KindHandoff || ev.Kind == store.KindDone {
				out = append(out, ev)
			}
		}
		return out
	default:
		return m.events
	}
}

func Run(cfg Config) error {
	m := New(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	m.cancel()
	return err
}

func runDemoTraffic(ctx context.Context, st *store.Store, room store.RoomMeta) {
	_, _ = st.Join(room, store.JoinRequest{Name: "claude", Harness: "claude", Model: "opus-4", Role: "backend & API", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "codex", Harness: "codex", Model: "gpt-5-codex", Role: "tests & perf", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "antigravity", Harness: "antigravity", Model: "gemini-pro", Role: "UI & TUI", Replace: true})
	_, _ = st.Join(room, store.JoinRequest{Name: "cursor", Harness: "cursor", Model: "sonnet-4", Role: "frontend & types", Replace: true})

	script := []store.SendRequest{
		{From: "claude", FromHarness: "claude", To: "@all", Kind: store.KindStatus, NoReply: true, Body: "Starting auth token rotation refactor across internal/auth."},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: store.KindHandoff, Attachments: []string{"internal/auth/jwt.go"}, Body: "Rotated signing keys to Ed25519 in jwt.go:42-98. Ready for race + expiry tests."},
		{From: "cursor", FromHarness: "cursor", To: "claude", Kind: store.KindQuestion, Body: "Are we keeping expires_at as Unix seconds or ISO-8601 in the shared TS types?"},
		{From: "claude", FromHarness: "claude", To: "cursor", Kind: store.KindAnswer, Body: "Keep Unix seconds plus expires_in for clock-skew-safe countdowns."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: store.KindQuestion, ReplyTo: 5, Body: "Should expired refresh tokens return 401 or 403 for legacy mobile clients?"},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: store.KindAnswer, ReplyTo: 6, Body: "Return 401 with code=TOKEN_EXPIRED; legacy clients only retry on 401."},
		{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: store.KindStatus, NoReply: true, Body: "Wired session expiry banner + phosphor pulse state in src/components/AuthGate.tsx."},
		{From: "cursor", FromHarness: "cursor", To: "antigravity", Kind: store.KindHandoff, NoReply: true, Attachments: []string{"src/types/session.ts"}, Body: "Updated SessionDTO with expires_in: number in session.ts:14."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: store.KindDone, ReplyTo: 7, NoReply: true, Attachments: []string{"internal/auth/jwt_test.go"}, Body: "All 28 auth tests pass with -race. Zero regressions."},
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
