//go:build !nogui

package gui

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/store"
)

const (
	sidebarW  = 232
	toolbarH  = 52
	sheetEdge = 8
)

func (a *relayApp) view(c *ui.Context) {
	c.SetTheme(&a.theme)
	c.After(400 * time.Millisecond)
	a.refresh(false)
	a.openPendingURL(c)
	a.shortcuts(c)

	vibrant := c.Vibrancy()
	if vibrant {
		c.Root().Background(colFrame.Alpha(0.92))
	} else {
		c.Root().Background(colFrame)
	}

	bar := c.TitleBar()
	row := ui.Row(c).Fill().AlignItems(ui.Stretch)
	shown := row.Animate("sidebar", b2f(!a.sidebarCollapsed), panelSlide)
	row.Children(func() {
		if w := sidebarW * shown; w > 0.5 {
			ui.Row(c.Key("sidebar-clip")).Width(w).Shrink(0).AlignItems(ui.Stretch).Clip().Children(func() {
				ui.Column(c).Width(sidebarW).Shrink(0).MarginLeft(w - sidebarW).FillHeight().Children(func() {
					a.renderSidebar(c)
				})
			})
		}
		sheet := ui.Column(c.Key("sheet")).Grow(1).MinWidth(0).Clip().Background(colPanel)
		if a.flush {
			// The window controls sit in the sheet's corner, so it runs to the edges.
			sheet.Radius(radiusCard*shown, 0, 0, radiusCard*shown)
		} else {
			sheet.Margin(sheetEdge, sheetEdge, sheetEdge, sheetEdge*(1-shown)).Radius(radiusCard).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.35)).
				DrawOver(func(p *ui.Painter, r ui.Rect) {
					p.Stroke(r, ui.RGBA(255, 255, 255, 0.06), radiusCard, 1)
				})
		}
		lead := 16 + (bar.Left+36)*(1-shown)
		sheet.Children(func() {
			switch a.tab {
			case tabRoom:
				a.renderRoom(c, lead)
			case tabSettings:
				a.renderSettings(c, lead)
			default:
				a.renderOverview(c, lead)
			}
		})
	})

	edge := float32(sheetEdge)
	if a.flush {
		edge = 0
	}
	left := bar.Left + 8
	if bar.Left == 0 {
		left = 12
	}
	if shown > 0.5 {
		left = max(left, sidebarW-28-6)
	} else if bar.Left > 0 {
		left = bar.Left + 14
	} else {
		left = 16
	}
	if iconButton(c, "sidebar-toggle", icSidebar, "Toggle sidebar", false).Absolute().Left(left).Top(edge + (toolbarH-28)/2).Clicked() {
		a.sidebarCollapsed = !a.sidebarCollapsed
	}

	if a.lastTab == tabSettings && a.tab != tabSettings {
		a.flushSettings()
	}
	a.lastTab = a.tab

	a.renderStatus(c)
	a.renderRoomPicker(c)
	a.renderMemorySetup(c)
}

func (a *relayApp) openPendingURL(c *ui.Context) {
	if a.pendingURL != "" {
		c.OpenURL(a.pendingURL)
		a.pendingURL = ""
	}
}

func (a *relayApp) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.roomPickerOpen = !a.roomPickerOpen
		a.roomPickerQuery, a.roomPickerIndex = "", 0
	}
	if c.Shortcut(ui.Cmd, ui.Key1) {
		a.tab = tabDashboard
	}
	if c.Shortcut(ui.Cmd, ui.Key2) {
		a.tab = tabRoom
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) || c.Shortcut(ui.Cmd, ui.Key3) {
		a.showSettings()
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) && a.tab == tabRoom {
		a.searchOpen = true
	}
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.roomPickerOpen:
			a.roomPickerOpen = false
		case a.onboardModalOpen:
			a.onboardModalOpen = false
		case a.searchOpen:
			a.searchOpen, a.searchQuery = false, ""
		case a.replyToSeq > 0:
			a.endReply()
		case a.selectedPeer != "" || a.kindFilter != "":
			a.selectedPeer, a.kindFilter = "", ""
		}
	}
	if a.mainWin != nil {
		c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	}
}

func (a *relayApp) showSettings() {
	a.tab = tabSettings
	a.refreshDesktopStatus()
}

