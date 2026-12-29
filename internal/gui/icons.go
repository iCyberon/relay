//go:build !nogui

package gui

import (
	"embed"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/harness"
)

// Glyphs are Lucide (ISC). Logos are the agents' own marks: most from
// lobehub/lobe-icons (MIT), Droid, Augment, Continue and Crush from their makers.
//
//go:embed glyphs/*.svg logos/*
var artwork embed.FS

func glyph(name string) *ui.SVG {
	b, err := artwork.ReadFile("glyphs/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	icSidebar   = glyph("panel-left")
	icPanel     = glyph("panel-right")
	icSearch    = glyph("search")
	icSettings  = glyph("settings")
	icOverview  = glyph("layout-grid")
	icSend      = glyph("arrow-up")
	icTo        = glyph("arrow-right")
	icReply     = glyph("reply")
	icCopy      = glyph("copy")
	icPin       = glyph("pin")
	icAttach    = glyph("paperclip")
	icClose     = glyph("x")
	icChevDown  = glyph("chevron-down")
	icChevRight = glyph("chevron-right")
	icUpDown    = glyph("chevrons-up-down")
	icPlus      = glyph("plus")
	icQuestion  = glyph("circle-question-mark")
	icAnswer    = glyph("message-square")
	icHandoff   = glyph("forward")
	icDone      = glyph("circle-check")
	icStatus    = glyph("activity")
	icJoin      = glyph("log-in")
	icLeave     = glyph("log-out")
	icPing      = glyph("radio")
	icClaim     = glyph("file-lock")
	icMemory    = glyph("notebook-text")
	icWindow    = glyph("app-window")
	icMenubar   = glyph("picture-in-picture-2")
	icTrash     = glyph("trash-2")
	icTerminal  = glyph("square-terminal")
	icExpand    = glyph("maximize-2")
	icPerson    = glyph("user-round")
	icQuote     = glyph("corner-up-left")
	icDown      = glyph("arrow-down")
	icInfo      = glyph("info")
	icPower     = glyph("power")
	icMore      = glyph("ellipsis")
)

type logo struct {
	img ui.ImageSource
	// tile logos bring their own background and fill the avatar edge to edge.
	tile bool
}

var logos = loadLogos()

func loadLogos() map[string]logo {
	out := make(map[string]logo)
	files, err := artwork.ReadDir("logos")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		b, err := artwork.ReadFile("logos/" + f.Name())
		if err != nil {
			panic(err)
		}
		id, ext, _ := strings.Cut(f.Name(), ".")
		l := logo{tile: id == "droid" || id == "crush" || id == "kiro"}
		if ext == "png" {
			bmp, err := ui.DecodeBitmap(b)
			if err != nil {
				panic(err)
			}
			l.img = bmp
		} else {
			l.img = ui.MustParseSVG(b)
		}
		out[id] = l
	}
	return out
}

func logoFor(name string) (logo, bool) {
	spec, ok := harness.Lookup(strings.ToLower(strings.TrimSpace(name)))
	if !ok {
		return logo{}, false
	}
	l, ok := logos[spec.ID]
	return l, ok
}
