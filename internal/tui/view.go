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
	if bodyH < 6 {
		bodyH = 6
	}

	var body string
	if m.inspecting && len(m.filteredEvents()) > 0 {
		switch {
		case w >= 116:
			leftW := clampInt(w*24/100, 26, 32)
			inspW := clampInt(w*34/100, 36, 48)
			feedW := w - leftW - inspW - 2
			left := m.renderSidebar(leftW, bodyH)
			feed := m.renderFeed(feedW, bodyH)
			insp := m.renderInspector(inspW, bodyH)
			body = lipgloss.JoinHorizontal(lipgloss.Top, left, " ", feed, " ", insp)
		case w >= 86:
			inspW := clampInt(w*44/100, 34, 48)
			feedW := w - inspW - 1
			feed := m.renderFeed(feedW, bodyH)
			insp := m.renderInspector(inspW, bodyH)
			body = lipgloss.JoinHorizontal(lipgloss.Top, feed, " ", insp)
		default:
			feedH := max(5, bodyH*45/100)
			inspH := max(5, bodyH-feedH)
			feed := m.renderFeed(w, feedH)
			insp := m.renderInspector(w, inspH)
			body = lipgloss.JoinVertical(lipgloss.Left, feed, insp)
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
		MaxWidth(innerW).
		Render(fmt.Sprintf("◉ ACTIVE PEERS (%d)", len(m.peers)))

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
		lipgloss.NewStyle().Foreground(HexAmber).Bold(true).MaxWidth(innerW).Render("∿ SIGNAL TELEMETRY"),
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

	teleMaxH := max(4, h-4)
	teleBox := panelStyle.MaxHeight(teleMaxH).Render(strings.Join(teleLines, "\n"))
	peerTargetH := h - lipgloss.Height(teleBox)
	if peerTargetH < 4 {
		peerTargetH = 4
	}
	peerInnerH := max(1, peerTargetH-2)

	peerLines := []string{peersHeader, RenderDitherRule(innerW, ColBorderDim)}
	if len(m.peers) == 0 {
		peerLines = append(peerLines, lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(innerW).Render("  awaiting agents..."))
	} else {
		used := len(peerLines)
		for i, p := range m.peers {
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

			badge := lipgloss.NewStyle().
				Foreground(HexObsidian).
				Background(hc).
				Bold(true).
				Render(" " + strings.ToUpper(harnessShort(p.Harness)) + " ")

			name := lipgloss.NewStyle().Foreground(HexBright).Bold(true).Render(truncate(p.ID, innerW-15))
			stTag := lipgloss.NewStyle().Foreground(dotCol).Render(dot + " " + statusTxt)
			card := []string{
				lipgloss.NewStyle().MaxWidth(innerW).Render(fmt.Sprintf("%s %s %s", badge, name, stTag)),
			}

			metaParts := []string{}
			if p.Model != "" {
				metaParts = append(metaParts, p.Model)
			}
			if p.Role != "" {
				metaParts = append(metaParts, p.Role)
			}
			if len(metaParts) > 0 {
				card = append(card, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("  "+truncate(strings.Join(metaParts, " · "), innerW-2)))
			}
			card = append(card, lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(innerW).Render("  seen "+relTime(p.LastSeen)))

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
	posTag := "LIVE"
	if !m.autoFollow && len(filtered) > 0 {
		posTag = fmt.Sprintf("%d/%d", m.selected+1, len(filtered))
	}
	header := lipgloss.NewStyle().
		Foreground(HexCodex).
		Bold(true).
		MaxWidth(innerW).
		Render(fmt.Sprintf("▸ SIGNAL LOG (%d)  %s", len(filtered), posTag))

	innerH := max(1, h-2)
	listH := max(1, innerH-2)

	var bodyRows []string
	var start, end int

	if len(filtered) == 0 {
		bodyRows = []string{
			"",
			lipgloss.NewStyle().Foreground(HexMuted).Italic(true).MaxWidth(contentW).Render("  No events yet. Press 'i' to send a message as @human, or wait for agents to join."),
			lipgloss.NewStyle().Foreground(HexMuted).MaxWidth(contentW).Render("  Example: relay join --dir . --name claude --harness claude --model opus"),
		}
	} else {
		sel := clampInt(m.selected, 0, len(filtered)-1)

		rendered := make(map[int]string)
		renderAt := func(idx int) string {
			if s, ok := rendered[idx]; ok {
				return s
			}
			s := m.renderEventRow(filtered[idx], contentW, idx == sel, m.inspecting)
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
		gap := contentW - lipgloss.Width(line)
		if gap > 0 {
			line += strings.Repeat(" ", gap)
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
	thumbTop := (height - thumbH) * start / maxStart
	thumbTop = clampInt(thumbTop, 0, height-thumbH)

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

func (m Model) renderEventRow(ev store.Event, w int, selected, inspecting bool) string {
	ts := ev.Timestamp.Local().Format("15:04:05")
	seq := fmt.Sprintf("#%03d", ev.Seq)
	railColor := HexCodex
	if inspecting {
		railColor = HexAmber
	}

	paintLine := func(gutter, content string) string {
		if selected {
			rail := lipgloss.NewStyle().Background(HexSelectBG).Foreground(railColor).Bold(true).Render(gutter)
			restW := max(1, w-lipgloss.Width(gutter))
			rest := lipgloss.NewStyle().Background(HexSelectBG).MaxWidth(restW).Render(content)
			pad := restW - lipgloss.Width(rest)
			if pad > 0 {
				rest += lipgloss.NewStyle().Background(HexSelectBG).Render(strings.Repeat(" ", pad))
			}
			return rail + rest
		}
		rail := lipgloss.NewStyle().Foreground(HexBorderDim).Render(gutter)
		return lipgloss.NewStyle().MaxWidth(w).Render(rail + content)
	}

	selGutter := "┃ "
	unselGutter := "│ "

	if ev.Type == store.EventTypePeerJoined || ev.Type == store.EventTypePeerLeft || ev.Type == store.EventTypePeerPing || ev.Type == store.EventTypePeerPong {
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
		prefix := unselGutter
		ptr := ""
		if selected {
			prefix = selGutter
			ptr = lipgloss.NewStyle().Foreground(railColor).Bold(true).Render("▸ ")
		}
		meta := fmt.Sprintf("%s%s %s %s",
			ptr,
			lipgloss.NewStyle().Foreground(HexMuted).Render(seq+" "+ts),
			lipgloss.NewStyle().Foreground(col).Bold(true).Render(glyph),
			lipgloss.NewStyle().Foreground(harnessHex(ev.FromHarness)).Render(truncate(ev.Body, max(8, w-22))),
		)
		return paintLine(prefix, meta)
	}

	fromCol := harnessHex(ev.FromHarness)
	headerParts := []string{}
	if selected {
		headerParts = append(headerParts, lipgloss.NewStyle().Foreground(railColor).Bold(true).Render("▸"))
	}
	headerParts = append(headerParts,
		lipgloss.NewStyle().Foreground(HexMuted).Render(seq+" "+ts),
		lipgloss.NewStyle().Foreground(fromCol).Bold(true).Render(ev.From),
		lipgloss.NewStyle().Foreground(HexMuted).Render("→"),
		lipgloss.NewStyle().Foreground(HexBright).Bold(ev.To == "@all").Render(ev.To),
	)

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

	gutter := unselGutter
	if selected {
		gutter = selGutter
	}

	bodyW := max(8, w-4)
	wrapped := wrapText(ev.Body, bodyW)
	const maxFeedLines = 6
	truncatedMore := 0
	if len(wrapped) > maxFeedLines {
		truncatedMore = len(wrapped) - (maxFeedLines - 1)
		wrapped = wrapped[:maxFeedLines-1]
	}

	lines := make([]string, 0, len(wrapped)+3)
	lines = append(lines, paintLine(gutter, strings.Join(headerParts, " ")))
	for _, wl := range wrapped {
		lines = append(lines, paintLine(gutter, "  "+lipgloss.NewStyle().Foreground(HexBright).Render(wl)))
	}
	if truncatedMore > 0 {
		more := fmt.Sprintf("… (+%d more lines · enter to inspect)", truncatedMore)
		lines = append(lines, paintLine(gutter, "  "+lipgloss.NewStyle().Foreground(HexMuted).Italic(true).Render(truncate(more, bodyW))))
	}
	if len(ev.Attachments) > 0 {
		chips := make([]string, 0, len(ev.Attachments))
		for _, a := range ev.Attachments {
			chips = append(chips, "📎 "+a)
		}
		lines = append(lines, paintLine(gutter, "  "+lipgloss.NewStyle().Foreground(HexAmber).Render(truncate(strings.Join(chips, "  "), bodyW))))
	}
	return strings.Join(lines, "\n")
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
		hintText := "i compose · ↑↓/wheel scroll · enter inspect · tab room · f filter · G live · q quit"
		if m.inspecting {
			hintText = "↑↓/wheel next/prev msg · [/] scroll detail · enter/esc close inspect · i compose · q quit"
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