func (a *relayApp) renderSidebar(c *ui.Context) {
	var live, idle []store.RoomSummary
	for _, r := range a.rooms {
		if len(agentsOnly(r.Peers)) > 0 || len(r.OpenQuestions) > 0 {
			live = append(live, r)
		} else {
			idle = append(idle, r)
		}
	}
	// By name, so a room keeps its place while agents talk.
	slices.SortFunc(live, func(x, y store.RoomSummary) int {
		return strings.Compare(strings.ToLower(x.Meta.Name), strings.ToLower(y.Meta.Name))
	})
	latestFirst(idle)

	top := ui.Row(c).Height(toolbarH+sheetEdge).FillWidth().Padding(0, 0, sheetEdge, 12).Gap(7).AlignItems(ui.Center).Shrink(0).DragWindow()
	if a.flush && c.TitleBar().Left == 0 {
		top.Children(func() {
			relayMark(c, 22)
			ui.Text(c, "Relay").FontSize(14).FontWeight(600).TextColor(colText)
		})
	}

	ui.Column(c).FillWidth().Padding(0, 8).Gap(1).Children(func() {
		if a.navRow(c, "nav-search", icSearch, "Go to room", false, func() { keycap(c, shortcutLabel("K")) }).Clicked() {
			a.roomPickerOpen = true
			a.roomPickerQuery, a.roomPickerIndex = "", 0
		}
		if a.navRow(c, "nav-overview", icOverview, "Overview", a.tab == tabDashboard, func() {
			if n := a.openQuestionCount(); n > 0 {
				countBadge(c, itoa(n))
			}
		}).Clicked() {
			a.tab = tabDashboard
		}
	})

	ui.Scroll(c.Key("sidebar-scroll")).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(18, 8, 12, 8).Gap(1).Children(func() {
			ui.Box(c).Padding(0, 0, 5, 9).Children(func() { sectionLabel(c, "Rooms") })
			if len(live) == 0 {
				ui.Text(c, "No agents are connected.").FontSize(12.5).TextColor(colFaint).Padding(3, 9)
			}
			for _, r := range live {
				a.roomRow(c, r, false)
			}
			if len(idle) == 0 {
				return
			}
			ui.Box(c).Height(14)
			head := ui.ButtonBase(c.Key("idle-toggle")).FillWidth().Height(24).Padding(0, 9).Gap(4).AlignItems(ui.Center).
				Expanded(a.idleRoomsOpen)
			head.Children(func() {
				col := colFaint
				if head.Hovered() {
					col = colMuted
				}
				ui.Text(c, "Quiet").FontSize(12).FontWeight(500).TextColor(col)
				turn := head.Spring("turn", b2f(a.idleRoomsOpen), ui.SpringOptions{Stiffness: 320, Damping: 30})
				ui.Icon(c, icChevRight).Size(13, 13).TextColor(col).Rotate(90 * turn)
				ui.Spacer(c)
				if !a.idleRoomsOpen {
					ui.Text(c, itoa(len(idle))).FontSize(11.5).FontFeatures("tnum").TextColor(colFaint)
				}
			})
			if head.Clicked() {
				a.idleRoomsOpen = !a.idleRoomsOpen
			}
			if a.idleRoomsOpen {
				for _, r := range idle {
					a.roomRow(c, r, true)
				}
			}
		})
	})

	ui.Column(c).FillWidth().Padding(6, 8, 0, 8).Children(func() {
		if a.navRow(c, "nav-settings", icSettings, "Settings", a.tab == tabSettings, nil).Clicked() {
			a.showSettings()
		}
	})
	// Every room's last hour, along the window's lower edge.
	var all []time.Time
	for _, r := range a.rooms {
		all = append(all, r.RecentTimestamps...)
	}
	activityStrip(c, "skyline", all, 0, 0.55).FillWidth().Height(34).Shrink(0)
}

func (a *relayApp) navRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, trailing func()) ui.Element {
	row := ui.ButtonBase(c.Key(key)).FillWidth().Height(30).Padding(0, 9).Gap(9).Radius(radiusRow).
		AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0)).AccessSelected(on)
	fg := colBody
	if on {
		fg = colText
		row.Background(colSelected)
	} else if row.Hovered() {
		row.Background(colHover)
	}
	row.Transition(fadeColors)
	hover := row.Spring("hover", b2f(row.Hovered()), ui.SpringOptions{Stiffness: 260, Damping: 22})
	row.Children(func() {
		ic := ui.Icon(c, icon).Size(16, 16).TextColor(colMuted)
		if on {
			ic.TextColor(colRelay)
		}
		if icon == icSettings {
			ic.Rotate(40 * hover)
		}
		ui.Text(c, label).FontSize(13).FontWeight(weightIf(on, 550, 450)).TextColor(fg).Grow(1).SingleLine()
		if trailing != nil {
			trailing()
		}
	})
	return row
}

