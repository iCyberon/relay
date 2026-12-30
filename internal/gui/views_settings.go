//go:build !nogui

package gui

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/buildinfo"
	"github.com/icyberon/relay/internal/desktop"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/store"
)

func (a *relayApp) renderSettings(c *ui.Context, lead float32) {
	toolbar(c, lead, func() {
		ui.Text(c, "Settings").FontSize(14).FontWeight(600).TextColor(colText)
	})
	ui.Scroll(c.Key("settings-scroll")).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(14, 28, 40, 28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(620).Gap(28).Children(func() {
				a.settingsGeneral(c)
				a.settingsNotes(c)
				a.settingsMinamo(c)
				a.settingsAbout(c)
			})
		})
	})
}

func settingsGroup(c *ui.Context, title string, fn func(row func(label, hint string, control func()))) {
	ui.Column(c.Key("set-" + title)).FillWidth().Gap(9).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(colText).Role(ui.RoleHeading)
		first := true
		card(c, "card").FillWidth().Children(func() {
			fn(func(label, hint string, control func()) {
				if !first {
					ui.Box(c).Height(1).FillWidth().PaddingX(14).Children(func() {
						ui.Box(c).Fill().Background(colLine)
					})
				}
				first = false
				ui.Row(c.Key("row-"+label)).FillWidth().MinHeight(46).Padding(8, 14).Gap(18).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(colText)
						if hint != "" {
							ui.Text(c, hint).FontSize(12.5).LineHeight(1.35).TextColor(colMuted)
						}
					})
					control()
				})
			})
		})
	})
}

func (a *relayApp) optionMenu(c *ui.Context, key, value string, opts []option, pick func(string)) {
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 7, 0, 11).Gap(6).Radius(8).Shrink(0).AlignItems(ui.Center).
		Background(ui.Hex("#303033"))
	if b.Hovered() {
		b.Background(ui.Hex("#38383B"))
	}
	b.Transition(fadeColors)
	b.Children(func() {
		ui.Text(c, optionLabel(opts, value)).FontSize(12.5).FontWeight(500).TextColor(colText).NoWrap()
		ui.Icon(c, icUpDown).Size(13, 13).TextColor(colMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, o := range opts {
			if m.Item(o.label).Radio(o.value == value).Chosen() && o.value != value {
				pick(o.value)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: menuPanel})
}

func (a *relayApp) changeConfig(msg string, fn func(cfg *store.StoreConfig)) {
	cfg := a.st.LoadConfig()
	fn(&cfg)
	a.saveConfig(cfg, msg)
}

func toggle(c *ui.Context, key, label string, value bool) (bool, bool) {
	v := value
	ui.Switch(c.Key(key), &v).Label(label)
	return v, v != value
}

func (a *relayApp) settingsGeneral(c *ui.Context) {
	settingsGroup(c, "General", func(row func(string, string, func())) {
		row("Show Relay as", "", func() {
			idx := 0
			if a.mode == "menubar" {
				idx = 1
			}
			if segments(c, "Show Relay as", &idx, "Window", "Menu bar") {
				a.switchMode([]string{"window", "menubar"}[idx])
			}
		})
		row("Typing relay opens", "Automatic picks the terminal view inside a terminal, this app elsewhere.", func() {
			modes := []string{"auto", "tui", "gui"}
			idx := 0
			for i, m := range modes {
				if store.NormalizeLaunchDefault(a.storeCfg.GUI.LaunchDefault) == m {
					idx = i
				}
			}
			if segments(c, "Typing relay opens", &idx, "Automatic", "Terminal", "App") {
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.GUI.LaunchDefault = modes[idx] })
			}
		})
		row("Clean up old rooms automatically", "", func() {
			if v, changed := toggle(c, "auto-clean", "Clean up old rooms automatically", a.storeCfg.AutoClean); changed {
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.AutoClean = v })
			}
		})
		row("A room is old after", "", func() {
			a.optionMenu(c, "clean-window", a.setCleanWindow, cleanWindows, func(v string) {
				a.setCleanWindow = v
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.CleanOlderThan = v })
			})
			if pill(c, "clean-now", nil, "Clean up now", pillRaised).Clicked() {
				a.runCleanStale()
			}
		})
		label, hint := desktopSettingText(a.desktopStatus, a.desktopBusy)
		row(label, hint, func() {
			if a.desktopStatus.Installed {
				btnLabel := "Update"
				if a.desktopStatus.UpToDate {
					btnLabel = "Reinstall"
				}
				if pill(c, "desktop-install", nil, btnLabel, pillRaised).Disabled(a.desktopBusy).Clicked() {
					a.runDesktopAction(true)
				}
				if pill(c, "desktop-remove", nil, "Remove", pillQuiet).Disabled(a.desktopBusy).Clicked() {
					a.runDesktopAction(false)
				}
			} else {
				if pill(c, "desktop-install", nil, "Install", pillRaised).Disabled(a.desktopBusy).Clicked() {
					a.runDesktopAction(true)
				}
			}
		})
	})
}

