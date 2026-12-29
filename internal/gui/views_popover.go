//go:build !nogui

package gui

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/store"
)

func (a *relayApp) popoverView(c *ui.Context) {
	c.SetTheme(&a.theme)
	c.After(500 * time.Millisecond)
	a.refresh(false)

	if c.Shortcut(0, ui.KeyEscape) || c.Shortcut(ui.Cmd, ui.KeyW) {
		if a.flyout != nil {
			a.flyout.Close()
		}
	}
	if a.flyout != nil {
		c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	}

	c.Root().Background(ui.Transparent)
	root := ui.Column(c).Fill()
	switch {
	case c.Vibrancy():
		root.Background(ui.RGBA(22, 22, 23, 0.72))
	case runtime.GOOS == "windows":
		root.Background(colPanel)
	default:
		root.Background(colPanel).Radius(14).Border(1, ui.RGBA(255, 255, 255, 0.08)).Clip()
	}
	root.Children(func() {
		a.popHeader(c)
		q, asked := a.popShown()
		if asked {
			a.popQuestion(c, q)
		}
		a.popThread(c)
		ui.Row(c).FillWidth().Padding(4, 12, 12, 12).Gap(4).AlignItems(ui.Center).Children(func() {
			a.popComposer(c, q, asked)
		})
	})
	a.renderStatus(c)
}

func (a *relayApp) popHeader(c *ui.Context) {
	ui.Row(c).FillWidth().Height(48).Padding(0, 10, 0, 8).Gap(2).AlignItems(ui.Center).Children(func() {
		title := firstOf(a.activeRoom.Name, "Relay")
		b := ui.ButtonBase(c.Key("pop-room")).Height(30).Padding(0, 6, 0, 9).Gap(5).Radius(8).AlignItems(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0)).Shrink(1).MinWidth(0)
		if b.Hovered() {
			b.Background(colSelected)
		}
		b.Transition(fadeColors)
		b.Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(colText).Shrink(1).MinWidth(0).SingleLine()
			ui.Icon(c, icChevDown).Size(14, 14).TextColor(colMuted)
		})
		b.PopoverMenuButton(func(m *ui.Menu) {
			for i, r := range a.rooms {
				if i == 12 {
					break
				}
				it := m.Item(r.Meta.Name).ID(r.Meta.ID).Radio(r.Meta.ID == a.activeRoom.ID)
				if n := len(r.OpenQuestions); n > 0 {
					it.Trailing(itoa(n) + " for you")
				}
				if it.Chosen() {
					tab := a.tab
					a.selectRoom(r.Meta)
					a.tab = tab
				}
			}
		}, ui.PopoverMenuButtonOptions{Panel: menuPanel})
		ui.Spacer(c)
		activityStrip(c, "pop-strip", a.roomStamps(), 0, 0.9).Size(76, 20).Shrink(0).MarginRight(8).Tooltip("Activity in the last hour")
		ui.Row(c).Gap(4).PaddingRight(6).Children(func() {
			for i, p := range agentsOnly(a.peers) {
				if i == 4 {
					break
				}
				avatar(c, a.harnessOf(p.ID, p.Harness), p.ID, 20).Tooltip(p.ID)
			}
		})
		if iconButton(c, "pop-open", icExpand, "Open the window", false).Clicked() {
			a.tab = tabRoom
			a.openFullWindow()
		}
		iconButton(c, "pop-more", icMore, "More", false).PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("Settings").Chosen() {
				a.showSettings()
				a.openFullWindow()
			}
			if m.Item("Use as a window").Chosen() {
				a.switchMode("window")
			}
			if a.flyout != nil {
				m.Separator()
				if m.Item("Quit Relay").Chosen() {
					mygo.App.Quit()
				}
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: menuPanel})
	})
	hairline(c)
}

// waitingQuestion is a question and the room it was asked in.
type waitingQuestion struct {
	room store.RoomMeta
	ev   store.Event
}

func (q waitingQuestion) key() string { return q.room.ID + "#" + itoa(int(q.ev.Seq)) }

// popShown is the question the popover shows. It holds on to one while its
// answer is being written, whatever else arrives, moves up or gets answered,
// so that the words can't end up with another agent.
func (a *relayApp) popShown() (waitingQuestion, bool) {
	held := a.popHeld.ev.Seq != 0
	if held && strings.TrimSpace(*a.answerDraft(a.popHeld.room, a.popHeld.ev)) != "" {
		return a.popHeld, true
	}
	var first waitingQuestion
	for _, r := range a.rooms {
		for _, e := range r.OpenQuestions {
			q := waitingQuestion{r.Meta, e}
			if held && q.key() == a.popHeld.key() && a.popFocus == q.key() {
				return q, true
			}
			if first.ev.Seq == 0 {
				first = q
			}
		}
	}
	a.popHeld = first
	return first, first.ev.Seq != 0
}

