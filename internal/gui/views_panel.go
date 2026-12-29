//go:build !nogui

package gui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/store"
)

func (a *relayApp) renderPanel(c *ui.Context) {
	ui.Scroll(c.Key("panel-scroll")).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(16, 14, 24, 16).Gap(24).Children(func() {
			a.panelAgents(c)
			a.panelClaims(c)
			a.panelPins(c)
			a.panelNotes(c)
			a.panelMinamo(c)
		})
	})
}

func panelSection(c *ui.Context, key, title, addLabel string, add func(), fn func()) {
	ui.Column(c.Key(key)).FillWidth().Gap(7).Children(func() {
		ui.Row(c).FillWidth().Height(22).AlignItems(ui.Center).Children(func() {
			sectionLabel(c, title)
			ui.Spacer(c)
			if add != nil && iconButton(c, key+"-add", icPlus, addLabel, false).Size(22, 22).Clicked() {
				add()
			}
		})
		fn()
	})
}

func quietLine(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12.5).TextColor(colFaint)
}

// peerStatus words a peer's state; Ready means it answers at once.
func peerStatus(p store.Peer) (label string, col ui.Color) {
	switch p.Status {
	case store.StatusWaiting:
		return "Ready", colRelay
	case store.StatusIdle:
		return "Idle", colFaint
	case store.StatusPinged:
		return "No answer", colDanger
	}
	return "Working", colMuted
}

func (a *relayApp) panelAgents(c *ui.Context) {
	panelSection(c, "agents", "Agents", "", nil, func() {
		peers := agentsOnly(a.peers)
		if len(peers) == 0 {
			quietLine(c, "Nobody is here right now.")
		}
		claims := a.claimsByOwner()
		for _, p := range peers {
			on := a.selectedPeer == p.ID
			row := ui.ButtonBase(c.Key("agent-"+p.ID)).AlignSelf(ui.Stretch).Padding(6, 8).Margin(0, -8).Gap(10).Radius(radiusField).
				AlignItems(ui.Start).Justify(ui.Start).Background(ui.RGBA(255, 255, 255, 0)).
				AccessSelected(on).Label("Only show " + p.ID).Tooltip("Only show " + p.ID)
			if on {
				row.Background(colSelected)
			} else if row.Hovered() {
				row.Background(colHover)
			}
			row.Transition(fadeColors)
			row.Children(func() {
				avatar(c, a.harnessOf(p.ID, p.Harness), p.ID, 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, p.ID).FontSize(13).FontWeight(600).TextColor(colText).Shrink(1).MinWidth(0).SingleLine()
						ui.Spacer(c)
						label, col := peerStatus(p)
						ui.Text(c, label).FontSize(12).TextColor(col).NoWrap()
					})
					if p.Role != "" {
						ui.Text(c, p.Role).FontSize(12.5).LineHeight(1.35).TextColor(colMuted).MaxLines(2)
					}
					about := p.Model
					if n := claims[p.ID]; n > 0 {
						files := itoa(n) + " claimed files"
						if n == 1 {
							files = "1 claimed file"
						}
						about = strings.Trim(about+", "+files, ", ")
					}
					if about != "" {
						ui.Text(c, about).FontSize(12).TextColor(colFaint).FillWidth().SingleLine()
					}
				})
				if p.RexBlock != "" {
					if iconButton(c, "pane", icTerminal, "Show its terminal", false).Clicked() {
						a.focusRexPane(p.RexBlock)
					}
				}
			})
			if row.Clicked() {
				a.selectedPeer = p.ID
				if on {
					a.selectedPeer = ""
				}
			}
		}
	})
}

func (a *relayApp) panelClaims(c *ui.Context) {
	if len(a.claims) == 0 {
		return
	}
	panelSection(c, "claims", "Claimed files", "", nil, func() {
		for _, cl := range a.claims {
			ui.Row(c.Key("claim-" + cl.Path)).FillWidth().Gap(8).AlignItems(ui.Start).PaddingY(2).Children(func() {
				avatar(c, a.harnessOf(cl.Owner, cl.OwnerHarness), cl.Owner, 18).Tooltip(cl.Owner)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, shortPath(cl.Path)).FontSize(12.5).TextColor(colBody).FillWidth().SingleLine().Tooltip(cl.Path)
					if cl.Note != "" {
						ui.Text(c, cl.Note).FontSize(12).TextColor(colFaint).MaxLines(2)
					}
				})
			})
		}
	})
}

func formField(c *ui.Context, key, hint string, value *string) ui.Element {
	in := ui.TextInputBase(c.Key(key), value).FillWidth().Height(30).Padding(0, 10).Radius(8).
		Background(colField).Placeholder(hint).PlaceholderColor(colFaint).Label(hint)
	return in
}

