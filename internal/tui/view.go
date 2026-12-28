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

	prefix := m.pendingAlertSeq

	banner := m.renderHeader(w)
	footer := m.renderFooter(w)
	bodyH := max(6, h-lipgloss.Height(banner)-lipgloss.Height(footer))

	drawerOpen := (m.inspecting && len(m.filteredEvents()) > 0) || m.contextOpen
	renderDrawer := func(dw, dh int) string {
		if m.contextOpen {
			return m.renderContextDrawer(dw, dh)
		}
		return m.renderInspector(dw, dh)
	}

	var body string
	if m.viewMode == viewSettings {
		body = m.renderSettings(w, bodyH)
	} else if m.viewMode == viewDashboard {
		body = m.renderDashboard(w, bodyH)
	} else if drawerOpen {
		switch {
		case w >= 116:
			leftW := clampInt(w*24/100, 26, 32)
			inspW := clampInt(w*34/100, 36, 48)
			feedW := w - leftW - inspW - 2
			left := m.renderSidebar(leftW, bodyH)
			feed := m.renderFeed(feedW, bodyH)
			drawer := renderDrawer(inspW, bodyH)
			body = lipgloss.JoinHorizontal(lipgloss.Top, left, " ", feed, " ", drawer)
		case w >= 86:
			inspW := clampInt(w*44/100, 34, 48)
			feedW := w - inspW - 1
			feed := m.renderFeed(feedW, bodyH)
			drawer := renderDrawer(inspW, bodyH)
			body = lipgloss.JoinHorizontal(lipgloss.Top, feed, " ", drawer)
		default:
			feedH := max(5, bodyH*45/100)
			inspH := max(5, bodyH-feedH)
			feed := m.renderFeed(w, feedH)
			drawer := renderDrawer(w, inspH)
			body = lipgloss.JoinVertical(lipgloss.Left, feed, drawer)
		}
	} else if w >= 86 {
		leftW := clampInt(w*30/100, 28, 38)
		rightW := w - leftW - 1
		left := m.renderSidebar(leftW, bodyH)
		right := m.renderFeed(rightW, bodyH)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	} else {
		body = m.renderFeed(w, bodyH)
	}

	screen := lipgloss.JoinVertical(lipgloss.Left, banner, body, footer)
	if lines := strings.Split(screen, "\n"); len(lines) > h {
		screen = strings.Join(lines[:h], "\n")
	}
	if m.pickerOpen {
		return prefix + m.renderRoomPicker(w, h)
	}
	if m.memOnboardOpen {
		return prefix + m.renderMemoryOnboardingModal(w, h)
	}
	return prefix + screen
}

func (m Model) renderHeader(w int) string {
	banner := RenderSignalBanner(w, 3, m.phase, m.pulses)

	roomLabel := "NO ROOM"
	if m.activeRoom.Name != "" {
		roomLabel = strings.ToUpper(m.activeRoom.Name)
	}
	demoTag := ""
	if m.demoMode {
		demoTag = " " + lipgloss.NewStyle().
			Background(HexAmber).
			Foreground(HexObsidian).
			Bold(true).
			Padding(0, 1).
			Render("DEMO")
	}
	rexTag := ""
	if m.rexEnabled {
		rexTag = " " + lipgloss.NewStyle().
			Background(HexSurface).
			Foreground(HexCodex).
			Bold(true).
			Padding(0, 1).
			Render("REX")
	}

	roomPill := lipgloss.NewStyle().
		Background(HexSelectBG).
		Foreground(HexBright).
		Bold(true).
		Padding(0, 1).
		Render(roomLabel + " ⌄r")

	dirHint := ""
	if m.activeRoom.Dir != "" && w >= 100 {
		dirHint = " " + lipgloss.NewStyle().Foreground(HexDim).Render(truncate(m.activeRoom.Dir, 28))
	}

	title := lipgloss.NewStyle().Foreground(HexBright).Bold(true).Render("▓▒░ RELAY // ") + roomPill + demoTag + rexTag + dirHint

	active, _ := m.splitRooms()
	dashStyle := lipgloss.NewStyle().Foreground(HexMuted)
	if m.viewMode == viewDashboard {
		dashStyle = lipgloss.NewStyle().Foreground(HexAmber).Bold(true)
	}
	dashTag := dashStyle.Render(fmt.Sprintf("▦ %d/%d ROOMS (D)", len(active), len(m.rooms)))
	setStyle := lipgloss.NewStyle().Foreground(HexMuted)
	if m.viewMode == viewSettings {
		setStyle = lipgloss.NewStyle().Foreground(HexAmber).Bold(true)
	}
	setTag := setStyle.Render(" · ⚙ (S)")
	stats := lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render(
		fmt.Sprintf(" · %d PEERS · #%d", len(m.peers), m.lastSeenSeq),
	)
	rightStats := dashTag + setTag + stats

	gap := w - lipgloss.Width(title) - lipgloss.Width(rightStats)
	if gap < 1 {
		gap = 1
	}
	infoLine := lipgloss.NewStyle().
		Background(HexSurface).
		Width(w).
		MaxWidth(w).
		Render(title + strings.Repeat(" ", gap) + rightStats)

	rule := RenderDitherRule(w, ColEmeraldMid)
	return banner + "\n" + infoLine + "\n" + rule
}

func peerCardLineCount(p store.Peer) int {
	lines := 2
	if p.Model != "" || p.Role != "" {
		lines = 3
	}
	return lines
}

