package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/store"
)

func (m Model) View() string {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 110
	}
	if h <= 0 {
		h = 32
	}

	banner := m.renderHeader(w)
	footer := m.renderFooter(w)

	bodyH := h - lipgloss.Height(banner) - lipgloss.Height(footer)
	if bodyH < 8 {
		bodyH = 8
	}

	var body string
	if w >= 86 {
		leftW := w * 30 / 100
		if leftW < 28 {
			leftW = 28
		}
		if leftW > 38 {
			leftW = 38
		}
		rightW := w - leftW - 1
		left := m.renderSidebar(leftW, bodyH)
		right := m.renderFeed(rightW, bodyH)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	} else {
		body = m.renderFeed(w, bodyH)
	}

	screen := lipgloss.JoinVertical(lipgloss.Left, banner, body, footer)
	if m.inspecting {
		return m.renderInspectorOverlay(w, h)
	}
	return screen
}

func (m Model) renderHeader(w int) string {
	banner := RenderSignalBanner(w, 3, m.phase, m.pulses)

	roomLabel := "NO ROOM"
	if m.activeRoom.Name != "" {
		roomLabel = strings.ToUpper(m.activeRoom.Name)
	}
	demoTag := ""
	if m.demoMode {
		demoTag = "  " + lipgloss.NewStyle().
			Background(HexAmber).
			Foreground(HexObsidian).
			Bold(true).
			Padding(0, 1).
			Render("DEMO")
	}

	title := lipgloss.NewStyle().
		Foreground(HexBright).
		Bold(true).
		Render("▓▒░ RELAY // "+roomLabel) + demoTag

	rightStats := lipgloss.NewStyle().
		Foreground(HexCodex).
		Bold(true).
		Render(fmt.Sprintf("%d PEERS  ·  #%d EVENTS  ·  %s", len(m.peers), m.lastSeenSeq, filterLabels[m.filterMode]))

	gap := w - lipgloss.Width(title) - lipgloss.Width(rightStats)
	if gap < 1 {
		gap = 1
	}
	infoLine := lipgloss.NewStyle().
		Background(HexSurface).
		Width(w).
		Render(title + strings.Repeat(" ", gap) + rightStats)

	tabs := ""
	if len(m.rooms) > 1 {
		var parts []string
		for i, r := range m.rooms {
			if i >= 6 {
				break
			}
			label := fmt.Sprintf(" %s (%d) ", r.Meta.Name, r.ActivePeers)
			if i == m.activeIdx {
				parts = append(parts, lipgloss.NewStyle().
					Background(HexBorderAct).
					Foreground(HexObsidian).
					Bold(true).
					Render(label))
			} else {
				parts = append(parts, lipgloss.NewStyle().
					Background(HexSurface).
					Foreground(HexMuted).
					Render(label))
			}
		}
		tabs = lipgloss.NewStyle().
			Background(HexObsidian).
			Width(w).
			Render(strings.Join(parts, " ")) + "\n"
	}

	rule := RenderDitherRule(w, ColEmeraldMid)
	return banner + "\n" + infoLine + "\n" + tabs + rule
}

