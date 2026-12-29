//go:build !nogui

package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"runtime"
)

// markRects is Relay's mark on a 32 by 32 grid: a room and four agents.
var markRects = []image.Rectangle{
	image.Rect(13, 13, 19, 19),
	image.Rect(6, 11, 9, 21),
	image.Rect(23, 11, 26, 21),
	image.Rect(11, 6, 21, 9),
	image.Rect(11, 23, 21, 26),
}

func trayIconBytes() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	ink := color.NRGBA{R: 51, G: 255, B: 153, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	} else {
		bg := color.NRGBA{R: 8, G: 12, B: 10, A: 255}
		fillRoundedRect(img, 2, 2, 28, 28, 6, bg)
	}

	for _, r := range markRects {
		draw.Draw(img, r, image.NewUniform(ink), image.Point{}, draw.Src)
	}

	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func fillRoundedRect(img *image.NRGBA, x, y, w, h, r int, c color.NRGBA) {
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			dx, dy := 0, 0
			if px < x+r {
				dx = x + r - px
			} else if px >= x+w-r {
				dx = px - (x + w - r - 1)
			}
			if py < y+r {
				dy = y + r - py
			} else if py >= y+h-r {
				dy = py - (y + h - r - 1)
			}
			if dx*dx+dy*dy <= r*r {
				img.SetNRGBA(px, py, c)
			}
		}
	}
}
