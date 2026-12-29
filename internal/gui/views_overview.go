//go:build !nogui

package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/icyberon/relay/internal/store"
)

const (
	readable = 760
	stripW   = 148
	// bleed lets a row's hover reach past the column, text staying aligned.
	bleed = 12
)

func (a *relayApp) renderOverview(c *ui.Context, lead float32) {
	toolbar(c, lead, func() {
		ui.Text(c, "Overview").FontSize(14).FontWeight(600).TextColor(colText)
	})
	ui.Scroll(c.Key("overview-scroll")).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(14, 28, 40, 28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(readable).Gap(30).Children(func() {
				a.overviewQuestions(c)
				a.overviewRooms(c)
				a.overviewQuiet(c)
			})
		})
	})
}

func (a *relayApp) overviewQuestions(c *ui.Context) {
	if a.openQuestionCount() == 0 {
		return
	}
	ui.Column(c.Key("ov-needs")).FillWidth().Gap(10).Children(func() {
		heading(c, "Waiting for you", nil)
		for _, r := range a.rooms {
			for _, q := range r.OpenQuestions {
				a.questionCard(c, r.Meta, q)
			}
		}
	})
}

func (a *relayApp) answerDraft(room store.RoomMeta, q store.Event) *string {
	key := room.ID + "#" + itoa(int(q.Seq))
	if a.answers[key] == nil {
		a.answers[key] = new(string)
	}
	return a.answers[key]
}

func (a *relayApp) questionCard(c *ui.Context, room store.RoomMeta, q store.Event) {
	key := room.ID + "#" + itoa(int(q.Seq))
	draft := a.answerDraft(room, q)
	box := ui.Column(c.Key("q-"+key)).FillWidth().Radius(radiusCard).Background(colRaised).Padding(14, 16, 12, 16).Gap(10).
		InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, 0.05)).Transition(riseIn).
		Draw(func(p *ui.Painter, r ui.Rect) { paintWaiting(p, r, radiusCard) })
	box.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			avatar(c, a.harnessIn(room.ID, q.From, q.FromHarness), q.From, 24)
			ui.Text(c, q.From).FontSize(13).FontWeight(600).TextColor(colText).NoWrap()
			ui.Text(c, "in "+room.Name).FontSize(13).TextColor(colMuted).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, relativeTime(q.Timestamp)).FontSize(12).TextColor(colFaint).NoWrap()
		})
		body, cut := foldMarkdown(q.Body)
		markdown.View(c.Key("body"), body, &a.mdOpts)
		if cut {
			if pill(c, "open", nil, "Read it all in the room", pillQuiet).Clicked() {
				a.selectRoom(room)
				a.jump(q.Seq)
			}
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.End).PaddingTop(2).Children(func() {
			a.messageField(c, "answer", "Answer "+q.From, draft, func(text string) bool {
				return a.answerQuestion(room, q, text)
			})
		})
	})
}

func (a *relayApp) answerQuestion(room store.RoomMeta, q store.Event, text string) bool {
	if !a.post(room, q.From, store.KindAnswer, q.Seq, text) {
		return false
	}
	delete(a.answers, room.ID+"#"+itoa(int(q.Seq)))
	a.setStatus("Answer sent to "+q.From, false)
	return true
}

func heading(c *ui.Context, text string, trailing func()) {
	ui.Row(c).FillWidth().Height(28).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(15).FontWeight(600).TextColor(colText).Role(ui.RoleHeading)
		ui.Spacer(c)
		if trailing != nil {
			trailing()
		}
	})
}

func (a *relayApp) overviewRooms(c *ui.Context) {
	ui.Column(c.Key("ov-rooms")).FillWidth().Gap(4).Children(func() {
		heading(c, "Rooms", func() {
			ui.Text(c, "Last hour").FontSize(12).TextColor(colFaint).PaddingRight(64)
		})
		var live []store.RoomSummary
		for _, r := range a.rooms {
			if len(agentsOnly(r.Peers)) > 0 {
				live = append(live, r)
			}
		}
		latestFirst(live)
		peak := activityPeak(live, time.Now(), stripW/6)
		for _, r := range live {
			a.overviewRow(c, r, peak)
		}
		if len(live) == 0 {
			ui.Column(c).FillWidth().Padding(18, 0).Gap(8).Children(func() {
				ui.Text(c, "No agents are connected right now.").FontSize(13.5).TextColor(colBody)
				ui.Text(c, "Ask one to join: relay join --dir . --name claude").FontSize(12.5).Font("monospace").TextColor(colMuted).Selectable()
			})
		}
	})
}

func (a *relayApp) overviewRow(c *ui.Context, r store.RoomSummary, peak float32) {
	row := ui.ButtonBase(c.Key("ov-"+r.Meta.ID)).AlignSelf(ui.Stretch).Padding(11, bleed).Margin(0, -bleed).Gap(14).Radius(10).
		AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0))
	if row.Hovered() {
		row.Background(colHover)
	}
	row.Transition(fadeColors)
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
				ui.Text(c, r.Meta.Name).FontSize(14).FontWeight(600).TextColor(colText).NoWrap()
				a.roomAvatars(c, r, 20, 6)
			})
			last := "No messages yet"
			if e := r.LastMessage; e != nil {
				who := e.From
				if who == "human" {
					who = "You"
				}
				last = who + ": " + cleanPreview(e.Body, 160)
			}
			ui.Text(c, last).FontSize(13).TextColor(colMuted).FillWidth().SingleLine()
		})
		activityStrip(c, "strip", r.RecentTimestamps, peak, 0.9).Size(stripW, 32).Shrink(0)
		ui.Row(c).Width(50).Shrink(0).Justify(ui.End).Children(func() {
			ui.Text(c, relativeTime(lastWord(r))).FontSize(12).FontFeatures("tnum").TextColor(colFaint).NoWrap()
		})
	})
	if row.Clicked() {
		a.selectRoom(r.Meta)
	}
}

func (a *relayApp) overviewQuiet(c *ui.Context) {
	var quiet []store.RoomSummary
	for _, r := range a.rooms {
		if len(agentsOnly(r.Peers)) == 0 {
			quiet = append(quiet, r)
		}
	}
	if len(quiet) == 0 {
		return
	}
	latestFirst(quiet)
	ui.Column(c.Key("ov-quiet")).FillWidth().Gap(2).Children(func() {
		heading(c, "Quiet", func() {
			b := pill(c, "clean", icTrash, "Clean up", pillQuiet).MarginRight(-12).
				Tooltip("Removes rooms with no activity for " + optionLabel(cleanWindows, a.setCleanWindow))
			if b.Clicked() {
				a.runCleanStale()
			}
		})
		for _, r := range quiet {
			row := ui.ButtonBase(c.Key("quiet-"+r.Meta.ID)).AlignSelf(ui.Stretch).Height(34).Padding(0, bleed).Margin(0, -bleed).Gap(12).
				Radius(radiusRow).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0))
			if row.Hovered() {
				row.Background(colHover)
			}
			row.Transition(fadeColors)
			row.Children(func() {
				ui.Text(c, r.Meta.Name).FontSize(13).FontWeight(500).TextColor(colBody).NoWrap()
				ui.Text(c, shortDir(r.Meta.Dir)).FontSize(12.5).TextColor(colFaint).Grow(1).MinWidth(0).SingleLine()
				ui.Text(c, relativeTime(lastWord(r))).FontSize(12).FontFeatures("tnum").TextColor(colFaint).NoWrap()
			})
			if row.Clicked() {
				a.selectRoom(r.Meta)
			}
		}
	})
}