func (m Model) renderSidebar(w, h int) string {
	innerW := max(10, w-4)

	panelStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderDim).
		Background(HexObsidian).
		Width(w - 2).
		Padding(0, 1)

	peersHeaderLeft := lipgloss.NewStyle().
		Foreground(HexCodex).
		Bold(true).
		Render(fmt.Sprintf("◉ PEERS (%d)", len(m.peers)))
	peersHeaderRight := lipgloss.NewStyle().Foreground(HexMuted).Render("1-9·0 all")
	hgap := innerW - lipgloss.Width(peersHeaderLeft) - lipgloss.Width(peersHeaderRight)
	if hgap < 1 {
		hgap = 1
	}
	peersHeader := lipgloss.NewStyle().MaxWidth(innerW).Render(peersHeaderLeft + strings.Repeat(" ", hgap) + peersHeaderRight)

	waveW := max(8, innerW)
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
		lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render("∿ TELEMETRY"),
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
		if len(barHarnesses) > 5 {
			barHarnesses = barHarnesses[:5]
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

	teleMaxH := max(4, h-4)
	teleBox := panelStyle.MaxHeight(teleMaxH).Render(strings.Join(teleLines, "\n"))
	peerTargetH := max(4, h-lipgloss.Height(teleBox))
	peerInnerH := max(1, peerTargetH-2)

	hasFilter := len(m.selectedPeers) > 0
	peerLines := []string{peersHeader, RenderDitherRule(innerW, ColBorderDim)}
	if len(m.peers) == 0 {
		peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(innerW).Render("  awaiting agents..."))
	} else {
		used := len(peerLines)
		for i, p := range m.peers {
			isSelected := m.selectedPeers[p.ID]
			isDim := hasFilter && !isSelected

			keyLabel := ""
			if i < 9 {
				if isSelected {
					keyLabel = lipgloss.NewStyle().Background(HexCodex).Foreground(HexObsidian).Bold(true).Render(fmt.Sprintf("%d", i+1))
				} else {
					keyLabel = lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("%d", i+1))
				}
			} else {
				keyLabel = " "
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
			} else if p.Status == store.StatusPinged {
				dot = "◈"
				statusTxt = "PING?"
				dotCol = HexAmber
			} else if p.Status == store.StatusIdle {
				dot = "◌"
				statusTxt = "IDLE"
				dotCol = HexMuted
			}

			badgeStyle := lipgloss.NewStyle().Foreground(HexObsidian).Background(hc).Bold(true)
			nameStyle := lipgloss.NewStyle().Foreground(HexBright).Bold(true)
			stStyle := lipgloss.NewStyle().Foreground(dotCol)
			metaStyle := lipgloss.NewStyle().Foreground(HexMuted)
			if isDim {
				badgeStyle = lipgloss.NewStyle().Foreground(HexObsidian).Background(HexDim)
				nameStyle = lipgloss.NewStyle().Foreground(HexDim)
				stStyle = lipgloss.NewStyle().Foreground(HexDim)
				metaStyle = lipgloss.NewStyle().Foreground(HexDim)
			}

			claimCount := 0
			for _, cl := range m.claims {
				if cl.Owner == p.ID {
					claimCount++
				}
			}
			badge := badgeStyle.Render(" " + strings.ToUpper(harnessShort(p.Harness)) + " ")
			name := nameStyle.Render(truncate(p.ID, max(4, innerW-18)))
			claimTag := ""
			if claimCount > 0 {
				claimTag = " " + lipgloss.NewStyle().Foreground(HexAmber).Render(fmt.Sprintf("🔒%d", claimCount))
			}
			rexMark := ""
			if p.RexBlock != "" {
				rexMark = " " + lipgloss.NewStyle().Foreground(HexCodex).Render("◫")
			}
			stTag := stStyle.Render(dot + " " + statusTxt)
			top := fmt.Sprintf("%s %s %s%s%s %s", keyLabel, badge, name, claimTag, rexMark, stTag)
			card := []string{top}

			metaParts := []string{}
			if p.Model != "" {
				metaParts = append(metaParts, p.Model)
			}
			if p.Role != "" {
				metaParts = append(metaParts, p.Role)
			}
			if len(metaParts) > 0 {
				card = append(card, metaStyle.Render("  "+truncate(strings.Join(metaParts, " · "), innerW-2)))
			}
			card = append(card, metaStyle.Render("  seen "+relTime(p.LastSeen)))

			if isSelected {
				for ci, cl := range card {
					pad := innerW - lipgloss.Width(cl) - 1
					if pad < 0 {
						pad = 0
					}
					card[ci] = lipgloss.NewStyle().Background(HexSelectBG).Foreground(HexCodex).Bold(true).Render("┃") +
						lipgloss.NewStyle().Background(HexSelectBG).MaxWidth(innerW-1).Render(cl) +
						lipgloss.NewStyle().Background(HexSelectBG).Render(strings.Repeat(" ", pad))
				}
			} else {
				for ci, cl := range card {
					card[ci] = lipgloss.NewStyle().MaxWidth(innerW).Render(cl)
				}
			}

			remaining := len(m.peers) - i
			reserve := 0
			if remaining > 1 {
				reserve = 1
			}
			if used+len(card)+reserve > peerInnerH {
				if used < peerInnerH {
					peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render(fmt.Sprintf("  +%d more", remaining)))
				}
				break
			}
			peerLines = append(peerLines, card...)
			used += len(card)
		}
	}
	if len(peerLines) > peerInnerH {
		peerLines = peerLines[:peerInnerH]
	}

	peerBox := panelStyle.Height(peerInnerH).MaxHeight(peerTargetH).Render(strings.Join(peerLines, "\n"))
	return lipgloss.NewStyle().MaxHeight(h).Render(lipgloss.JoinVertical(lipgloss.Left, peerBox, teleBox))
}

