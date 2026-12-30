//go:build !nogui

package gui

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/desktop"
	"github.com/icyberon/relay/internal/store"
)

// Available reports whether this binary includes the native GUI.
func Available() bool { return true }

func Run(cfg Config) error {
	detachStandaloneConsole()
	app := newRelayApp(cfg)
	if cfg.DemoMode {
		go store.RunDemoTraffic(app.ctx, app.st, app.activeRoom)
	}

	mygo.App.SetName("Relay")
	mygo.Theme.SetSource(mygo.ThemeDark)
	if app.mode == "menubar" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	} else {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	}

	// Keep menubar apps alive when closing the flyout or hidden main window.
	mygo.App.OnWindowAllClosed(func() {
		if app.mode != "menubar" {
			mygo.App.Quit()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
		if app.tab == tabSettings {
			app.flushSettings()
		}
		app.cancel()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if app.tray != nil {
			app.tray.Destroy()
			app.tray = nil
		}
	})
	mygo.App.WhenReady(app.ready)
	return mygo.App.Run()
}

func (a *relayApp) ready() {
	titleBarStyle, titleBarHeight := mygo.TitleBarHidden, toolbarH
	bgColor := "#101011"
	vibrancyTint := ""
	if runtime.GOOS == "darwin" {
		titleBarStyle, titleBarHeight = mygo.TitleBarHiddenInset, toolbarH+2*sheetEdge
		bgColor = ""
		vibrancyTint = "rgba(16, 16, 17, 0.8)"
	} else if runtime.GOOS == "windows" {
		bgColor = ""
		vibrancyTint = "rgba(16, 16, 17, 0.8)"
	}

	var lights *mygo.Point
	if runtime.GOOS == "darwin" {
		// Centred on the toolbar, which starts sheetEdge below the window's top.
		lights = &mygo.Point{X: 20, Y: sheetEdge + (toolbarH-14)/2}
	}
	a.mainWin = mygo.NewWindow(mygo.WindowOptions{
		Title:                "Relay",
		TrafficLightPosition: lights,
		Width:                1200,
		Height:               760,
		MinWidth:             880,
		MinHeight:            560,
		Hidden:               a.mode == "menubar",
		TitleBarStyle:        titleBarStyle,
		TitleBarHeight:       titleBarHeight,
		Vibrancy:             mygo.VibrancySidebar,
		VibrancyTint:         vibrancyTint,
		BackgroundColor:      bgColor,
		Content:              ui.View(a.view),
	})
	a.mainWin.SetWindowButtonsTheme(mygo.ThemeDark)
	if runtime.GOOS == "darwin" {
		_ = mygo.App.Dock.SetIcon(desktop.AppIconPNG(512))
	} else {
		_ = a.mainWin.SetIcon(desktop.AppIconPNG(256))
	}
	a.mainWin.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting && a.mode == "menubar" {
			e.PreventDefault()
			a.mainWin.Hide()
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	})

	if a.mode == "menubar" {
		if err := a.ensureTray(); err != nil {
			fmt.Println("relay tray:", err)
			a.mode = "window"
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
			a.mainWin.Show()
		}
	}
}

func (a *relayApp) ensureTray() error {
	if a.tray != nil {
		return nil
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIconBytes(),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        "Relay",
	})
	if err != nil {
		return err
	}
	a.tray = tray

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open Window", Click: func(*mygo.MenuItem, *mygo.Window) { a.openFullWindow() }},
		{Label: "Show Latest Messages", Click: func(*mygo.MenuItem, *mygo.Window) { a.togglePopover() }},
		mygo.Separator(),
		{Label: "Use as a Window", Click: func(*mygo.MenuItem, *mygo.Window) { a.switchMode("window") }},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})

	if runtime.GOOS == "linux" {
		// AppIndicator only supports menus.
		a.tray.SetMenu(menu)
	} else {
		a.tray.OnClick(a.togglePopover)
		a.tray.OnRightClick(func() {
			if a.flyout != nil {
				a.flyout.Close()
			}
			a.tray.SetMenu(menu)
			defer a.tray.SetMenu(nil)
			a.tray.PopUpMenu()
		})
	}
	return nil
}

func (a *relayApp) showPopover() {
	if a.tray == nil || a.flyout != nil {
		return
	}
	a.refresh(false)
	a.flyout = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       6,
		Width:     400,
		Height:    540,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Vibrancy:  mygo.VibrancyPopover,
		Content:   ui.View(a.popoverView),
	})
	a.flyout.OnClosed(func() { a.flyout = nil })
}

func (a *relayApp) togglePopover() {
	if a.flyout != nil {
		a.flyout.Close()
		return
	}
	a.showPopover()
}
