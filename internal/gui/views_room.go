//go:build !nogui

package gui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/icyberon/relay/internal/store"
)

const (
	panelW    = 284
	gutter    = 40 // avatar plus its gap
	flashLife = 1400 * time.Millisecond
)

func itoa(n int) string { return strconv.Itoa(n) }

func (a *relayApp) roomStamps() []time.Time {
	for _, r := range a.rooms {
		if r.Meta.ID == a.activeRoom.ID {
			return r.RecentTimestamps
		}
	}
	return nil
}

func (a *relayApp) renderRoom(c *ui.Context, lead float32) {
	if a.activeRoom.ID == "" {
		toolbar(c, lead, func() {})
		ui.Column(c).Grow(1).FillWidth().Center().Gap(12).Children(func() {
			relayMark(c, 44)
			ui.Text(c, "No rooms yet").FontSize(16).FontWeight(600).TextColor(colText)
			ui.Text(c, "A room appears when the first agent joins one.").FontSize(13).TextColor(colMuted)
		})
		return
	}
	a.roomToolbar(c, lead)
	row := ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch)
	shown := row.Animate("panel", b2f(*a.panelState(c)), panelSlide)
	row.Children(func() {
		ui.Column(c.Key("thread")).Grow(1).MinWidth(0).FillHeight().Children(func() {
			a.renderThread(c)
			a.renderComposer(c)
		})
		if w := panelW * shown; w > 0.5 {
			ui.Row(c.Key("panel-clip")).Width(w).Shrink(0).AlignItems(ui.Stretch).Clip().Children(func() {
				ui.Column(c).Width(panelW).Shrink(0).FillHeight().BorderWidth(0, 0, 0, 1).BorderColor(colLine).Children(func() { a.renderPanel(c) })
			})
		}
	})
}

// panelState is whether the details show; narrow windows start without them
// and remember their own choice.
func (a *relayApp) panelState(c *ui.Context) *bool {
	if w, _ := c.Size(); w < 1000 {
		return &a.panelNarrow
	}
	return &a.panelOpen
}

func (a *relayApp) roomToolbar(c *ui.Context, lead float32) {
	stamps := a.roomStamps()
	bar := toolbar(c, lead, func() {
		ui.Text(c, a.activeRoom.Name).FontSize(14).FontWeight(600).TextColor(colText).NoWrap()
		ui.Text(c, shortDir(a.activeRoom.Dir)).FontSize(12.5).TextColor(colFaint).Grow(1).MinWidth(0).SingleLine()
		if a.searchOpen {
			field(c, "search").Width(240).Children(func() {
				ui.Icon(c, icSearch).Size(14, 14).TextColor(colMuted)
				ui.TextInputBase(c.Key("search-input"), &a.searchQuery).Placeholder("Search messages").
					PlaceholderColor(colFaint).Grow(1).AutoFocus().Label("Search messages")
				x := ui.ButtonBase(c.Key("search-close")).Size(20, 20).Radius(10).Center().Label("Close search")
				x.Children(func() { ui.Icon(c, icClose).Size(13, 13).TextColor(colMuted) })
				if x.Clicked() {
					a.searchOpen, a.searchQuery = false, ""
				}
			})
		} else {
			activityStrip(c, "hour", stamps, 0, 0.9).Size(148, 24).Shrink(0).MarginRight(4).AccessHidden(false).
				Label("Activity in the last hour").Tooltip("Activity in the last hour")
			// The details panel lists the same agents and filters by them too.
			if !*a.panelState(c) {
				ui.Row(c.Key("who")).Gap(5).AlignItems(ui.Center).PaddingRight(4).Children(func() {
					for _, p := range agentsOnly(a.peers) {
						a.peerFilter(c, p)
					}
				})
			}
			if iconButton(c, "search-open", icSearch, "Search messages", false).Clicked() {
				a.searchOpen = true
			}
		}
		a.filterMenu(c)
		if iconButton(c, "panel-toggle", icPanel, "Room details", *a.panelState(c)).Clicked() {
			*a.panelState(c) = !*a.panelState(c)
		}
	})
	bar.BorderWidth(0, 0, 1, 0).BorderColor(colLine)
}