func (m Model) renderFeed(w, h int) string {
	innerW := max(12, w-4)
	contentW := max(10, innerW-2)

	filtered := m.filteredEvents()
	styleTag := "SPLIT"
	if m.logStyle == logStyleGrouped {
		styleTag = "GROUP"
	}
	posTag := "LIVE"
	if !m.autoFollow && len(filtered) > 0 {
		posTag = fmt.Sprintf("%d/%d", m.selected+1, len(filtered))
	}

	leftHead := lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render(fmt.Sprintf("▸ SIGNAL LOG (%d)", len(filtered))) +
		" " + lipgloss.NewStyle().Foreground(HexDim).Render("["+styleTag+"]")

	if len(m.selectedPeers) > 0 {
		var chips []string
		ids := make([]string, 0, len(m.selectedPeers))
		for id := range m.selectedPeers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			hr := "agent"
			for _, p := range m.peers {
				if p.ID == id {
					hr = p.Harness
					break
				}
			}
			chips = append(chips, lipgloss.NewStyle().Foreground(harnessHex(hr)).Bold(true).Render(id+"×"))
		}
		leftHead += " " + strings.Join(chips, " ") + " " + lipgloss.NewStyle().Foreground(HexMuted).Render("(0)")
	}
	if m.searchQuery != "" {
		leftHead += " " + lipgloss.NewStyle().Background(HexSelectBG).Foreground(HexAmber).Bold(true).Render(" ⌕ "+truncate(m.searchQuery, 16)+" ")
	}
	if len(m.pins) > 0 || len(m.claims) > 0 {
		leftHead += " " + lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("📌%d 🔒%d(c)", len(m.pins), len(m.claims)))
	}

	posStyle := lipgloss.NewStyle().Foreground(HexMuted)
	if m.autoFollow {
		posStyle = lipgloss.NewStyle().Foreground(HexCodex).Bold(true)
	}
	rightHead := posStyle.Render(posTag)
	gap := innerW - lipgloss.Width(leftHead) - lipgloss.Width(rightHead)
	if gap < 1 {
		gap = 1
	}
	header := lipgloss.NewStyle().MaxWidth(innerW).Render(truncateANSI(leftHead, max(10, innerW-lipgloss.Width(rightHead)-1)) + strings.Repeat(" ", gap) + rightHead)

	innerH := max(1, h-2)
	listH := max(1, innerH-2)

	var bodyRows []string
	var start, end int

	if len(filtered) == 0 {
		msg := "  No events yet. Press 'i' to send a message as @human, or wait for agents to join."
		if len(m.selectedPeers) > 0 {
			msg = "  No events match the selected peer filter. Press 0 to clear."
		}
		bodyRows = []string{
			"",
			lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(contentW).Render(msg),
		}
	} else {
		sel := clampInt(m.selected, 0, len(filtered)-1)

		rendered := make(map[int]string)
		renderAt := func(idx int) string {
			if s, ok := rendered[idx]; ok {
				return s
			}
			ev := filtered[idx]
			grouped := false
			if m.logStyle == logStyleGrouped && idx > 0 && ev.Type == store.EventTypeMsg {
				prev := filtered[idx-1]
				if prev.Type == store.EventTypeMsg && prev.From == ev.From {
					grouped = true
				}
			}
			var s string
			if m.logStyle == logStyleGrouped {
				s = m.renderEventGrouped(ev, contentW, idx == sel, m.inspecting, grouped)
			} else {
				s = m.renderEventSplit(ev, contentW, idx == sel, m.inspecting)
			}
			rendered[idx] = s
			return s
		}

		selBlock := renderAt(sel)
		selH := lipgloss.Height(selBlock)
		if selH > listH {
			selLines := strings.Split(selBlock, "\n")
			selBlock = strings.Join(selLines[:listH], "\n")
			rendered[sel] = selBlock
			selH = listH
		}

		start = sel
		end = sel
		used := selH

		if m.autoFollow || sel == len(filtered)-1 {
			for start > 0 {
				prevH := lipgloss.Height(renderAt(start - 1))
				if used+prevH > listH {
					break
				}
				start--
				used += prevH
			}
		} else {
			belowReserve := listH / 4
			aboveLimit := listH - belowReserve
			for start > 0 {
				prevH := lipgloss.Height(renderAt(start - 1))
				if used+prevH > aboveLimit {
					break
				}
				start--
				used += prevH
			}
			for end+1 < len(filtered) {
				nextH := lipgloss.Height(renderAt(end + 1))
				if used+nextH > listH {
					break
				}
				end++
				used += nextH
			}
			for start > 0 {
				prevH := lipgloss.Height(renderAt(start - 1))
				if used+prevH > listH {
					break
				}
				start--
				used += prevH
			}
		}

		var contentLines []string
		for i := start; i <= end; i++ {
			contentLines = append(contentLines, strings.Split(renderAt(i), "\n")...)
		}
		if len(contentLines) > listH {
			contentLines = contentLines[:listH]
		}
		bodyRows = contentLines
	}

	bar := renderScrollbar(listH, len(filtered), start, end)
	padded := make([]string, listH)
	for i := 0; i < listH; i++ {
		line := ""
		if i < len(bodyRows) {
			line = bodyRows[i]
		}
		g := contentW - lipgloss.Width(line)
		if g > 0 {
			line += strings.Repeat(" ", g)
		}
		padded[i] = line + " " + bar[i]
	}

	rows := make([]string, 0, listH+2)
	rows = append(rows, header, RenderDitherRule(innerW, ColBorderDim))
	rows = append(rows, padded...)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderAct).
		Background(HexObsidian).
		Width(w - 2).
		Height(innerH).
		MaxHeight(h).
		Padding(0, 1).
		Render(strings.Join(rows, "\n"))
}

func renderScrollbar(height, total, start, end int) []string {
	out := make([]string, height)
	if height <= 0 {
		return out
	}
	if total <= 0 || end-start+1 >= total {
		for i := 0; i < height; i++ {
			out[i] = " "
		}
		return out
	}
	visible := end - start + 1
	thumbH := max(1, height*visible/total)
	if thumbH > height {
		thumbH = height
	}
	maxStart := max(1, total-visible)
	thumbTop := clampInt((height-thumbH)*start/maxStart, 0, height-thumbH)

	thumbStyle := lipgloss.NewStyle().Foreground(HexCodex)
	trackStyle := lipgloss.NewStyle().Foreground(HexBorderDim)
	for i := 0; i < height; i++ {
		if i >= thumbTop && i < thumbTop+thumbH {
			out[i] = thumbStyle.Render("┃")
		} else {
			out[i] = trackStyle.Render("░")
		}
	}
	return out
}

func renderSysDivider(ev store.Event, w int, selected, inspecting bool) string {
	hm := ev.Timestamp.Local().Format("15:04")
	seq := fmt.Sprintf("#%d", ev.Seq)
	glyph := "▲"
	col := HexCodex
	switch ev.Type {
	case store.EventTypePeerLeft:
		glyph = "▽"
		col = HexMuted
	case store.EventTypePeerPing:
		glyph = "◇"
		col = HexAmber
	case store.EventTypePeerPong:
		glyph = "◆"
		col = HexCodex
	}
	railCol := HexCodex
	if inspecting {
		railCol = HexAmber
	}
	bodyMax := max(8, w-18)
	left := lipgloss.NewStyle().Foreground(HexDim).Render(hm) + " " +
		lipgloss.NewStyle().Foreground(col).Bold(true).Render(glyph) + " " +
		lipgloss.NewStyle().Foreground(harnessHex(ev.FromHarness)).Render(truncate(ev.Body, bodyMax))
	right := lipgloss.NewStyle().Foreground(HexDim).Render(seq)
	ruleLen := w - lipgloss.Width(left) - lipgloss.Width(right) - 4
	if ruleLen < 2 {
		ruleLen = 2
	}
	line := left + " " + lipgloss.NewStyle().Foreground(HexBorderDim).Render(strings.Repeat("┄", ruleLen)) + " " + right
	if selected {
		rail := lipgloss.NewStyle().Background(HexElevatedHot).Foreground(railCol).Bold(true).Render("┃ ")
		restW := max(1, w-2)
		rest := lipgloss.NewStyle().Background(HexElevatedHot).MaxWidth(restW).Render(line)
		pad := restW - lipgloss.Width(rest)
		if pad > 0 {
			rest += lipgloss.NewStyle().Background(HexElevatedHot).Render(strings.Repeat(" ", pad))
		}
		return rail + rest
	}
	return lipgloss.NewStyle().MaxWidth(w).Render("  " + line)
}