func (m Model) renderSidebar(w, h int) string {
	innerW := w - 4
	if innerW < 10 {
		innerW = 10
	}

	panelStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderDim).
		Background(HexObsidian).
		Width(w - 2).
		Padding(0, 1)

	peersHeader := lipgloss.NewStyle().
		Foreground(HexCodex).
		Bold(true).
		Render(fmt.Sprintf("◉ ACTIVE PEERS (%d)", len(m.peers)))

	var peerLines []string
	peerLines = append(peerLines, peersHeader, RenderDitherRule(innerW, ColBorderDim))
	if len(m.peers) == 0 {
		peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).Render("  awaiting agents..."))
	} else {
		maxPeers := max(2, h-15)
		for i, p := range m.peers {
			if i >= maxPeers {
				peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("  +%d more", len(m.peers)-i)))
				break
			}
			hc := harnessHex(p.Harness)
			dot := "●"
			statusTxt := "ACTIVE"
			dotCol := HexCodex
			if p.Status == store.StatusWaiting {
				if int(m.phase*2)%2 == 0 {
					dot = "◉"
				} else {
					dot = "◎"
				}
				statusTxt = "WAIT"
				dotCol = HexAmber
			} else if p.Status == store.StatusIdle {
				dot = "◌"
				statusTxt = "IDLE"
				dotCol = HexMuted
			}

			badge := lipgloss.NewStyle().
				Foreground(HexObsidian).
				Background(hc).
				Bold(true).
				Render(" " + strings.ToUpper(harnessShort(p.Harness)) + " ")

			name := lipgloss.NewStyle().Foreground(HexBright).Bold(true).Render(truncate(p.ID, innerW-15))
			stTag := lipgloss.NewStyle().Foreground(dotCol).Render(dot + " " + statusTxt)
			peerLines = append(peerLines, fmt.Sprintf("%s %s %s", badge, name, stTag))

			metaParts := []string{}
			if p.Model != "" {
				metaParts = append(metaParts, p.Model)
			}
			if p.Role != "" {
				metaParts = append(metaParts, p.Role)
			}
			if len(metaParts) > 0 {
				peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Render("  "+truncate(strings.Join(metaParts, " · "), innerW-2)))
			}
			peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Render("  seen "+relTime(p.LastSeen)))
		}
	}

	waveW := innerW
	if waveW < 8 {
		waveW = 8
	}
	wave := RenderBrailleWave(m.activityHist, waveW, 3, m.phase)

	counts := map[string]int{}
	total := 0
	for _, ev := range m.events {
		if ev.Type != store.EventTypeMsg {
			continue
		}
		counts[ev.FromHarness]++
		total++
	}

	teleLines := []string{
		lipgloss.NewStyle().Foreground(HexAmber).Bold(true).Render("∿ SIGNAL TELEMETRY"),
		RenderDitherRule(innerW, ColBorderDim),
		wave,
		"",
	}
	barW := max(6, innerW-12)
	seenHarnesses := map[string]bool{}
	for _, p := range m.peers {
		if p.Harness != "" {
			seenHarnesses[p.Harness] = true
		}
	}
	for hr := range counts {
		if hr != "" {
			seenHarnesses[hr] = true
		}
	}
	var barHarnesses []string
	if len(seenHarnesses) == 0 {
		barHarnesses = []string{"claude", "codex", "antigravity", "human"}
	} else {
		for hr := range seenHarnesses {
			barHarnesses = append(barHarnesses, hr)
		}
		sort.Slice(barHarnesses, func(i, j int) bool {
			ci, cj := counts[barHarnesses[i]], counts[barHarnesses[j]]
			if ci != cj {
				return ci > cj
			}
			return barHarnesses[i] < barHarnesses[j]
		})
		if len(barHarnesses) > 6 {
			barHarnesses = barHarnesses[:6]
		}
	}
	for _, hr := range barHarnesses {
		c := counts[hr]
		frac := 0.0
		if total > 0 {
			frac = float64(c) / float64(total)
		}
		lbl := lipgloss.NewStyle().Foreground(harnessHex(hr)).Bold(true).Render(fmt.Sprintf("%-3s", strings.ToUpper(harnessShort(hr))))
		cnt := lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf(" %3d", c))
		teleLines = append(teleLines, lbl+" "+RenderDitherBar(barW, frac, harnessRGB(hr))+cnt)
	}

	teleBox := panelStyle.Render(strings.Join(teleLines, "\n"))
	teleH := lipgloss.Height(teleBox)
	peerTargetH := h - teleH
	if peerTargetH < 6 {
		peerTargetH = 6
	}
	peerBox := panelStyle.Height(peerTargetH - 2).Render(strings.Join(peerLines, "\n"))
	return lipgloss.JoinVertical(lipgloss.Left, peerBox, teleBox)
}