func (a *relayApp) panelPins(c *ui.Context) {
	panelSection(c, "pins", "Pinned", "Pin something", func() { a.pinFormOpen = !a.pinFormOpen }, func() {
		if len(a.pins) == 0 && !a.pinFormOpen {
			quietLine(c, "Pins are shown to every agent that joins.")
		}
		for _, p := range a.pins {
			row := ui.Column(c.Key("pin-" + p.Key)).FillWidth().Gap(2).PaddingY(3)
			row.Children(func() {
				ui.Row(c).FillWidth().Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, p.Key).FontSize(12.5).FontWeight(600).TextColor(colText).Grow(1).MinWidth(0).SingleLine()
					if row.Hovered() || row.FocusWithin() {
						if iconButton(c, "unpin", icClose, "Remove pin", false).Size(20, 20).Clicked() {
							a.deletePin(p.Key)
						}
					}
				})
				ui.Text(c, p.Value).FontSize(12.5).LineHeight(1.45).TextColor(colMuted).MaxLines(5).Selectable()
			})
		}
		if a.pinFormOpen {
			ui.Column(c.Key("pin-form")).FillWidth().Gap(6).PaddingTop(4).Children(func() {
				formField(c, "pin-key", "Name", &a.pinKey).AutoFocus()
				if formField(c, "pin-val", "What everyone should know", &a.pinVal).Submitted() {
					a.savePin()
				}
				a.formButtons(c, "Pin", a.savePin, &a.pinFormOpen)
			})
		}
	})
}

func (a *relayApp) formButtons(c *ui.Context, label string, save func(), open *bool) {
	ui.Row(c).FillWidth().Gap(4).PaddingTop(2).Justify(ui.End).Children(func() {
		if pill(c, "cancel", nil, "Cancel", pillQuiet).Clicked() {
			*open = false
		}
		if pill(c, "save", nil, label, pillRaised).Clicked() {
			save()
		}
	})
}

func (a *relayApp) panelNotes(c *ui.Context) {
	panelSection(c, "notes", "Shared notes", "Write a note", func() { a.noteFormOpen = !a.noteFormOpen }, func() {
		if a.noteFormOpen {
			ui.Column(c.Key("note-form")).FillWidth().Gap(6).PaddingBottom(6).Children(func() {
				formField(c, "note-title", "Title", &a.memTitle).AutoFocus()
				ui.TextAreaBase(c.Key("note-body"), &a.memBody).Lines(3, 10).FillWidth().Padding(7, 10).Radius(8).
					Background(colField).LineHeight(1.4).Placeholder("Note").PlaceholderColor(colFaint).Label("Note")
				formField(c, "note-tags", "Tags, separated by commas", &a.memTags)
				a.formButtons(c, "Save note", a.saveMemoryNote, &a.noteFormOpen)
			})
		}
		if len(a.memNotes) > 4 || a.memQuery != "" {
			prev := a.memQuery
			field(c, "note-search").FillWidth().Height(28).Children(func() {
				ui.Icon(c, icSearch).Size(13, 13).TextColor(colFaint)
				ui.TextInputBase(c.Key("note-query"), &a.memQuery).Placeholder("Find a note").
					PlaceholderColor(colFaint).Grow(1).FontSize(12.5).Label("Find a note")
			})
			if a.memQuery != prev {
				a.refresh(true)
			}
		}
		if len(a.memNotes) == 0 {
			if a.memQuery != "" {
				quietLine(c, "No note matches that.")
			} else if !a.noteFormOpen {
				quietLine(c, "Decisions worth keeping go here.")
			}
		}
		for i, n := range a.memNotes {
			if i == 12 && a.memQuery == "" {
				quietLine(c, "Search to see the other "+itoa(len(a.memNotes)-i)+".")
				break
			}
			ui.Column(c.Key("note-" + n.Source + n.ID)).FillWidth().Gap(2).PaddingY(3).Children(func() {
				ui.Text(c, n.Title).FontSize(12.5).FontWeight(600).TextColor(colText).FillWidth().SingleLine()
				ui.Text(c, cleanPreview(firstOf(n.Summary, n.Body), 160)).FontSize(12.5).LineHeight(1.4).
					TextColor(colMuted).MaxLines(2)
			})
		}
	})
}

// panelMinamo shows what this room has on Minamo, once it has something.
func (a *relayApp) panelMinamo(c *ui.Context) {
	rs := a.minamoRoom
	if rs.BoardID == "" && rs.PageID == "" {
		return
	}
	panelSection(c, "minamo", "Minamo", "", nil, func() {
		line := func(name, state string, col ui.Color) {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(12.5).TextColor(colBody).Grow(1)
				ui.Text(c, state).FontSize(12).TextColor(col).NoWrap()
			})
		}
		if rs.BoardID != "" {
			if rs.BoardState == "live" {
				line("Board", "Live", colRelay)
			} else {
				line("Board", "Ended", colFaint)
			}
		}
		if rs.PageID != "" {
			line("Page", "Version "+itoa(rs.PageVersion), colFaint)
		}
	})
}