func (m Model) renderEventSplit(ev store.Event, w int, selected, inspecting bool) string {
	if ev.Type != store.EventTypeMsg {
		return renderSysDivider(ev, w, selected, inspecting)
	}
	gutterW := 15
	if w < 52 {
		gutterW = 11
	}
	proseW := max(10, w-gutterW-3)
	railCol := HexCodex
	if inspecting {
		railCol = HexAmber
	}
	bg := HexObsidian
	if selected {
		bg = HexElevatedHot
	}

	hm := ev.Timestamp.Local().Format("15:04")
	seqTxt := fmt.Sprintf("#%02d", ev.Seq)
	senderTxt := truncate(ev.From, gutterW-2)
	if selected {
		senderTxt = "▸ " + truncate(ev.From, gutterW-4)
	}
	gLine0 := padLeftStyle(senderTxt, gutterW, lipgloss.NewStyle().Background(bg).Foreground(harnessHex(ev.FromHarness)).Bold(true))

	var seqRendered string
	if selected {
		seqRendered = lipgloss.NewStyle().Background(railCol).Foreground(HexObsidian).Bold(true).Render(seqTxt)
	} else {
		seqRendered = lipgloss.NewStyle().Background(bg).Foreground(HexDim).Render(seqTxt)
	}
	timeRendered := lipgloss.NewStyle().Background(bg).Foreground(HexDim).Render(" " + hm)
	g1Raw := seqRendered + timeRendered
	g1Pad := gutterW - lipgloss.Width(g1Raw)
	if g1Pad < 0 {
		g1Pad = 0
	}
	gLine1 := lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", g1Pad)) + g1Raw
	gBlank := lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", gutterW))

	divChar := " │ "
	divStyle := lipgloss.NewStyle().Background(bg).Foreground(HexBorderDim)
	if selected {
		divChar = " ┃ "
		divStyle = lipgloss.NewStyle().Background(bg).Foreground(railCol).Bold(true)
	}
	div := divStyle.Render(divChar)

	metaParts := []string{
		lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render("→ " + ev.To),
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
		case store.KindAnswer, store.KindDone:
			pillCol = HexCodex
			pillFG = HexObsidian
		}
		metaParts = append(metaParts, lipgloss.NewStyle().Background(pillCol).Foreground(pillFG).Bold(true).Render(" "+strings.ToUpper(ev.Kind)+" "))
	}
	if ev.NoReply {
		metaParts = append(metaParts, lipgloss.NewStyle().Background(bg).Foreground(HexDim).Render("[no-reply]"))
	}
	if ev.ReplyTo > 0 {
		metaParts = append(metaParts, lipgloss.NewStyle().Background(bg).Foreground(HexCyan).Render(fmt.Sprintf("↳#%d", ev.ReplyTo)))
	}

	wrapped := wrapText(ev.Body, proseW)
	const maxFeedLines = 6
	moreLines := 0
	if len(wrapped) > maxFeedLines {
		moreLines = len(wrapped) - (maxFeedLines - 1)
		wrapped = wrapped[:maxFeedLines-1]
	}

	bodyCol := HexText
	if selected {
		bodyCol = HexBright
	}

	rightLines := make([]string, 0, len(wrapped)+3)
	rightLines = append(rightLines, strings.Join(metaParts, lipgloss.NewStyle().Background(bg).Render(" ")))
	for _, wl := range wrapped {
		rightLines = append(rightLines, lipgloss.NewStyle().Background(bg).Foreground(bodyCol).Render(wl))
	}
	if moreLines > 0 {
		rightLines = append(rightLines, lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Italic(true).Render(truncate(fmt.Sprintf("… (+%d more · enter to inspect)", moreLines), proseW)))
	}
	if len(ev.Attachments) > 0 {
		chips := make([]string, 0, len(ev.Attachments))
		for _, a := range ev.Attachments {
			chips = append(chips, "📎 "+a)
		}
		rightLines = append(rightLines, lipgloss.NewStyle().Background(bg).Foreground(HexAmber).Render(truncate(strings.Join(chips, "  "), proseW)))
	}

	lines := make([]string, 0, len(rightLines))
	for i, rl := range rightLines {
		left := gBlank
		if i == 0 {
			left = gLine0
		} else if i == 1 {
			left = gLine1
		}
		r := lipgloss.NewStyle().Background(bg).MaxWidth(proseW).Render(rl)
		if selected {
			pad := proseW - lipgloss.Width(r)
			if pad > 0 {
				r += lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad))
			}
		}
		lines = append(lines, left+div+r)
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderEventGrouped(ev store.Event, w int, selected, inspecting, grouped bool) string {
	if ev.Type != store.EventTypeMsg {
		return renderSysDivider(ev, w, selected, inspecting)
	}
	railCol := HexCodex
	if inspecting {
		railCol = HexAmber
	}
	bg := HexObsidian
	gutter := "│ "
	if selected {
		bg = HexElevatedHot
		gutter = "┃ "
	}
	paint := func(content string) string {
		if selected {
			rail := lipgloss.NewStyle().Background(bg).Foreground(railCol).Bold(true).Render(gutter)
			restW := max(1, w-2)
			rest := lipgloss.NewStyle().Background(bg).MaxWidth(restW).Render(content)
			pad := restW - lipgloss.Width(rest)
			if pad > 0 {
				rest += lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad))
			}
			return rail + rest
		}
		rail := lipgloss.NewStyle().Foreground(HexBorderDim).Render(gutter)
		return lipgloss.NewStyle().MaxWidth(w).Render(rail + content)
	}

	hm := ev.Timestamp.Local().Format("15:04")
	bodyW := max(8, w-4)
	bodyCol := HexText
	if selected {
		bodyCol = HexBright
	}

	lines := []string{}
	if !grouped {
		parts := []string{}
		if selected {
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(railCol).Bold(true).Render("▸"))
		}
		parts = append(parts,
			lipgloss.NewStyle().Background(bg).Foreground(harnessHex(ev.FromHarness)).Bold(true).Render(ev.From),
			lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render("→ "+ev.To),
		)
		if ev.Kind != "" && ev.Kind != store.KindMsg {
			parts = append(parts, lipgloss.NewStyle().Background(HexAmber).Foreground(HexObsidian).Bold(true).Render(" "+strings.ToUpper(ev.Kind)+" "))
		}
		if ev.NoReply {
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(HexDim).Render("[no-reply]"))
		}
		if ev.ReplyTo > 0 {
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(HexCyan).Render(fmt.Sprintf("↳#%d", ev.ReplyTo)))
		}
		parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(HexDim).Render(fmt.Sprintf("%s · #%d", hm, ev.Seq)))
		lines = append(lines, paint(strings.Join(parts, " ")))
	} else if selected || (ev.Kind != "" && ev.Kind != store.KindMsg) {
		var parts []string
		if selected {
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(railCol).Bold(true).Render("▸"))
		}
		if ev.Kind != "" && ev.Kind != store.KindMsg {
			parts = append(parts,
				lipgloss.NewStyle().Background(HexSurface).Foreground(HexAmber).Bold(true).Render("["+strings.ToUpper(ev.Kind)+"]"),
				lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render("→ "+ev.To),
			)
		}
		if selected {
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render(fmt.Sprintf("%s · #%d", hm, ev.Seq)))
		}
		lines = append(lines, paint("  "+strings.Join(parts, " ")))
	}

	wrapped := wrapText(ev.Body, bodyW)
	const maxFeedLines = 6
	moreLines := 0
	if len(wrapped) > maxFeedLines {
		moreLines = len(wrapped) - (maxFeedLines - 1)
		wrapped = wrapped[:maxFeedLines-1]
	}
	for _, wl := range wrapped {
		lines = append(lines, paint("  "+lipgloss.NewStyle().Background(bg).Foreground(bodyCol).Render(wl)))
	}
	if moreLines > 0 {
		lines = append(lines, paint("  "+lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Italic(true).Render(truncate(fmt.Sprintf("… (+%d more · enter to inspect)", moreLines), bodyW))))
	}
	if len(ev.Attachments) > 0 {
		chips := make([]string, 0, len(ev.Attachments))
		for _, a := range ev.Attachments {
			chips = append(chips, "📎 "+a)
		}
		lines = append(lines, paint("  "+lipgloss.NewStyle().Background(bg).Foreground(HexAmber).Render(truncate(strings.Join(chips, "  "), bodyW))))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderDashboard(w, h int) string {
	active, idle := m.splitRooms()
	liveAgents := 0
	attnRooms := 0
	for _, r := range active {
		liveAgents += r.ActivePeers
		if r.NeedsAttention {
			attnRooms++
		}
	}
	buckets, msgsHour, peak := m.globalActivityBuckets(36)

	tileGap := 1
	tileW := max(14, (w-tileGap*3)/4)
	makeTile := func(label, val, sub string, col lipgloss.Color) string {
		lines := []string{
			lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(tileW - 4).Render(label),
			lipgloss.NewStyle().Foreground(col).Bold(true).MaxWidth(tileW - 4).Render(val),
			lipgloss.NewStyle().Foreground(HexDim).MaxWidth(tileW - 4).Render(truncate(sub, tileW-4)),
		}
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(HexBorderDim).
			Background(HexSurface).
			Width(tileW - 2).
			Padding(0, 1).
			Render(strings.Join(lines, "\n"))
	}
	t1 := makeTile("ACTIVE ROOMS", fmt.Sprintf("%d", len(active)), fmt.Sprintf("of %d total", len(m.rooms)), HexCodex)
	t2 := makeTile("LIVE AGENTS", fmt.Sprintf("%d", liveAgents), "across active rooms", HexCyan)
	t3 := makeTile("NEEDS ATTN", fmt.Sprintf("%d", attnRooms), "ping? or open ?", HexAmber)
	t4 := makeTile("MSGS / 60M", fmt.Sprintf("%d", msgsHour), fmt.Sprintf("peak %d / bucket", peak), HexCodex)
	kpiRow := lipgloss.JoinHorizontal(lipgloss.Top, t1, " ", t2, " ", t3, " ", t4)

	chartInnerW := max(16, w-4)
	chartBody := RenderBrailleWave(buckets, chartInnerW, 4, m.phase)
	chartHead := lipgloss.NewStyle().Foreground(HexAmber).Bold(true).Render("∿ GLOBAL ACTIVITY (60m)") +
		"  " + lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("%d msgs · peak %d", msgsHour, peak))
	chartBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderDim).
		Background(HexObsidian).
		Width(w - 2).
		Padding(0, 1).
		Render(chartHead + "\n" + chartBody)

	parts := []string{kpiRow, chartBox}
	usedH := lipgloss.Height(kpiRow) + lipgloss.Height(chartBox)

	if m.cleanupAdvice.Suggest || m.cleanupAdvice.AutoCleaned > 0 {
		col := HexAmber
		if m.cleanupAdvice.AutoCleaned > 0 {
			col = HexCodex
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(col).MaxWidth(w).Render("  ◌ "+m.cleanupAdvice.Message))
		usedH++
	}
	if m.memOnboardNeeded && !m.demoMode {
		msg := fmt.Sprintf("  ◈ Memory bridge not configured (%d local sources detected) · press M to configure", m.memDetectedCount)
		parts = append(parts, lipgloss.NewStyle().Foreground(HexCyan).MaxWidth(w).Render(msg))
		usedH++
	}

	secHead := lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render("◉ ACTIVE ROOMS — 1-9 or click to jump · r search all")
	parts = append(parts, secHead)
	usedH++

	cols := dashboardCols(w)
	cardW := max(20, (w-(cols-1))/cols)
	if len(active) == 0 {
		parts = append(parts, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).Render("  No active rooms right now. Press 'r' to browse all rooms."))
		usedH++
	} else {
		for rowStart := 0; rowStart < len(active); rowStart += cols {
			if usedH+6 > h {
				break
			}
			var cards []string
			for c := 0; c < cols; c++ {
				idx := rowStart + c
				if idx >= len(active) {
					break
				}
				r := active[idx]
				bCol := HexBorderDim
				if r.NeedsAttention {
					bCol = HexAmber
				}
				if idx == m.dashSelected {
					bCol = HexCodex
				}
				key := " "
				if idx < 9 {
					key = lipgloss.NewStyle().Background(HexSelectBG).Foreground(HexCodex).Bold(true).Render(fmt.Sprintf("%d", idx+1))
				}
				attn := ""
				if r.NeedsAttention {
					attn = " " + lipgloss.NewStyle().Foreground(HexAmber).Render("◈ attn")
				}
				top := lipgloss.NewStyle().MaxWidth(cardW - 4).Render(key + " " + lipgloss.NewStyle().Foreground(HexBright).Bold(true).Render(truncate(r.Meta.Name, cardW-14)) + attn)
				dirLine := lipgloss.NewStyle().Foreground(HexDim).MaxWidth(cardW - 4).Render(truncate(r.Meta.Dir, cardW-4))

				badges := make([]string, 0, min(4, len(r.Peers)))
				for pi, p := range r.Peers {
					if pi >= 4 {
						break
					}
					label := strings.ToUpper(harnessShort(p.Harness))
					if p.Status == store.StatusPinged {
						label += "?"
					}
					badges = append(badges, lipgloss.NewStyle().Background(harnessHex(p.Harness)).Foreground(HexObsidian).Bold(true).Render(" "+label+" "))
				}
				badgeLine := lipgloss.NewStyle().MaxWidth(cardW - 4).Render(strings.Join(badges, " "))
				lastBody := "no messages yet"
				if r.LastEvent != nil {
					lastBody = fmt.Sprintf("%s: %s", r.LastEvent.From, strings.ReplaceAll(r.LastEvent.Body, "\n", " "))
				}
				lastLine := lipgloss.NewStyle().Foreground(HexText).MaxWidth(cardW - 4).Render(truncate(lastBody, cardW-4))
				foot := lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(cardW - 4).Render(fmt.Sprintf("%d peers · #%d · %s", r.ActivePeers, r.TotalEvents, relTime(r.LastActivity)))

				card := lipgloss.NewStyle().
					Border(lipgloss.RoundedBorder()).
					BorderForeground(bCol).
					Background(HexSurface).
					Width(cardW - 2).
					Padding(0, 1).
					Render(strings.Join([]string{top, dirLine, badgeLine, lastLine, foot}, "\n"))
				cards = append(cards, card)
			}
			rowStr := lipgloss.JoinHorizontal(lipgloss.Top, joinWithGap(cards, " ")...)
			parts = append(parts, rowStr)
			usedH += lipgloss.Height(rowStr)
		}
	}

	remH := h - usedH
	if remH >= 2 && len(idle) > 0 {
		parts = append(parts, lipgloss.NewStyle().Foreground(HexMuted).Bold(true).Render(fmt.Sprintf("◌ RECENT / IDLE ROOMS (%d)", len(idle))))
		remH--
		for i, r := range idle {
			if i >= remH {
				break
			}
			last := ""
			if r.LastEvent != nil {
				last = strings.ReplaceAll(r.LastEvent.Body, "\n", " ")
			}
			row := fmt.Sprintf("  %-20s %-36s #%d  %s",
				truncate(r.Meta.Name, 20),
				truncate(last, 36),
				r.TotalEvents,
				relTime(r.LastActivity),
			)
			st := lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(w)
			if len(active)+i == m.dashSelected {
				st = lipgloss.NewStyle().Background(HexElevatedHot).Foreground(HexBright).MaxWidth(w)
			}
			parts = append(parts, st.Render(row))
		}
	}

	out := lipgloss.JoinVertical(lipgloss.Left, parts...)
	if lines := strings.Split(out, "\n"); len(lines) > h {
		out = strings.Join(lines[:h], "\n")
	}
	return lipgloss.NewStyle().MaxHeight(h).Render(out)
}

