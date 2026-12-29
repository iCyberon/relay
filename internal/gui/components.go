//go:build !nogui

package gui

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func b2f(v bool) float32 {
	if v {
		return 1
	}
	return 0
}

func weightIf(cond bool, a, b int) int {
	if cond {
		return a
	}
	return b
}

type pillStyle uint8

const (
	pillQuiet   pillStyle = iota // text on nothing until hovered
	pillRaised                   // the everyday button
	pillPrimary                  // the one thing to do here
)

var pressSpring = ui.SpringOptions{Stiffness: 520, Damping: 32}

func pressable(e ui.Element, depth float32) {
	s := 1 - depth*e.Spring("press", b2f(e.Pressed()), pressSpring)
	e.Scale(s, s)
}

func pill(c *ui.Context, key string, icon *ui.SVG, label string, style pillStyle) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 12).Gap(6).Radius(999).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center)
	fg := colText
	switch style {
	case pillPrimary:
		fg = colYouText
		top, bottom := ui.Hex("#FFDA82"), ui.Hex("#FBC850")
		if b.Hovered() {
			top, bottom = ui.Hex("#FFE299"), ui.Hex("#FFD166")
		}
		b.Gradient(top, bottom, 180).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.4))
	case pillRaised:
		top, bottom := ui.Hex("#323235"), ui.Hex("#2B2B2E")
		if b.Hovered() {
			top, bottom = ui.Hex("#3A3A3E"), ui.Hex("#323235")
		}
		b.Gradient(top, bottom, 180).
			InsetShadow(0, 0, 0, 0.5, ui.RGBA(255, 255, 255, 0.07)).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.4)).
			Draw(func(p *ui.Painter, r ui.Rect) { topLight(p, r, 0.24) })
	default:
		fg = colMuted
		b.Background(ui.RGBA(255, 255, 255, 0))
		if b.Hovered() {
			fg = colText
			b.Background(colSelected)
		}
		b.Transition(fadeColors)
	}
	if style == pillPrimary {
		lift := b.Spring("lift", b2f(b.Hovered()), ui.SpringOptions{Stiffness: 160, Damping: 22})
		b.Draw(func(p *ui.Painter, r ui.Rect) {
			paintGrain(p, r, 0.3+0.2*lift)
			topLight(p, r, 0.75)
		})
	}
	pressable(b, 0.03)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(14, 14).TextColor(fg)
		}
		if label != "" {
			ui.Text(c, label).FontSize(12.5).FontWeight(weightIf(style == pillPrimary, 600, 500)).TextColor(fg).NoWrap()
		}
	})
	return b
}

func iconButton(c *ui.Context, key string, icon *ui.SVG, label string, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(radiusRow).Center().Shrink(0).
		Tooltip(label).Label(label).Background(ui.RGBA(255, 255, 255, 0))
	fg := colMuted
	if on {
		fg = colText
		b.Background(colSelected)
	}
	if b.Hovered() {
		fg = colText
		b.Background(colSelected)
	}
	b.Transition(fadeColors)
	pressable(b, 0.06)
	hover := b.Spring("hover", b2f(b.Hovered()), ui.SpringOptions{Stiffness: 260, Damping: 22})
	b.Children(func() {
		ic := ui.Icon(c, icon).Size(16, 16).TextColor(fg)
		switch icon {
		case icSettings:
			ic.Rotate(40 * hover)
		case icReply:
			ic.Translate(-1.2*hover, 0)
		case icExpand:
			ic.Scale(1+0.08*hover, 1+0.08*hover)
		}
	})
	return b
}

func sendButton(c *ui.Context, key string, ready bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(14).Center().Shrink(0).
		Label("Send").Disabled(!ready).DimDisabled(false)
	fg := colFaint
	if ready {
		fg = colRelayText
		b.Background(colRelay)
		if b.Hovered() {
			b.Background(ui.Hex("#66FFB3"))
		}
	} else {
		b.Background(ui.RGBA(255, 255, 255, 0.07))
	}
	b.Transition(fadeColors)
	pressable(b, 0.07)
	hover := b.Spring("hover", b2f(b.Hovered() && ready), ui.SpringOptions{Stiffness: 260, Damping: 20})
	b.Children(func() {
		ui.Icon(c, icSend).Size(16, 16).TextColor(fg).Translate(0, -1.5*hover)
	})
	return b
}

// avatar shows the agent's own logo on a neutral tile, so the logo carries the
// colour. An unknown agent gets its initial, never a made-up mark.
func avatar(c *ui.Context, harnessName, name string, size float32) ui.Element {
	r := size * 0.29
	box := ui.Box(c).Size(size, size).Radius(r).Shrink(0).Center().Clip()
	l, ok := logoFor(harnessName)
	switch {
	case harnessName == "human" || name == "human":
		box.Background(colYou)
		box.Children(func() {
			ui.Icon(c, icPerson).Size(size*0.58, size*0.58).TextColor(colYouText)
		})
	case ok && l.tile:
		box.Children(func() { ui.Image(c, l.img).Size(size, size) })
	case ok:
		box.Background(colTile).InsetShadow(0, 0, 0, 0.5, ui.RGBA(255, 255, 255, 0.09))
		box.Children(func() {
			ui.Image(c, l.img).Size(size*0.6, size*0.6).Fit(ui.Contain).TextColor(colText)
		})
	default:
		box.Background(colTile).InsetShadow(0, 0, 0, 0.5, ui.RGBA(255, 255, 255, 0.09))
		initial := "?"
		if s := strings.TrimSpace(name); s != "" {
			initial = strings.ToUpper(s[:1])
		}
		box.Children(func() {
			ui.Text(c, initial).FontSize(size * 0.42).FontWeight(600).TextColor(colMuted)
		})
	}
	return box
}