func (a *relayApp) peerFilter(c *ui.Context, p store.Peer) {
	on := a.selectedPeer == p.ID
	b := ui.ButtonBase(c.Key("who-" + p.ID)).Radius(8).Tooltip("Only " + p.ID).Label("Only show " + p.ID).AccessSelected(on)
	if a.selectedPeer != "" && !on {
		b.Opacity(b.Animate("dim", 0.35, 120*time.Millisecond))
	} else {
		b.Opacity(b.Animate("dim", 1, 120*time.Millisecond))
	}
	pressable(b, 0.06)
	b.Children(func() { avatar(c, a.harnessOf(p.ID, p.Harness), p.ID, 24) })
	if b.Clicked() {
		if on {
			a.selectedPeer = ""
		} else {
			a.selectedPeer = p.ID
		}
	}
}

func (a *relayApp) filterMenu(c *ui.Context) {
	b := iconButton(c, "room-menu", icMore, "Filter and actions", a.kindFilter != "")
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("All messages").Radio(a.kindFilter == "").Chosen() {
			a.kindFilter = ""
		}
		for _, k := range []string{store.KindMsg, store.KindQuestion, store.KindAnswer, store.KindHandoff, store.KindStatus, store.KindDone} {
			label, _ := kindMeta(k)
			if m.Item(kindPlural(k, label)).Radio(a.kindFilter == k).Chosen() {
				a.kindFilter = k
			}
		}
		m.Separator()
		board := "Start Minamo board"
		if a.minamoRoom.BoardID != "" && a.minamoRoom.BoardState == "live" {
			board = "End Minamo board"
		}
		if m.Item(board).Chosen() {
			a.runMinamoAction("board")
		}
		page := "Create Minamo page"
		if a.minamoRoom.PageID != "" {
			page = "Update Minamo page"
		}
		if m.Item(page).Chosen() {
			a.runMinamoAction("room-page")
		}
		m.Separator()
		if m.Item("Copy folder path").Disabled(a.activeRoom.Dir == "").Chosen() {
			a.copyText(c, a.activeRoom.Dir, "folder path")
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: menuPanel})
}

func kindPlural(kind, label string) string {
	switch kind {
	case store.KindMsg:
		return "Plain messages"
	case store.KindStatus:
		return "Status updates"
	case store.KindDone:
		return "Finished work"
	}
	return label + "s"
}

func (a *relayApp) renderThread(c *ui.Context) {
	rows := buildThread(a.filteredEvents())
	open := make(map[int64]bool)
	for _, q := range store.OpenQuestions(a.events, time.Now()) {
		open[q.Seq] = true
	}
	a.listState.Key = func(i int) any {
		if i >= 0 && i < len(rows) {
			return rows[i].key()
		}
		return i
	}
	if a.jumpTo != 0 {
		for i, r := range rows {
			if r.kind == rowMessage && r.ev.Seq == a.jumpTo {
				a.listState.HoldPlace()
				a.listState.ScrollTo(i, ui.Center)
				a.flashSeq, a.flashAt = a.jumpTo, c.Now()
			}
		}
		a.jumpTo = 0
	}
	if len(rows) == 0 {
		ui.Column(c.Key("thread-empty")).Grow(1).FillWidth().Center().Gap(10).Children(func() {
			if a.selectedPeer != "" || a.kindFilter != "" || a.searchQuery != "" {
				ui.Text(c, "Nothing matches").FontSize(14).FontWeight(600).TextColor(colText)
				if pill(c, "clear-filters", nil, "Show all messages", pillRaised).Clicked() {
					a.selectedPeer, a.kindFilter, a.searchQuery, a.searchOpen = "", "", "", false
				}
				return
			}
			relayMark(c, 36)
			ui.Text(c, "No messages yet").FontSize(14).FontWeight(600).TextColor(colText)
			ui.Text(c, "Say something below, or wait for an agent.").FontSize(13).TextColor(colMuted)
		})
		return
	}
	ui.List(c.Key("thread-list"), &a.listState, len(rows), func(i int) {
		r := rows[i]
		switch r.kind {
		case rowDay:
			a.dayRow(c, r.ev)
		case rowNotice:
			a.noticeRow(c, r)
		default:
			a.messageRow(c, r, open[r.ev.Seq])
		}
	}).Grow(1).FillWidth().Padding(14, 14, 10, 14).Label("Messages")
}

func (a *relayApp) dayRow(c *ui.Context, e store.Event) {
	ui.Row(c).FillWidth().Padding(16, 10, 8, 10).Gap(12).AlignItems(ui.Center).Children(func() {
		ditherRule(c, false)
		t := e.Timestamp.Local()
		label := t.Format("Monday, 2 January")
		if t.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			label = "Today"
		}
		sectionLabel(c, label)
		ditherRule(c, true)
	})
}