func (m Model) renderRoomPicker(w, h int) string {
	boxW := min(72, w-6)
	boxH := min(h-6, 22)
	innerW := max(16, boxW-4)
	matches := m.filteredRooms()

	countTxt := lipgloss.NewStyle().Foreground(HexMuted).Render(fmt.Sprintf("%d/%d", len(matches), len(m.rooms)))
	searchLeft := m.pickerInput.View()
	sgap := innerW - lipgloss.Width(searchLeft) - lipgloss.Width(countTxt)
	if sgap < 1 {
		sgap = 1
	}
	searchLine := lipgloss.NewStyle().Background(HexSurface).MaxWidth(innerW).Render(searchLeft + strings.Repeat(" ", sgap) + countTxt)

	listH := max(2, boxH-5)
	maxItems := max(1, listH/2)
	sel := clampInt(m.pickerIdx, 0, max(0, len(matches)-1))
	start := 0
	if sel >= maxItems {
		start = sel - maxItems + 1
	}

	lines := []string{searchLine, RenderDitherRule(innerW, ColPhosphor)}
	if len(matches) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).Render("  no matching rooms"))
	} else {
		q := strings.ToLower(strings.TrimSpace(m.pickerInput.Value()))
		for i := start; i < len(matches) && i < start+maxItems; i++ {
			r := matches[i].Room
			isAct := i == sel
			bg := HexObsidian
			rail := "  "
			if isAct {
				bg = HexElevatedHot
				rail = "┃ "
			}
			dot := "◌"
			dotCol := HexDim
			if r.ActivePeers > 0 {
				dot = "◉"
				dotCol = HexCodex
			}
			nameHL := highlightFuzzy(r.Meta.Name, q, HexBright, HexAmber, bg)
			cur := ""
			if r.Meta.ID == m.activeRoom.ID {
				cur = " " + lipgloss.NewStyle().Background(bg).Foreground(HexCodex).Render("[cur]")
			}
			right := lipgloss.NewStyle().Background(bg).Foreground(HexMuted).Render(fmt.Sprintf("%dp #%d %s", r.ActivePeers, r.TotalEvents, relTime(r.LastActivity)))
			left := lipgloss.NewStyle().Background(bg).Foreground(dotCol).Render(dot+" ") + nameHL + cur
			lgap := innerW - 2 - lipgloss.Width(left) - lipgloss.Width(right)
			if lgap < 1 {
				lgap = 1
			}
			row1 := lipgloss.NewStyle().Background(bg).MaxWidth(innerW-2).Render(left + strings.Repeat(" ", lgap) + right)
			row2 := lipgloss.NewStyle().Background(bg).Foreground(HexDim).MaxWidth(innerW-2).Render("  " + truncate(r.Meta.Dir, innerW-6))
			railStyle := lipgloss.NewStyle().Background(bg).Foreground(HexCodex).Bold(true)
			for _, ln := range []string{row1, row2} {
				pad := innerW - 2 - lipgloss.Width(ln)
				if pad < 0 {
					pad = 0
				}
				lines = append(lines, railStyle.Render(rail)+ln+lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad)))
			}
		}
	}
	for len(lines) < boxH-3 {
		lines = append(lines, "")
	}
	lines = append(lines, RenderDitherRule(innerW, ColBorderDim))
	lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("↑↓ navigate · enter switch room · esc close · fuzzy search"))

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderAct).
		Background(HexObsidian).
		Width(boxW - 2).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))

	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box,
		lipgloss.WithWhitespaceBackground(HexObsidian))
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
	} else if m.searching {
		composer = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(HexAmber).
			Background(HexSurface).
			Width(w).
			Foreground(HexBright).
			Render(m.searchInput.View())
	} else if m.settingsEditing {
		composer = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(HexAmber).
			Background(HexSurface).
			Width(w).
			Foreground(HexBright).
			Render(m.settingsInput.View())
	} else {
		status := ""
		if m.statusMsg != "" {
			col := HexCodex
			if m.statusErr {
				col = HexDanger
			}
			status = lipgloss.NewStyle().Foreground(col).Render("  │ " + m.statusMsg)
		}
		hintText := "1-9 peer · / find · v view · r/⌃K rooms · D dash · S set · c ctx · enter inspect · y copy · i msg · q quit"
		if m.rexEnabled && m.viewMode == viewRoom {
			hintText = "1-9 peer · / find · v view · r/⌃K rooms · D dash · S set · c ctx · o pane · enter · y · i · q"
		}
		if m.viewMode == viewSettings {
			hintText = "↑↓ select · enter/space edit · b board · P room page · H hub page · S/esc back · q quit"
		} else if m.viewMode == viewDashboard {
			hintText = "1-9 jump room · arrows move · enter open · r/⌃K search · S set · D/esc back · q quit"
		} else if m.contextOpen {
			hintText = "c/esc close context · 1-9 peer · r rooms · enter inspect · i compose · q quit"
		} else if m.inspecting {
			hintText = "↑↓/wheel msg · [/] scroll · y copy · enter/esc close · v view · c ctx · q quit"
		}
		hints := lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(max(10, w-2)).Render(hintText)
		composer = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(HexBorderDim).
			Background(HexSurface).
			Width(w).
			Padding(0, 1).
			MaxHeight(2).
			Render(hints + status)
	}
	return composer
}

