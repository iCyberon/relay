//go:build !nogui

package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/icyberon/relay/internal/store"
)

// Surfaces are untinted greys. Two colours come from the terminal dashboard:
// colRelay is Relay itself, its activity and its controls; colYou is the
// person, what waits for them and what they said. The rest is agents' logos.
var (
	colFrame  = ui.Hex("#101011")
	colPanel  = ui.Hex("#19191A")
	colRaised = ui.Hex("#222224")
	colMenu   = ui.Hex("#272729")
	colTile   = ui.Hex("#2A2A2D")

	colLine     = ui.RGBA(255, 255, 255, 0.075)
	colHover    = ui.RGBA(255, 255, 255, 0.045)
	colSelected = ui.RGBA(255, 255, 255, 0.085)
	colField    = ui.RGBA(255, 255, 255, 0.05)

	colText  = ui.Hex("#EEEEF0")
	colBody  = ui.Hex("#D3D3D8")
	colMuted = ui.Hex("#AEAEB7")
	colFaint = ui.Hex("#9A9AA3")

	colRelay     = ui.Hex("#33FF99")
	colRelayMid  = ui.Hex("#1A8452")
	colRelayText = ui.Hex("#04150C")

	colYou     = ui.Hex("#FFD166")
	colYouText = ui.Hex("#1C1503")
	colDanger  = ui.Hex("#FF7A70")
)

const (
	radiusRow   = 7
	radiusField = 9
	radiusCard  = 12
)

var (
	fadeColors = ui.ElementTransition{Colors: true, Duration: 110 * time.Millisecond}
	riseIn     = ui.ElementTransition{
		Duration: 180 * time.Millisecond,
		Enter:    &ui.Motion{Y: 6},
	}
	panelSlide = 200 * time.Millisecond
)

func relayTheme() ui.Theme {
	t := *ui.DarkTheme()
	t.Dark = true
	t.Background = colPanel
	t.Surface = colTile
	t.SurfaceHover = ui.Hex("#323235")
	t.SurfacePressed = ui.Hex("#252528")
	t.Border = colLine
	t.Text = colText
	t.TextMuted = colMuted
	t.Accent = colRelay
	t.AccentHover = ui.Hex("#66FFB3")
	t.AccentPressed = ui.Hex("#26D980")
	t.AccentText = colRelayText
	t.Danger = colDanger
	t.Warning = colYou
	t.Success = colRelay
	t.Selection = ui.RGBA(51, 255, 153, 0.22)
	t.Focus = ui.RGBA(51, 255, 153, 0.6)
	t.Inverse = colMenu
	t.InverseText = colText
	t.Scrollbar = ui.RGBA(255, 255, 255, 0.16)
	t.Radius = radiusField
	t.Spacing = 4
	t.FontSize = 13
	return t
}

func threadMarkdown(t *ui.Theme, size float32) *markdown.Theme {
	th := markdown.DefaultTheme(t)
	th.FontSize = size
	th.LineHeight = 1.5
	th.Text = colBody
	th.Strong = colText
	th.Link = ui.Hex("#7CEBB4")
	th.Code = ui.Hex("#E4E4E8")
	th.CodeBackground = ui.RGBA(255, 255, 255, 0.07)
	th.CodeBlockBackground = ui.RGBA(0, 0, 0, 0.22)
	th.CodeBlockBorder = ui.RGBA(255, 255, 255, 0.06)
	th.CodeBlockRadius = radiusField
	th.BlockSpacing = 0.6
	sizes := [6]float32{1.15, 1.1, 1.05, 1, 1, 1}
	for i := range th.Headings {
		th.Headings[i].Size = sizes[i]
		th.Headings[i].Weight = 600
		th.Headings[i].Top = 0.9
		th.Headings[i].Bottom = 0.35
	}
	return th
}

func kindMeta(kind string) (label string, icon *ui.SVG) {
	switch kind {
	case store.KindQuestion:
		return "Question", icQuestion
	case store.KindAnswer:
		return "Answer", icAnswer
	case store.KindHandoff:
		return "Handoff", icHandoff
	case store.KindStatus:
		return "Status", icStatus
	case store.KindDone:
		return "Done", icDone
	}
	return "", nil
}