func (a *relayApp) roomRow(c *ui.Context, r store.RoomSummary, quiet bool) {
	on := a.tab == tabRoom && a.activeRoom.ID == r.Meta.ID
	row := ui.ButtonBase(c.Key("room-"+r.Meta.ID)).FillWidth().Height(30).Padding(0, 7, 0, 9).Gap(8).
		Radius(radiusRow).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0)).AccessSelected(on)
	if on {
		row.Background(colSelected)
	} else if row.Hovered() {
		row.Background(colHover)
	}
	row.Transition(fadeColors)
	row.Children(func() {
		fg := colBody
		switch {
		case on:
			fg = colText
		case quiet:
			fg = colMuted
		}
		ui.Text(c, r.Meta.Name).FontSize(13).FontWeight(weightIf(on, 550, 450)).TextColor(fg).Grow(1).MinWidth(0).SingleLine()
		a.roomMarks(c, r)
		if n := len(r.OpenQuestions); n > 0 {
			countBadge(c, itoa(n))
		}
	})
	if row.Clicked() {
		a.selectRoom(r.Meta)
	}
}

// roomMarks are the agents in a room as bare logos, for the sidebar.
func (a *relayApp) roomMarks(c *ui.Context, r store.RoomSummary) {
	peers := agentsOnly(r.Peers)
	if len(peers) == 0 {
		return
	}
	const limit = 4
	ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).PaddingRight(2).Children(func() {
		for i, p := range peers {
			if i == limit {
				ui.Text(c, "+"+itoa(len(peers)-limit)).FontSize(11).TextColor(colFaint)
				break
			}
			mark(c, a.harnessIn(r.Meta.ID, p.ID, p.Harness), p.ID, 14)
		}
	})
}

func (a *relayApp) roomAvatars(c *ui.Context, r store.RoomSummary, size float32, limit int) {
	peers := agentsOnly(r.Peers)
	if len(peers) == 0 {
		return
	}
	ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
		for i, p := range peers {
			if i == limit {
				ui.Text(c, "+"+itoa(len(peers)-limit)).FontSize(11).TextColor(colMuted).MarginLeft(1)
				break
			}
			avatar(c, a.harnessIn(r.Meta.ID, p.ID, p.Harness), p.ID, size)
		}
	})
}

// toolbar is the top band every screen shares; the window drags by it.
func toolbar(c *ui.Context, lead float32, fn func()) ui.Element {
	bar := ui.Row(c.Key("toolbar")).FillWidth().Height(toolbarH).Shrink(0).
		Padding(0, max(12, c.TitleBar().Right+8), 0, lead).Gap(10).AlignItems(ui.Center).DragWindow()
	bar.Children(fn)
	return bar
}

func (a *relayApp) renderStatus(c *ui.Context) {
	msg, isErr := a.currentStatus()
	ui.Row(c.Key("status-layer")).Absolute().Left(0).Right(0).Bottom(26).Justify(ui.Center).PassThrough().ChildExit(ui.Motion{Y: 6}).Children(func() {
		if msg == "" {
			return
		}
		pillBox := ui.Row(c.Key("status")).Height(32).Padding(0, 14).Gap(8).Radius(16).AlignItems(ui.Center).
			Background(colMenu).Border(1, ui.RGBA(255, 255, 255, 0.08)).
			Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.5)).
			Transition(riseIn).Role(ui.RoleStatus)
		pillBox.Children(func() {
			ic, col := icDone, colRelay
			if isErr {
				ic, col = icInfo, colDanger
			}
			ui.Icon(c, ic).Size(14, 14).TextColor(col)
			ui.Text(c, msg).FontSize(12.5).TextColor(colText).NoWrap()
		})
	})
}

func (a *relayApp) pickerRooms() []store.RoomSummary {
	q := strings.ToLower(strings.TrimSpace(a.roomPickerQuery))
	var out []store.RoomSummary
	for _, r := range a.rooms {
		if q == "" || strings.Contains(strings.ToLower(r.Meta.Name+" "+r.Meta.ID+" "+r.Meta.Dir), q) {
			out = append(out, r)
		}
	}
	return out
}

func (a *relayApp) renderRoomPicker(c *ui.Context) {
	if !a.roomPickerOpen {
		return
	}
	ui.DialogBase(c.Key("room-picker"), &a.roomPickerOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.35)).AlignItems(ui.Center).Justify(ui.Start).Padding(96, 0, 0, 0)
		panel.Column().Width(520).Radius(14).Background(colMenu).Clip().
			Border(1, ui.RGBA(255, 255, 255, 0.09)).
			Shadow(0, 24, 64, -8, ui.RGBA(0, 0, 0, 0.6)).Label("Go to room")
		rooms := a.pickerRooms()
		a.roomPickerIndex = max(0, min(a.roomPickerIndex, len(rooms)-1))
		ui.Row(c).FillWidth().Height(48).Padding(0, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icSearch).Size(16, 16).TextColor(colMuted)
			in := ui.TextInputBase(c.Key("picker-query"), &a.roomPickerQuery).Placeholder("Go to room").
				PlaceholderColor(colFaint).FontSize(15).Grow(1).AutoFocus().Label("Room name or folder")
			in.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyDown:
					a.roomPickerIndex++
				case ui.KeyUp:
					a.roomPickerIndex--
				default:
					return false
				}
				return true
			})
			if in.Changed() {
				a.roomPickerIndex = 0
			}
			if in.Submitted() && len(rooms) > 0 {
				a.selectRoom(rooms[a.roomPickerIndex].Meta)
			}
		})
		hairline(c)
		ui.Scroll(c.Key("picker-scroll")).FillWidth().MaxHeight(360).Children(func() {
			ui.Column(c).FillWidth().Padding(6).Gap(1).Children(func() {
				if len(rooms) == 0 {
					ui.Text(c, "No room matches that.").FontSize(13).TextColor(colMuted).Padding(10)
				}
				for i, r := range rooms {
					a.pickerRow(c, r, i)
				}
			})
		})
	})
}