func desktopSettingText(st desktop.StatusInfo, busy bool) (label, hint string) {
	switch runtime.GOOS {
	case "darwin":
		label = "Applications folder"
	case "windows":
		label = "Start Menu shortcut"
	default:
		label = "Application launcher"
	}
	if busy {
		return label, "Updating launcher…"
	}
	if !st.Installed {
		switch runtime.GOOS {
		case "darwin":
			return label, "Add Relay.app to /Applications so Spotlight, Raycast, and Finder can launch it."
		case "windows":
			return label, "Add a Relay shortcut with icon to your Start Menu."
		default:
			return label, "Add a desktop entry and icon to your app launcher."
		}
	}
	state := "Outdated"
	if st.UpToDate {
		state = "Installed"
	}
	if st.Path != "" {
		return label, state + " at " + shortDir(st.Path)
	}
	return label, state
}

// textSetting is a field that saves when it is left or on Return.
func (a *relayApp) textSetting(c *ui.Context, key, hint string, value *string, stored string, save func(string)) {
	in := ui.TextInputBase(c.Key(key), value).Width(250).Height(28).Padding(0, 10).Radius(8).
		Background(ui.RGBA(0, 0, 0, 0.24)).Placeholder(hint).PlaceholderColor(colFaint).Label(key)
	if v := strings.TrimSpace(*value); (in.Submitted() || in.FocusLeft()) && v != stored {
		save(v)
	}
}

func (a *relayApp) settingsNotes(c *ui.Context) {
	settingsGroup(c, "Shared notes", func(row func(string, string, func())) {
		edit := func(fn func(cfg *store.StoreConfig)) {
			a.changeConfig("Saved", func(cfg *store.StoreConfig) {
				cfg.Memory.Onboarded = true
				fn(cfg)
			})
		}
		mode := memory.NormalizeMode(a.storeCfg.Memory.Mode)
		row("Agents can read", "", func() {
			a.optionMenu(c, "mem-mode", mode, memoryModes, func(v string) {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.Mode = v })
			})
		})
		setup := func() {
			row("Guided setup", "", func() {
				if pill(c, "mem-setup", nil, "Set up again", pillRaised).Clicked() {
					a.onboardModalOpen = true
				}
			})
		}
		if mode == memory.ModeDisabled {
			setup()
			return
		}
		if len(a.memSources) > 0 {
			row("Reading from", "", func() {
				ui.Column(c).Width(250).Gap(4).Children(func() {
					for _, src := range a.memSources {
						a.noteSource(c, src)
					}
				})
			})
		}
		target := memory.NormalizeWriteTarget(a.storeCfg.Memory.WriteTarget)
		row("New notes go to", "", func() {
			a.optionMenu(c, "mem-write", target, writeTargets, func(v string) {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.WriteTarget = v })
			})
		})
		row("Include agent files", "CLAUDE.md, AGENTS.md, GEMINI.md and Cursor rules, read only.", func() {
			if v, changed := toggle(c, "mem-files", "Include agent files", a.storeCfg.Memory.BridgeHarnesses); changed {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.BridgeHarnesses = v })
			}
		})
		row("My folder", "Any folder of Markdown files, such as an Obsidian vault.", func() {
			a.textSetting(c, "My folder", "Path to a folder", &a.setMemFolder, a.storeCfg.Memory.FolderPath, func(v string) {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.FolderPath = v })
			})
		})
		row("Command to find notes", "Gets the search as JSON and returns JSON.", func() {
			a.textSetting(c, "Command to find notes", "None", &a.setMemRecallCmd, a.storeCfg.Memory.RecallCmd, func(v string) {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.RecallCmd = v })
			})
		})
		row("Command to save notes", "", func() {
			a.textSetting(c, "Command to save notes", "None", &a.setMemSaveCmd, a.storeCfg.Memory.SaveCmd, func(v string) {
				edit(func(cfg *store.StoreConfig) { cfg.Memory.SaveCmd = v })
			})
		})
		setup()
	})
}