func (a *relayApp) noticeRow(c *ui.Context, r threadRow) {
	many := len(r.notices) > 1
	open := a.expanded[-r.ev.Seq]
	ui.Column(c).FillWidth().Padding(3, 10, 3, 10+gutter).Children(func() {
		line := ui.ButtonBase(c.Key("line")).AlignSelf(ui.Start).Justify(ui.Start).Gap(5).AlignItems(ui.Center).MaxWidthPercent(100).Disabled(!many).DimDisabled(false)
		col := colFaint
		if many && line.Hovered() {
			col = colMuted
		}
		line.Children(func() {
			ui.Text(c, noticeSummary(r.notices)).FontSize(12).TextColor(col).Shrink(1).MinWidth(0).SingleLine()
			if many {
				turn := line.Spring("turn", b2f(open), ui.SpringOptions{Stiffness: 320, Damping: 30})
				ui.Icon(c, icChevRight).Size(12, 12).TextColor(col).Rotate(90 * turn)
			}
		})
		if line.Clicked() {
			a.expanded[-r.ev.Seq] = !open
		}
		if open {
			ui.Column(c).FillWidth().Gap(3).Padding(5, 0, 4, 0).Children(func() {
				for _, e := range r.notices {
					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Text(c, clock(e.Timestamp)).FontSize(12).FontFeatures("tnum").TextColor(colFaint).NoWrap()
						ui.Text(c, noticeText(e)).FontSize(12).TextColor(colMuted).Grow(1).MinWidth(0).SingleLine()
					})
				}
			})
		}
	})
}

func (a *relayApp) messageRow(c *ui.Context, r threadRow, waiting bool) {
	e := r.ev
	top := float32(11)
	if r.joined {
		top = 3
	}
	row := ui.Row(c.Key("msg")).FillWidth().Padding(top, 10, 5, 10).Gap(gutter - 28).AlignItems(ui.Start).Radius(10).
		Background(ui.RGBA(255, 255, 255, 0))
	if waiting {
		row.Background(colRaised).Padding(12, 10, 12, 10).MarginY(6).InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, 0.05))
	} else if row.Hovered() {
		row.Background(ui.RGBA(255, 255, 255, 0.022))
	}
	if a.flashSeq == e.Seq {
		if left := 1 - float32(c.Now().Sub(a.flashAt))/float32(flashLife); left > 0 {
			row.Background(ui.RGBA(255, 255, 255, 0.09*left))
			c.AnimationFrame()
		}
	} else {
		row.Transition(ui.ElementTransition{Colors: true, Duration: 110 * time.Millisecond, Enter: &ui.Motion{Y: 6}})
	}
	row.Children(func() {
		if r.joined {
			ui.Box(c).Width(28).Shrink(0)
		} else {
			avatar(c, a.harnessOf(e.From, e.FromHarness), e.From, 28)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if !r.joined {
				a.messageHeader(c, e)
			}
			if e.ReplyTo > 0 {
				a.replyQuote(c, e.ReplyTo)
			}
			body, cut := e.Body, false
			if !a.expanded[e.Seq] && !waiting {
				body, cut = foldMarkdown(e.Body)
			}
			markdown.View(c.Key("body"), body, &a.mdOpts)
			if cut || a.expanded[e.Seq] && !waiting {
				a.foldToggle(c, e.Seq, cut)
			}
			if len(e.Attachments) > 0 {
				a.fileChips(c, e.Attachments)
			}
			if waiting {
				ui.Row(c).PaddingTop(7).Children(func() {
					if pill(c, "answer", icReply, "Answer "+e.From, pillPrimary).Clicked() {
						a.startReply(e)
					}
				})
			}
		})
		// Inside the row, so that the pointer on a button still counts as on it.
		if row.Hovered() {
			a.messageActions(c, e)
		}
	})
	if waiting {
		row.Draw(func(p *ui.Painter, r ui.Rect) { paintWaiting(p, r, 10) })
	}
}

func (a *relayApp) messageHeader(c *ui.Context, e store.Event) {
	ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Height(18).Children(func() {
		name := e.From
		if e.From == "human" {
			name = "You"
		}
		ui.Text(c, name).FontSize(13.5).FontWeight(600).TextColor(colText).NoWrap()
		if to := strings.TrimPrefix(e.To, "@"); to != "" && to != "all" {
			if to == "human" {
				to = "you"
			}
			ui.Icon(c, icTo).Size(12, 12).TextColor(colFaint).Label("to")
			ui.Text(c, to).FontSize(13).TextColor(colMuted).NoWrap()
		}
		if label, icon := kindMeta(e.Kind); label != "" {
			ui.Row(c).Gap(4).AlignItems(ui.Center).PaddingLeft(3).Children(func() {
				col := colFaint
				if e.Kind == store.KindDone {
					col = colRelay
				}
				ui.Icon(c, icon).Size(12.5, 12.5).TextColor(col)
				ui.Text(c, label).FontSize(12).TextColor(colMuted).NoWrap()
			})
		}
		ui.Spacer(c)
		ui.Text(c, clock(e.Timestamp)).FontSize(12).FontFeatures("tnum").TextColor(colFaint).NoWrap().
			Tooltip("#" + strconv.FormatInt(e.Seq, 10) + ", " + e.Timestamp.Local().Format("2 January 15:04:05"))
	})
}