// mark is an agent's bare logo, for lists where a tile would be noise.
func mark(c *ui.Context, harnessName, name string, size float32) {
	l, ok := logoFor(harnessName)
	if !ok || name == "human" {
		avatar(c, harnessName, name, size)
		return
	}
	img := ui.Image(c, l.img).Size(size, size).Fit(ui.Contain).TextColor(colText).Shrink(0).Tooltip(name)
	if l.tile {
		img.Radius(size * 0.29)
	}
}

// topLight is the light a raised button catches: brightest at the middle of
// its upper edge, gone before the corners.
func topLight(p *ui.Painter, r ui.Rect, strength float32) {
	white := func(a float32) ui.Color { return ui.RGBA(255, 255, 255, a) }
	p.FillGradient(ui.Rect{X: r.X + r.H/2, Y: r.Y + 0.5, W: r.W - r.H, H: 1}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: white(0), At: 0}, {Color: white(strength), At: 0.5}, {Color: white(0), At: 1},
	}}, 0)
}

func sectionLabel(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(colFaint).NoWrap()
}

func hairline(c *ui.Context) ui.Element {
	return ui.Box(c).Height(1).FillWidth().Shrink(0).Background(colLine)
}

func shortcutLabel(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

func keycap(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(11.5).TextColor(colFaint).NoWrap()
}

func field(c *ui.Context, key string) ui.Element {
	return ui.Row(c.Key(key)).Background(colField).Radius(radiusField).
		Height(30).Padding(0, 10).Gap(7).AlignItems(ui.Center)
}

func card(c *ui.Context, key string) ui.Element {
	return ui.Column(c.Key(key)).Radius(radiusCard).Background(colRaised).
		InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, 0.05))
}

func countBadge(c *ui.Context, text string) {
	ui.Box(c).MinWidth(18).Height(18).Padding(0, 5).Radius(9).Center().Shrink(0).Background(colYou).Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(650).FontFeatures("tnum").TextColor(colYouText).NoWrap()
	})
}

// choice is a quiet dropdown: a label and a chevron that open a menu.
func choice(c *ui.Context, key, label string, build func(m *ui.Menu)) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(26).Padding(0, 8, 0, 10).Gap(4).Radius(999).Shrink(0).
		AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0))
	fg := colMuted
	if b.Hovered() {
		fg = colText
		b.Background(colSelected)
	}
	b.Transition(fadeColors)
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap()
		ui.Icon(c, icChevDown).Size(13, 13).TextColor(colFaint)
	})
	return b.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		Panel: menuPanel,
	})
}

func menuPanel(panel ui.Element) {
	panel.Background(colMenu).Border(1, ui.RGBA(255, 255, 255, 0.08)).Radius(11).Padding(5).
		NoShadow().Shadow(0, 12, 32, -4, ui.RGBA(0, 0, 0, 0.5))
}

// segments is a segmented control whose thumb slides to the chosen side.
func segments(c *ui.Context, key string, selected *int, labels ...string) bool {
	seg := ui.SegmentedBase(c.Key(key), selected, len(labels))
	seg.Track.Padding(2).Radius(9).Background(ui.RGBA(0, 0, 0, 0.28)).Label(key).Children(func() {
		for i, l := range labels {
			on := i == *selected
			s := seg.Segment(i).Height(24).Padding(0, 12).Radius(7).Center().Label(l)
			s.Children(func() {
				if on {
					ui.Box(c.Key("thumb")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(7).
						Background(ui.Hex("#39393D")).
						InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.06)).
						Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.3)).
						Transition(ui.ElementTransition{Match: key + "-thumb", Position: true, Size: true, Duration: 180 * time.Millisecond})
				}
				fg := colMuted
				if on {
					fg = colText
				}
				ui.Text(c, l).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap().ZIndex(1)
			})
		}
	})
	return seg.Track.Changed()
}

func cleanPreview(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	for {
		start := strings.Index(s, "```")
		if start == -1 {
			break
		}
		end := strings.Index(s[start+3:], "```")
		if end == -1 {
			s = strings.TrimSpace(s[:start])
			break
		}
		s = strings.TrimSpace(s[:start]) + " " + strings.TrimSpace(s[start+3+end+3:])
	}
	s = strings.NewReplacer("**", "", "__", "", "`", "", "\n", " ").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxLen {
		s = string(r[:maxLen-1]) + "…"
	}
	return s
}

func clock(t time.Time) string {
	return t.Local().Format("15:04")
}