func (a *relayApp) pickerRow(c *ui.Context, r store.RoomSummary, i int) {
	on := i == a.roomPickerIndex
	row := ui.ButtonBase(c.Key("pick-"+r.Meta.ID)).FillWidth().Height(40).Padding(0, 10).Gap(10).Radius(8).AlignItems(ui.Center)
	if on {
		row.Background(colSelected).ScrollIntoView()
	} else if row.Hovered() {
		row.Background(colHover)
	}
	row.Children(func() {
		ui.Text(c, r.Meta.Name).FontSize(13.5).FontWeight(500).TextColor(colText).NoWrap()
		dirColor := colFaint
		if on {
			dirColor = colMuted
		}
		ui.Text(c, shortDir(r.Meta.Dir)).FontSize(12.5).TextColor(dirColor).Grow(1).MinWidth(0).SingleLine()
		if n := len(r.OpenQuestions); n > 0 {
			countBadge(c, itoa(n))
		}
		if len(agentsOnly(r.Peers)) > 0 {
			a.roomAvatars(c, r, 18, 4)
		} else {
			ui.Text(c, relativeTime(lastWord(r))).FontSize(12).TextColor(colFaint).NoWrap()
		}
	})
	if row.Clicked() {
		a.selectRoom(r.Meta)
	}
}

func (a *relayApp) renderMemorySetup(c *ui.Context) {
	if !a.onboardModalOpen {
		return
	}
	ui.DialogBase(c.Key("memory-setup"), &a.onboardModalOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Column().Width(460).Padding(22).Gap(14).Radius(16).Background(colMenu).
			Border(1, ui.RGBA(255, 255, 255, 0.09)).
			Shadow(0, 24, 64, -8, ui.RGBA(0, 0, 0, 0.6)).Label("Shared memory")
		ui.Text(c, "Share notes between agents").FontSize(16).FontWeight(600).TextColor(colText)
		ui.Text(c, "Relay can show every agent the notes you already keep, such as CLAUDE.md and AGENTS.md. It never edits those files.").
			FontSize(13).LineHeight(1.5).TextColor(colBody)
		if n := len(a.memDetected); n > 0 {
			ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(radiusField).Background(ui.RGBA(0, 0, 0, 0.2)).Children(func() {
				for i, src := range a.memDetected {
					if i == 5 {
						ui.Textf(c, "and %d more", n-5).FontSize(12.5).TextColor(colFaint)
						break
					}
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						ui.Text(c, src.Name).FontSize(12.5).TextColor(colText).NoWrap()
						ui.Text(c, shortDir(src.Path)).FontSize(12.5).TextColor(colFaint).Grow(1).MinWidth(0).SingleLine()
					})
				}
			})
		}
		preset := func(key, title, hint, value string) {
			row := ui.ButtonBase(c.Key(key)).FillWidth().Padding(10, 12).Gap(10).Radius(10).AlignItems(ui.Center).Background(colField)
			if row.Hovered() {
				row.Background(ui.RGBA(255, 255, 255, 0.09))
			}
			row.Transition(fadeColors)
			row.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(550).TextColor(colText)
					ui.Text(c, hint).FontSize(12.5).TextColor(colMuted)
				})
				ui.Icon(c, icChevRight).Size(15, 15).TextColor(colFaint)
			})
			if row.Clicked() {
				a.applyMemoryOnboarding(value)
			}
		}
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			preset("mem-both", "Read my notes and add new ones to Relay", "Recommended", "bridge+relay")
			preset("mem-read", "Only read my notes", "Agents can't save new ones", "bridge-ro")
			preset("mem-relay", "Only use Relay's own notes", "My files stay out of it", "relay-md")
		})
		ui.Row(c).FillWidth().Gap(4).Children(func() {
			if pill(c, "mem-off", nil, "Turn off", pillQuiet).Clicked() {
				a.applyMemoryOnboarding("disabled")
			}
			ui.Spacer(c)
			if pill(c, "mem-later", nil, "Not now", pillRaised).Clicked() {
				a.onboardModalOpen = false
			}
		})
	})
}