func (a *relayApp) replyQuote(c *ui.Context, seq int64) {
	src, ok := a.findEvent(seq)
	if !ok {
		return
	}
	q := ui.ButtonBase(c.Key("quote")).AlignSelf(ui.Start).Justify(ui.Start).MaxWidthPercent(100).Height(20).Gap(6).AlignItems(ui.Center).Label("Go to the message this answers")
	col := colFaint
	if q.Hovered() {
		col = colBody
	}
	q.Children(func() {
		ui.Icon(c, icQuote).Size(12.5, 12.5).TextColor(colFaint)
		avatar(c, a.harnessOf(src.From, src.FromHarness), src.From, 14)
		ui.Text(c, cleanPreview(src.Body, 140)).FontSize(12.5).TextColor(col).Shrink(1).MinWidth(0).SingleLine()
	})
	if q.Clicked() {
		a.jump(seq)
	}
}

func (a *relayApp) foldToggle(c *ui.Context, seq int64, folded bool) {
	label := "Show less"
	if folded {
		label = "Show more"
	}
	b := ui.ButtonBase(c.Key("fold")).Height(22).Gap(3).AlignItems(ui.Center).AlignSelf(ui.Start).Expanded(!folded)
	col := colMuted
	if b.Hovered() {
		col = colText
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(550).TextColor(col)
		ui.Icon(c, icChevDown).Size(13, 13).TextColor(col).Rotate(180 * b2f(!folded))
	})
	if b.Clicked() {
		a.listState.HoldPlace()
		a.expanded[seq] = folded
	}
}

func (a *relayApp) fileChips(c *ui.Context, files []string) {
	ui.Row(c).Gap(6).Wrap().PaddingTop(5).Children(func() {
		for i, f := range files {
			chip := ui.ButtonBase(c.Key("file-"+itoa(i))).Height(24).Padding(0, 9, 0, 7).Gap(5).Radius(7).
				AlignItems(ui.Center).Background(colField).Tooltip("Copy " + f)
			if chip.Hovered() {
				chip.Background(ui.RGBA(255, 255, 255, 0.09))
			}
			chip.Transition(fadeColors)
			chip.Children(func() {
				ui.Icon(c, icAttach).Size(12.5, 12.5).TextColor(colFaint)
				ui.Text(c, shortPath(f)).FontSize(12.5).TextColor(colBody).NoWrap()
			})
			if chip.Clicked() {
				a.copyText(c, f, "file path")
			}
		}
	})
}

func shortPath(p string) string {
	parts := strings.Split(strings.TrimSuffix(p, "/"), "/")
	if len(parts) > 3 {
		return "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return p
}

func (a *relayApp) messageActions(c *ui.Context, e store.Event) {
	ui.Row(c.Key("actions")).Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(-6).Right(52).ZIndex(1).
		Padding(2).Gap(1).Radius(9).Background(colMenu).
		Border(1, ui.RGBA(255, 255, 255, 0.08)).
		Shadow(0, 4, 12, -2, ui.RGBA(0, 0, 0, 0.4)).Children(func() {
		if iconButton(c, "reply", icReply, "Reply", false).Size(26, 24).Clicked() {
			a.startReply(e)
		}
		if iconButton(c, "copy", icCopy, "Copy text", false).Size(26, 24).Clicked() {
			a.copyText(c, e.Body, "message")
		}
		if iconButton(c, "pin", icPin, "Pin to this room", false).Size(26, 24).Clicked() {
			*a.panelState(c), a.pinFormOpen = true, true
			a.pinKey, a.pinVal = "", cleanPreview(e.Body, 200)
		}
	})
}

func (a *relayApp) startReply(e store.Event) {
	if a.replyToSeq == 0 {
		a.replyPrevTo = a.composeTo
	}
	a.replyToSeq = e.Seq
	a.composeKind = store.KindMsg
	if e.Kind == store.KindQuestion {
		a.composeKind = store.KindAnswer
	}
	if e.From != "" && e.From != "human" {
		a.composeTo = e.From
	}
	a.focusComposer = true
}

// messageField is the growing text box and send button used wherever the
// person writes to agents. Return sends, Shift and Return starts a new line.
// It returns the text box.
func (a *relayApp) messageField(c *ui.Context, key, hint string, text *string, send func(string) bool) ui.Element {
	var in ui.Element
	box := ui.Row(c.Key(key)).Grow(1).MinWidth(0).Padding(3, 3, 3, 12).Gap(8).AlignItems(ui.End).Radius(17).Background(colField)
	box.Children(func() {
		in = ui.TextAreaBase(c.Key("text"), text).Lines(1, 6).Grow(1).MinWidth(0).Padding(5, 0).
			FontSize(13.5).LineHeight(1.35).Placeholder(hint).PlaceholderColor(colFaint).Label(hint).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 || strings.TrimSpace(k.Text()) == "" {
					return false
				}
				if send(k.Text()) {
					k.SetText("")
				}
				return true
			})
		ready := strings.TrimSpace(*text) != ""
		if sendButton(c, "send", ready).Clicked() && ready {
			if send(*text) {
				*text = ""
			}
		}
	})
	return in
}