func (m Model) renderMemoryOnboardingModal(w, h int) string {
	boxW := min(68, max(32, w-6))
	innerW := max(20, boxW-4)
	lines := []string{
		lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render("◈ SHARED MEMORY BRIDGE SETUP"),
		RenderDitherRule(innerW, ColPhosphor),
		lipgloss.NewStyle().Foreground(HexText).MaxWidth(innerW).Render(
			fmt.Sprintf("Detected %d local harness memory file(s). Relay bridges existing setups instead of replacing them.", m.memDetectedCount),
		),
		"",
		lipgloss.NewStyle().Foreground(HexBright).MaxWidth(innerW).Render("  1  Bridge detected memories + Relay Markdown (default, repo-external)"),
		lipgloss.NewStyle().Foreground(HexBright).MaxWidth(innerW).Render("  2  Use an existing Markdown / Obsidian folder"),
		lipgloss.NewStyle().Foreground(HexBright).MaxWidth(innerW).Render("  3  Use a custom CLI memory adapter (JSON stdin/stdout)"),
		lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("  4  Disable shared memory bridge"),
		"",
		RenderDitherRule(innerW, ColBorderDim),
		lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("press 1-4 to choose · esc dismiss for now"),
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexBorderAct).
		Background(HexObsidian).
		Width(boxW - 2).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box,
		lipgloss.WithWhitespaceBackground(HexObsidian))
}