func (m Model) renderFeed(w, h int) string {
	innerW := w - 4
	if innerW < 20 {
		innerW = 20
	}

	filtered := m.filteredEvents()
	header := lipgloss.NewStyle().
		Foreground(HexCodex).
		Bold(true).
		Render(fmt.Sprintf("▸ SIGNAL LOG (%d)", len(filtered)))

	listH := h - 4
	if listH < 3 {
		listH = 3
	}

	var rows []string
	rows = append(rows, header, RenderDitherRule(innerW, ColBorderDim))

	if len(filtered) == 0 {
		rows = append(rows, "")
		rows = append(rows, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).Render("  No events yet. Press 'i' to send a message as @human, or wait for agents to join."))
		rows = append(rows, lipgloss.NewStyle().Foreground(HexMuted).Render("  Example: relay join --dir . --name claude --harness claude --model opus"))
	} else {
		start := 0
		maxItems := max(1, listH/2)
		if m.selected >= maxItems {
			start = m.selected - maxItems + 1
		}
		if start > len(filtered)-1 {
			start = max(0, len(filtered)-1)
		}

		usedLines := 0
		for i := start; i < len(filtered) && usedLines < listH; i++ {
			ev := filtered[i]
			isSel := i == m.selected
			block := m.renderEventRow(ev, innerW, isSel)
			blockH := lipgloss.Height(block)
			if usedLines+blockH > listH && usedLines > 0 {
				break
			}
			rows = append(rows, block)
			usedLines += blockH
		}
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderAct).
		Background(HexObsidian).
		Width(w - 2).
		Height(h - 2).
		Padding(0, 1).
		Render(strings.Join(rows, "\n"))
}

func (m Model) renderEventRow(ev store.Event, w int, selected bool) string {
	ts := ev.Timestamp.Local().Format("15:04:05")
	seq := fmt.Sprintf("#%03d", ev.Seq)

	if ev.Type == store.EventTypePeerJoined || ev.Type == store.EventTypePeerLeft {
		glyph := "▲"
		col := HexCodex
		if ev.Type == store.EventTypePeerLeft {
			glyph = "▽"
			col = HexMuted
		}
		line := fmt.Sprintf("%s %s %s",
			lipgloss.NewStyle().Foreground(HexMuted).Render(seq+" "+ts),
			lipgloss.NewStyle().Foreground(col).Bold(true).Render(glyph),
			lipgloss.NewStyle().Foreground(harnessHex(ev.FromHarness)).Render(truncate(ev.Body, w-20)),
		)
		if selected {
			return lipgloss.NewStyle().Background(HexSurface).Width(w).Render(line)
		}
		return line
	}

	fromCol := harnessHex(ev.FromHarness)
	headerParts := []string{
		lipgloss.NewStyle().Foreground(HexMuted).Render(seq + " " + ts),
		lipgloss.NewStyle().Foreground(fromCol).Bold(true).Render(ev.From),
		lipgloss.NewStyle().Foreground(HexMuted).Render("→"),
		lipgloss.NewStyle().Foreground(HexBright).Bold(ev.To == "@all").Render(ev.To),
	}

	if ev.Kind != "" && ev.Kind != store.KindMsg {
		pillCol := HexBorderDim
		pillFG := HexBright
		switch ev.Kind {
		case store.KindHandoff:
			pillCol = HexAmber
			pillFG = HexObsidian
		case store.KindQuestion:
			pillCol = HexCyan
			pillFG = HexObsidian
		case store.KindAnswer:
			pillCol = HexCodex
			pillFG = HexObsidian
		case store.KindDone:
			pillCol = HexCodex
			pillFG = HexObsidian
		}
		headerParts = append(headerParts, lipgloss.NewStyle().
			Background(pillCol).
			Foreground(pillFG).
			Bold(true).
			Render(" "+strings.ToUpper(ev.Kind)+" "))
	}
	if ev.NoReply {
		headerParts = append(headerParts, lipgloss.NewStyle().Foreground(HexMuted).Render("[no-reply]"))
	}
	if ev.ReplyTo > 0 {
		headerParts = append(headerParts, lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("↳#%d", ev.ReplyTo)))
	}

	prefix := "  "
	bg := HexObsidian
	if selected {
		prefix = lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render("▌ ")
		bg = HexSurface
	}

	bodyText := strings.ReplaceAll(ev.Body, "\n", " ")
	bodyLine := lipgloss.NewStyle().Foreground(HexBright).Render(truncate(bodyText, w-4))
	lines := []string{
		prefix + strings.Join(headerParts, " "),
		prefix + "  " + bodyLine,
	}
	if len(ev.Attachments) > 0 {
		chips := make([]string, 0, len(ev.Attachments))
		for _, a := range ev.Attachments {
			chips = append(chips, "📎 "+a)
		}
		lines = append(lines, prefix+"  "+lipgloss.NewStyle().Foreground(HexAmber).Render(truncate(strings.Join(chips, "  "), w-4)))
	}

	block := strings.Join(lines, "\n")
	if selected {
		return lipgloss.NewStyle().Background(bg).Width(w).Render(block)
	}
	return block
}