func (a *relayApp) settingsMinamo(c *ui.Context) {
	settingsGroup(c, "Minamo", func(row func(string, string, func())) {
		m := a.storeCfg.Minamo
		row("Send updates to Minamo", "", func() {
			if v, changed := toggle(c, "minamo-on", "Send updates to Minamo", m.Enabled); changed {
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.Minamo.Enabled = v })
			}
		})
		row("Which messages", "", func() {
			a.optionMenu(c, "minamo-mode", minamo.NormalizeMode(m.Mode), minamoModes, func(v string) {
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.Minamo.Mode = v })
			})
		})
		state := "No key yet"
		if a.minamoKeyErr != "" {
			state = "Problem with the key: " + a.minamoKeyErr
		} else if a.minamoKey.Source != "" && a.minamoKey.Source != "none" {
			state = "Connected, key from " + a.minamoKey.Source
		}
		row("Key", state, func() {
			in := ui.TextInputBase(c.Key("minamo-key"), &a.setMinamoKey).Password().Width(250).Height(28).Padding(0, 10).Radius(8).
				Background(ui.RGBA(0, 0, 0, 0.24)).Placeholder("Paste a new key").PlaceholderColor(colFaint).Label("Minamo key")
			if k := strings.TrimSpace(a.setMinamoKey); (in.Submitted() || in.FocusLeft()) && k != "" {
				a.setMinamoKey = ""
				a.changeConfig("Key saved", func(cfg *store.StoreConfig) { cfg.Minamo.Key = k })
			}
			if m.Key != "" && pill(c, "minamo-clear", nil, "Remove", pillQuiet).Clicked() {
				a.changeConfig("Key removed", func(cfg *store.StoreConfig) { cfg.Minamo.Key = "" })
			}
		})
		row("Address", "Leave empty for the usual one.", func() {
			a.textSetting(c, "Address", minamo.DefaultAPIURL, &a.setMinamoURL, m.APIURL, func(v string) {
				if v != "" {
					norm, err := minamo.ValidateAPIURL(v)
					if err != nil {
						a.setStatus(err.Error(), true)
						return
					}
					v = norm
				}
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.Minamo.APIURL = v })
			})
		})
		row("Stream", "Leave empty to let Minamo choose.", func() {
			a.textSetting(c, "Stream", "Automatic", &a.setMinamoStream, m.StreamID, func(v string) {
				a.changeConfig("Saved", func(cfg *store.StoreConfig) { cfg.Minamo.StreamID = v })
			})
		})
		row("Page of all rooms", "", func() {
			if pill(c, "minamo-hub", nil, "Update page", pillRaised).Clicked() {
				a.runMinamoAction("hub-page")
			}
		})
	})
}

func (a *relayApp) settingsAbout(c *ui.Context) {
	settingsGroup(c, "About", func(row func(string, string, func())) {
		value := func(s string) func() {
			return func() {
				ui.Text(c, s).FontSize(12.5).TextColor(colMuted).Selectable().MaxWidth(360).SingleLine()
			}
		}
		row("Version", "", value(buildinfo.Version))
		row("Files", "", value(a.st.BaseDir))
		rexState := "Not running"
		if a.rexEnv.InRex {
			rexState = "Connected"
		}
		row("Rex terminal", "", value(rexState))
	})
}

func (a *relayApp) noteSource(c *ui.Context, src memory.SourceInfo) {
	ui.Row(c.Key("source-" + src.Name + src.Path)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		name := ui.Text(c, sourceName(src.Name)).FontSize(12.5).TextColor(colBody).Grow(1).MinWidth(0).SingleLine()
		if src.Path != "" {
			name.Tooltip(src.Path)
		}
		state, col := itoa(src.NoteCount)+" notes", colFaint
		if src.NoteCount == 1 {
			state = "1 note"
		}
		if src.ReadOnly {
			state += ", read only"
		}
		if src.Error != "" {
			state, col = "Can't read it", colDanger
		}
		ui.Text(c, state).FontSize(12).TextColor(col).NoWrap()
	})
}

// flushSettings saves what was typed into a field that never lost the focus,
// as when a shortcut or quitting leaves the settings.
func (a *relayApp) flushSettings() {
	cfg, changed := a.st.LoadConfig(), false
	var problem error
	notes := cfg.Memory
	for _, f := range a.settingsFields() {
		v := strings.TrimSpace(*f.typed)
		if v == strings.TrimSpace(*f.seen) {
			continue
		}
		if f.typed == &a.setMinamoURL && v != "" {
			norm, err := minamo.ValidateAPIURL(v)
			if err != nil {
				problem = err
				*f.typed = *f.seen
				continue
			}
			v = norm
		}
		*f.stored(&cfg), *f.typed, *f.seen, changed = v, v, v, true
	}
	if cfg.Memory != notes {
		cfg.Memory.Onboarded = true
	}
	if k := strings.TrimSpace(a.setMinamoKey); k != "" {
		cfg.Minamo.Key, changed = k, true
	}
	a.setMinamoKey = ""
	if changed {
		a.saveConfig(cfg, "Saved")
	}
	if problem != nil {
		a.setStatus("The Minamo address was not saved: "+problem.Error(), true)
	}
}

func sourceName(id string) string {
	switch id {
	case "relay-md":
		return "Relay notes"
	case "harness-native":
		return "Agent files"
	case "folder":
		return "My folder"
	case "command":
		return "My command"
	}
	return id
}