func (m Model) renderContextDrawer(w, h int) string {
	innerW := max(12, w-4)
	innerH := max(1, h-2)

	title := lipgloss.NewStyle().Foreground(HexCodex).Bold(true).Render("◈ ROOM CONTEXT")
	closeHint := lipgloss.NewStyle().Foreground(HexMuted).Render("c close")
	gap := innerW - lipgloss.Width(title) - lipgloss.Width(closeHint)
	if gap < 1 {
		gap = 1
	}
	lines := []string{
		lipgloss.NewStyle().MaxWidth(innerW).Render(title + strings.Repeat(" ", gap) + closeHint),
		RenderDitherRule(innerW, ColPhosphor),
		lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render(fmt.Sprintf("📌 PINNED CONTEXT (%d)", len(m.pins))),
	}
	if len(m.pins) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(innerW).Render("  none · relay pin set <key> <val>"))
	} else {
		for _, p := range m.pins {
			lines = append(lines, lipgloss.NewStyle().Foreground(HexBright).Bold(true).MaxWidth(innerW).Render("  "+p.Key))
			for _, wl := range wrapText(p.Value, max(8, innerW-4)) {
				lines = append(lines, lipgloss.NewStyle().Foreground(HexText).MaxWidth(innerW).Render("    "+wl))
			}
		}
	}
	lines = append(lines, "", lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render(fmt.Sprintf("🔒 FILE CLAIMS (%d)", len(m.claims))))
	if len(m.claims) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(innerW).Render("  none · relay claim <path> --as <id>"))
	} else {
		for _, c := range m.claims {
			head := fmt.Sprintf("  %s ← %s", truncate(c.Path, max(6, innerW-len(c.Owner)-6)), c.Owner)
			lines = append(lines, lipgloss.NewStyle().Foreground(harnessHex(c.OwnerHarness)).Bold(true).MaxWidth(innerW).Render(head))
			if c.Note != "" {
				lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("    "+truncate(c.Note, innerW-4)))
			}
		}
	}
	lines = append(lines, "", lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render(fmt.Sprintf("🧠 SHARED MEMORY (%d)", len(m.memNotes))))
	if len(m.memNotes) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(innerW).Render("  M onboard · relay mem save"))
	} else {
		for _, n := range m.memNotes {
			line := fmt.Sprintf("  [%s] %s", n.Source, truncate(n.Title, max(6, innerW-len(n.Source)-6)))
			lines = append(lines, lipgloss.NewStyle().Foreground(HexCyan).MaxWidth(innerW).Render(line))
		}
	}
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