func (a *relayApp) renderComposer(c *ui.Context) {
	ui.Column(c.Key("composer")).FillWidth().Shrink(0).Padding(4, 16, 14, 16).Children(func() {
		box := ui.Column(c).FillWidth().Radius(14).Background(colRaised).
			InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, 0.06))
		focus := box.Animate("focus", b2f(box.FocusWithin()), 140*time.Millisecond)
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if focus > 0.01 {
				p.Stroke(r, colRelay.Alpha(0.38*focus), 14, 1)
			}
		})
		box.Children(func() {
			if src, ok := a.findEvent(a.replyToSeq); ok && a.replyToSeq > 0 {
				ui.Row(c.Key("replying")).FillWidth().Height(32).Padding(4, 6, 0, 13).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icQuote).Size(13, 13).TextColor(colFaint)
					avatar(c, a.harnessOf(src.From, src.FromHarness), src.From, 16)
					ui.Text(c, cleanPreview(src.Body, 160)).FontSize(12.5).TextColor(colMuted).Grow(1).MinWidth(0).SingleLine()
					if iconButton(c, "cancel-reply", icClose, "Cancel reply", false).Size(24, 24).Clicked() {
						a.endReply()
					}
				})
			}
			who, away := "everyone", ""
			if to := strings.TrimPrefix(a.composeTo, "@"); to != "all" && to != "" {
				who = to
				if !slices.Contains(a.peerOptions(), to) {
					away = ", who has left"
				}
			}
			in := ui.TextAreaBase(c.Key("compose-input"), &a.composeText).Lines(1, 9).FillWidth().Padding(11, 14, 3, 14).
				FontSize(13.5).LineHeight(1.4).Placeholder("Message " + who + away).PlaceholderColor(colFaint).Label("Message " + who + away).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter || k.Mods != 0 || strings.TrimSpace(k.Text()) == "" {
						return false
					}
					if a.sendComposed(k.Text()) {
						k.SetText("")
					}
					return true
				})
			if a.focusComposer {
				in.Focus()
				a.focusComposer = false
			}
			ui.Row(c).FillWidth().Padding(2, 7, 7, 5).Gap(2).AlignItems(ui.Center).Children(func() {
				a.recipientMenu(c, who)
				label, _ := kindMeta(a.composeKind)
				if label == "" {
					label = "Message"
				}
				choice(c, "compose-kind", label, func(m *ui.Menu) {
					for _, k := range composeKinds {
						l, _ := kindMeta(k)
						if m.Item(firstOf(l, "Message")).Radio(a.composeKind == k).Chosen() {
							a.composeKind = k
						}
					}
				})
				ui.Spacer(c)
				ready := strings.TrimSpace(a.composeText) != ""
				if sendButton(c, "compose-send", ready).Clicked() && ready {
					a.sendComposed(a.composeText)
				}
			})
		})
	})
}

func (a *relayApp) recipientMenu(c *ui.Context, who string) {
	if who == "everyone" {
		who = "Everyone"
	}
	choice(c, "compose-to", "To "+who, func(m *ui.Menu) {
		for _, p := range a.peerOptions() {
			label := p
			if p == "@all" {
				label = "Everyone"
			}
			if m.Item(label).Radio(a.composeTo == p).Chosen() {
				a.composeTo = p
			}
		}
	})
}