func (m Model) renderFooter(w int) string {
	var composer string
	if m.composing {
		composer = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(HexBorderAct).
			Background(HexSurface).
			Width(w).
			Foreground(HexBright).
			Render(m.input.View())
	} else {
		status := ""
		if m.statusMsg != "" {
			col := HexCodex
			if m.statusErr {
				col = HexDanger
			}
			status = lipgloss.NewStyle().Foreground(col).Render("  │ " + m.statusMsg)
		}
		hints := lipgloss.NewStyle().Foreground(HexMuted).Render(
			"i compose · tab room · ↑↓/jk scroll · G live · f filter · enter inspect · p pulse · q quit",
		)
		composer = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(HexBorderDim).
			Background(HexSurface).
			Width(w).
			Padding(0, 1).
			Render(hints + status)
	}
	return composer
}

func (m Model) renderInspectorOverlay(w, h int) string {
	filtered := m.filteredEvents()
	if m.selected < 0 || m.selected >= len(filtered) {
		return ""
	}
	ev := filtered[m.selected]
	boxW := min(84, w-6)
	if boxW < 30 {
		boxW = 30
	}

	lines := []string{
		lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render(fmt.Sprintf("EVENT #%d  ·  %s  ·  %s", ev.Seq, ev.Type, ev.Timestamp.Local().Format(time.RFC3339))),
		RenderDitherRule(boxW-6, ColPhosphor),
		fmt.Sprintf("%s  %s → %s",
			lipgloss.NewStyle().Foreground(HexMuted).Render("ROUTE:"),
			lipgloss.NewStyle().Foreground(harnessHex(ev.FromHarness)).Bold(true).Render(fmt.Sprintf("%s (%s)", ev.From, ev.FromHarness)),
			lipgloss.NewStyle().Foreground(HexBright).Render(ev.To)),
	}
	if ev.Kind != "" {
		lines = append(lines, fmt.Sprintf("%s   %s  no_reply=%v  reply_to=%d",
			lipgloss.NewStyle().Foreground(HexMuted).Render("KIND:"),
			lipgloss.NewStyle().Foreground(HexAmber).Bold(true).Render(ev.Kind),
			ev.NoReply,
			ev.ReplyTo))
	}
	if len(ev.Attachments) > 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexAmber).Render("ATTACH: "+strings.Join(ev.Attachments, ", ")))
	}
	if len(ev.Meta) > 0 {
		var kv []string
		for k, v := range ev.Meta {
			kv = append(kv, k+"="+v)
		}
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).Render("META:   "+strings.Join(kv, "  ")))
	}
	lines = append(lines, "", lipgloss.NewStyle().Foreground(HexBright).Width(boxW-6).Render(ev.Body), "", lipgloss.NewStyle().Foreground(HexMuted).Render("esc / enter / q to close"))

	box := lipgloss.NewStyle().
		Border(lipgloss.DoubleBorder()).
		BorderForeground(HexBorderAct).
		Background(HexSurface).
		Width(boxW).
		Padding(1, 2).
		Render(strings.Join(lines, "\n"))

	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box,
		lipgloss.WithWhitespaceBackground(HexObsidian))
}

func truncate(s string, maxLen int) string {
	if maxLen <= 3 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	if d < 2*time.Second {
		return "now"
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh ago", int(d.Hours()))
}