func (a *relayApp) popQuestion(c *ui.Context, shown waitingQuestion) {
	room, q := shown.room, shown.ev
	row := ui.ButtonBase(c.Key("pop-q-"+room.ID+itoa(int(q.Seq)))).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Start).
		Background(colRaised).BorderWidth(0, 0, 1, 0).BorderColor(colLine).Tooltip("Open it in the window").
		Draw(func(p *ui.Painter, r ui.Rect) { paintWaiting(p, r, 0) })
	row.Children(func() {
		avatar(c, a.harnessIn(room.ID, q.From, q.FromHarness), q.From, 24)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, q.From+" asks in "+room.Name).FontSize(12.5).FontWeight(600).TextColor(colText).Grow(1).MinWidth(0).SingleLine()
				if n := a.openQuestionCount(); n > 1 {
					ui.Text(c, "1 of "+itoa(n)).FontSize(12).TextColor(colMuted).NoWrap()
				}
			})
			ui.Text(c, cleanPreview(q.Body, 260)).FontSize(12.5).LineHeight(1.42).TextColor(colBody).MaxLines(3)
			if a.popToRoom {
				ui.Row(c).PaddingTop(5).Children(func() {
					if pill(c, "pop-answer-now", icReply, "Answer "+q.From, pillPrimary).Clicked() {
						a.popToRoom, a.popFocus = false, shown.key()
					}
				})
			}
		})
	})
	if row.Clicked() {
		a.selectRoom(room)
		a.startReply(q)
		a.jump(q.Seq)
		a.openFullWindow()
	}
}

// popRoomField is popFocus while the person writes to the room.
const popRoomField = "room"

// popComposer answers the question on show, or writes to the room when the
// person began or chose that. An empty field they left goes back to answering.
func (a *relayApp) popComposer(c *ui.Context, q waitingQuestion, asked bool) {
	if asked && !a.popToRoom {
		if iconButton(c, "pop-to-room", icClose, "Message "+a.activeRoom.Name+" instead", false).Clicked() {
			a.popToRoom, a.popFocus = true, popRoomField
		}
		a.messageField(c, "pop-answer-"+q.key(), "Answer "+q.ev.From, a.answerDraft(q.room, q.ev), func(text string) bool {
			return a.answerQuestion(q.room, q.ev, text)
		}).FocusBind(&a.popFocus, q.key())
		return
	}
	a.messageField(c, "pop-compose", "Message "+a.activeRoom.Name, &a.popCompose, func(text string) bool {
		return a.post(a.activeRoom, "@all", store.KindMsg, 0, text)
	}).FocusBind(&a.popFocus, popRoomField)
	a.popToRoom = a.popFocus == popRoomField || strings.TrimSpace(a.popCompose) != ""
}

func (a *relayApp) popThread(c *ui.Context) {
	var recent []store.Event
	for i := len(a.events) - 1; i >= 0 && len(recent) < 30; i-- {
		if a.events[i].Type == store.EventTypeMsg {
			recent = append(recent, a.events[i])
		}
	}
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	if len(recent) == 0 {
		ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
			ui.Text(c, "No messages yet").FontSize(13).TextColor(colMuted)
		})
		return
	}
	a.popListState.Key = func(i int) any {
		if i >= 0 && i < len(recent) {
			return recent[i].Seq
		}
		return i
	}
	ui.List(c.Key("pop-list"), &a.popListState, len(recent), func(i int) {
		e := recent[i]
		row := ui.ButtonBase(c.Key("msg")).FillWidth().Padding(7, 8).Gap(10).Radius(9).AlignItems(ui.Start).
			Background(ui.RGBA(255, 255, 255, 0))
		if row.Hovered() {
			row.Background(colHover)
		}
		row.Transition(ui.ElementTransition{Colors: true, Duration: fadeColors.Duration, Enter: &ui.Motion{Y: 6}})
		row.Children(func() {
			avatar(c, a.harnessOf(e.From, e.FromHarness), e.From, 24)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					name := e.From
					if name == "human" {
						name = "You"
					}
					ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(colText).NoWrap()
					if label, _ := kindMeta(e.Kind); label != "" {
						ui.Text(c, label).FontSize(12).TextColor(colFaint).NoWrap()
					}
					ui.Spacer(c)
					ui.Text(c, clock(e.Timestamp)).FontSize(11.5).FontFeatures("tnum").TextColor(colFaint).NoWrap()
				})
				ui.Text(c, cleanPreview(e.Body, 220)).FontSize(12.5).LineHeight(1.42).TextColor(colMuted).MaxLines(2)
			})
		})
		if row.Clicked() {
			a.jump(e.Seq)
			a.openFullWindow()
		}
	}).Grow(1).FillWidth().Padding(8, 8, 4, 8).Label("Latest messages")
}