func (m Model) renderInspector(w, h int) string {
	innerW := max(12, w-4)
	innerH := max(1, h-2)

	filtered := m.filteredEvents()
	if len(filtered) == 0 {
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(HexAmber).
			Background(HexObsidian).
			Width(w - 2).
			Height(innerH).
			MaxHeight(h).
			Padding(0, 1).
			Render(lipgloss.NewStyle().Foreground(HexMuted).Render("no event selected"))
	}

	ev := filtered[clampInt(m.selected, 0, len(filtered)-1)]
	title := lipgloss.NewStyle().Foreground(HexAmber).Bold(true).Render(fmt.Sprintf("◈ INSPECT #%d", ev.Seq))
	closeHint := lipgloss.NewStyle().Foreground(HexMuted).Render("esc close")
	gap := innerW - lipgloss.Width(title) - lipgloss.Width(closeHint)
	if gap < 1 {
		gap = 1
	}
	header := lipgloss.NewStyle().MaxWidth(innerW).Render(title + strings.Repeat(" ", gap) + closeHint)

	metaLines := []string{
		header,
		RenderDitherRule(innerW, ColAmber),
		lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render(fmt.Sprintf("%s  ·  %s", ev.Type, ev.Timestamp.Local().Format("2006-01-02 15:04:05"))),
	}

	routeParts := []string{}
	if ev.FromHarness != "" {
		routeParts = append(routeParts, lipgloss.NewStyle().
			Foreground(HexObsidian).
			Background(harnessHex(ev.FromHarness)).
			Bold(true).
			Render(" "+strings.ToUpper(harnessShort(ev.FromHarness))+" "))
	}
	routeParts = append(routeParts, lipgloss.NewStyle().Foreground(harnessHex(ev.FromHarness)).Bold(true).Render(ev.From))
	if ev.To != "" {
		routeParts = append(routeParts,
			lipgloss.NewStyle().Foreground(HexMuted).Render("→"),
			lipgloss.NewStyle().Foreground(HexBright).Bold(ev.To == "@all").Render(ev.To),
		)
	}
	metaLines = append(metaLines, lipgloss.NewStyle().MaxWidth(innerW).Render(strings.Join(routeParts, " ")))

	var tags []string
	if ev.Kind != "" && ev.Kind != store.KindMsg {
		tags = append(tags, lipgloss.NewStyle().Foreground(HexAmber).Bold(true).Render("["+strings.ToUpper(ev.Kind)+"]"))
	}
	if ev.NoReply {
		tags = append(tags, lipgloss.NewStyle().Foreground(HexMuted).Render("[no-reply]"))
	}
	if len(tags) > 0 {
		metaLines = append(metaLines, lipgloss.NewStyle().MaxWidth(innerW).Render(strings.Join(tags, " ")))
	}

	if ev.ReplyTo > 0 {
		replyLine := fmt.Sprintf("↳ reply to #%d", ev.ReplyTo)
		for _, cand := range m.events {
			if cand.Seq == ev.ReplyTo {
				preview := strings.ReplaceAll(cand.Body, "\n", " ")
				replyLine = fmt.Sprintf("↳ #%d (%s): %s", cand.Seq, cand.From, preview)
				break
			}
		}
		metaLines = append(metaLines, lipgloss.NewStyle().Foreground(HexCyan).MaxWidth(innerW).Render(truncate(replyLine, innerW)))
	}

	for _, a := range ev.Attachments {
		metaLines = append(metaLines, lipgloss.NewStyle().Foreground(HexAmber).MaxWidth(innerW).Render(truncate("📎 "+a, innerW)))
	}

	if len(ev.Meta) > 0 {
		keys := make([]string, 0, len(ev.Meta))
		for k := range ev.Meta {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		kv := make([]string, 0, len(keys))
		for _, k := range keys {
			kv = append(kv, k+"="+ev.Meta[k])
		}
		metaLines = append(metaLines, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render(truncate("meta: "+strings.Join(kv, "  "), innerW)))
	}

	metaLines = append(metaLines, RenderDitherRule(innerW, ColBorderDim))

	wrappedBody := wrapText(ev.Body, innerW)
	availH := innerH - len(metaLines)
	if availH < 1 {
		availH = 1
		if len(metaLines) > innerH-1 {
			metaLines = metaLines[:max(0, innerH-1)]
		}
	}

	needFooter := len(wrappedBody) > availH && availH >= 2
	bodyH := availH
	if needFooter {
		bodyH = availH - 1
	}

	maxScroll := max(0, len(wrappedBody)-bodyH)
	off := clampInt(m.inspectScroll, 0, maxScroll)
	end := min(len(wrappedBody), off+bodyH)

	lines := make([]string, 0, innerH)
	lines = append(lines, metaLines...)
	for i := off; i < end; i++ {
		lines = append(lines, lipgloss.NewStyle().Foreground(HexBright).MaxWidth(innerW).Render(wrappedBody[i]))
	}
	if needFooter {
		for len(lines) < innerH-1 {
			lines = append(lines, "")
		}
		foot := fmt.Sprintf("lines %d-%d/%d · [/] scroll", off+1, end, len(wrappedBody))
		lines = append(lines, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render(truncate(foot, innerW)))
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
	}

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(HexAmber).
		Background(HexObsidian).
		Width(w - 2).
		Height(innerH).
		MaxHeight(h).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
}

func dashboardCols(w int) int {
	if w >= 112 {
		return 3
	}
	if w >= 72 {
		return 2
	}
	return 1
}

func joinWithGap(items []string, gap string) []string {
	if len(items) <= 1 {
		return items
	}
	out := make([]string, 0, len(items)*2-1)
	for i, it := range items {
		if i > 0 {
			out = append(out, gap)
		}
		out = append(out, it)
	}
	return out
}

func padLeftStyle(s string, w int, st lipgloss.Style) string {
	tw := lipgloss.Width(s)
	if tw >= w {
		return st.Render(truncate(s, w))
	}
	return st.Render(strings.Repeat(" ", w-tw) + s)
}

func highlightFuzzy(text, query string, normal, match, bg lipgloss.Color) string {
	_, idxs, ok := fuzzyMatch(text, query)
	if !ok || len(idxs) == 0 {
		return lipgloss.NewStyle().Background(bg).Foreground(normal).Bold(true).Render(text)
	}
	set := make(map[int]bool, len(idxs))
	for _, i := range idxs {
		set[i] = true
	}
	var b strings.Builder
	for i, r := range []rune(text) {
		if set[i] {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(match).Bold(true).Render(string(r)))
		} else {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(normal).Bold(true).Render(string(r)))
		}
	}
	return b.String()
}

func truncateANSI(s string, maxW int) string {
	if lipgloss.Width(s) <= maxW {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(maxW).Render(s)
}

func wrapText(s string, width int) []string {
	if width < 4 {
		width = 4
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	paragraphs := strings.Split(s, "\n")
	var out []string
	for _, para := range paragraphs {
		if para == "" {
			out = append(out, "")
			continue
		}
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		lineW := 0
		for _, word := range words {
			ww := lipgloss.Width(word)
			if ww > width {
				if line != "" {
					out = append(out, line)
					line = ""
					lineW = 0
				}
				chunks := breakLongToken(word, width)
				out = append(out, chunks[:len(chunks)-1]...)
				line = chunks[len(chunks)-1]
				lineW = lipgloss.Width(line)
				continue
			}
			if line == "" {
				line = word
				lineW = ww
			} else if lineW+1+ww <= width {
				line += " " + word
				lineW += 1 + ww
			} else {
				out = append(out, line)
				line = word
				lineW = ww
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func breakLongToken(tok string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	var cur strings.Builder
	curW := 0
	for _, r := range tok {
		rw := lipgloss.Width(string(r))
		if curW > 0 && curW+rw > width {
			out = append(out, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteRune(r)
		curW += rw
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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
