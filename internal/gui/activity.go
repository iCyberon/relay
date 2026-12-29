//go:build !nogui

package gui

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/icyberon/relay/internal/store"
)

// The dithered strip is Relay's own mark, carried over from the terminal
// dashboard: an hour of messages drawn as solid ink at the base that breaks
// into pixels as it rises.

var bayer8 = [8][8]float32{
	{0, 32, 8, 40, 2, 34, 10, 42},
	{48, 16, 56, 24, 50, 18, 58, 26},
	{12, 44, 4, 36, 14, 46, 6, 38},
	{60, 28, 52, 20, 62, 30, 54, 22},
	{3, 35, 11, 43, 1, 33, 9, 41},
	{51, 19, 59, 27, 49, 17, 57, 25},
	{15, 47, 7, 39, 13, 45, 5, 37},
	{63, 31, 55, 23, 61, 29, 53, 21},
}

const activityWindow = time.Hour

// activityCounts spreads the last hour's messages over n smoothed buckets.
func activityCounts(stamps []time.Time, now time.Time, n int) (counts []float32, peak float32) {
	raw := make([]float32, n)
	for _, t := range stamps {
		age := now.Sub(t)
		if age < 0 || age >= activityWindow {
			continue
		}
		i := n - 1 - int(float64(age)/float64(activityWindow)*float64(n))
		raw[max(0, min(n-1, i))]++
	}
	counts = make([]float32, n)
	for i := range raw {
		var sum, weight float32
		for d := -1; d <= 1; d++ {
			if j := i + d; j >= 0 && j < n {
				w := float32(2 - max(d, -d))
				sum += raw[j] * w
				weight += w
			}
		}
		counts[i] = sum / weight
		peak = max(peak, counts[i])
	}
	return counts, peak
}

// activityLevels scales the counts to 0..1 against peak, or their own when it
// is larger. A quiet hour stays low instead of filling the strip.
func activityLevels(stamps []time.Time, now time.Time, n int, peak float32) []float32 {
	out, own := activityCounts(stamps, now, n)
	peak = max(peak, own, 1.2)
	for i := range out {
		out[i] = float32(math.Pow(float64(out[i]/peak), 0.7))
	}
	return out
}

type ditherStyle struct {
	cell float32
	// low and high color a pixel by how far up the strip it is.
	low, high ui.Color
	// pulse is how long ago the last message came; it sends one soft ripple
	// from the right edge and is still again after pulseLife.
	pulse time.Duration
}

const pulseLife = 1100 * time.Millisecond

func paintDither(p *ui.Painter, r ui.Rect, levels []float32, st ditherStyle) {
	if len(levels) == 0 || r.W < st.cell || r.H < st.cell {
		return
	}
	cols, rows := int(r.W/st.cell), int(r.H/st.cell)
	front, energy := float32(-1), float32(0)
	if st.pulse > 0 && st.pulse < pulseLife && !p.Preferences().ReduceMotion {
		t := float32(st.pulse) / float32(pulseLife)
		front = 1 - t*0.5
		energy = (1 - t) * (1 - t)
		p.AnimationFrameRate(24)
	}
	height := make([]float32, cols)
	for x := range height {
		u := (float32(x) + 0.5) / float32(cols)
		pos := u*float32(len(levels)) - 0.5
		i := int(math.Floor(float64(pos)))
		f := pos - float32(i)
		f = f * f * (3 - 2*f)
		lo := levels[max(0, min(len(levels)-1, i))]
		hi := levels[max(0, min(len(levels)-1, i+1))]
		v := lo + (hi-lo)*f
		if front >= 0 {
			d := (u - front) / 0.05
			v += 0.45 * energy * float32(math.Exp(float64(-d*d)))
		}
		height[x] = min(1, v) * float32(rows)
	}
	for y := 0; y < rows; y++ {
		up := float32(rows-1-y) + 0.5
		ink := mix(st.low, st.high, float32(math.Sqrt(float64(up/float32(rows)))))
		run := -1
		for x := 0; x <= cols; x++ {
			on := false
			if x < cols && height[x] > up {
				density := 1 - up/height[x]
				on = density*1.15 > (bayer8[y%8][x%8]+0.5)/64
			}
			if on && run < 0 {
				run = x
			}
			if !on && run >= 0 {
				p.Fill(ui.Rect{
					X: r.X + float32(run)*st.cell, Y: r.Y + r.H - float32(rows-y)*st.cell,
					W: float32(x-run) * st.cell, H: st.cell,
				}, ink, 0)
				run = -1
			}
		}
	}
}

func mix(a, b ui.Color, t float32) ui.Color {
	t = max(0, min(1, t))
	at := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t) }
	return ui.Color{R: at(a.R, b.R), G: at(a.G, b.G), B: at(a.B, b.B), A: at(a.A, b.A)}
}

// activityStrip draws the last hour of stamps; strips meant to be compared
// share a peak.
func activityStrip(c *ui.Context, key string, stamps []time.Time, peak, strength float32) ui.Element {
	return ui.Box(c.Key(key)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		n := max(12, int(r.W/6))
		st := ditherStyle{cell: 2, low: colRelayMid.Alpha(strength), high: colRelay.Alpha(strength)}
		for _, t := range stamps {
			if d := now.Sub(t); d >= 0 && (st.pulse == 0 || d < st.pulse) {
				st.pulse = d
			}
		}
		paintDither(p, r, activityLevels(stamps, now, n, peak), st)
	})
}

// activityPeak is the busiest moment of any room, for strips n buckets wide.
func activityPeak(rooms []store.RoomSummary, now time.Time, n int) float32 {
	var peak float32
	for _, r := range rooms {
		_, own := activityCounts(r.RecentTimestamps, now, n)
		peak = max(peak, own)
	}
	return peak
}

// paintScatter fills r with pixels as dense as density says, from 0 to 1 at
// a point given in shares of r.
func paintScatter(p *ui.Painter, r ui.Rect, cell float32, ink ui.Color, density func(u, v float32) float32) {
	cols, rows := int(r.W/cell), int(r.H/cell)
	for y := range rows {
		for x := range cols {
			d := density((float32(x)+0.5)/float32(cols), (float32(y)+0.5)/float32(rows))
			if d > (bayer8[y%8][x%8]+0.5)/64 {
				p.Fill(ui.Rect{X: r.X + float32(x)*cell, Y: r.Y + float32(y)*cell, W: cell, H: cell}, ink, 0)
			}
		}
	}
}

// paintGrain gives the primary button pixels along its lower edge, below the
// label; height is their share of the button's.
func paintGrain(p *ui.Painter, r ui.Rect, height float32) {
	p.Clip(r, r.H/2, func() {
		paintScatter(p, r, 2, ui.RGBA(120, 72, 0, 0.13), func(_, v float32) float32 {
			return (1 - (1-v)/height) * 0.8
		})
	})
}

// paintWaiting marks a card that waits for the person: their yellow, breaking
// up from the top right corner.
func paintWaiting(p *ui.Painter, r ui.Rect, radius float32) {
	w := min(r.W*0.6, 260)
	p.Clip(r, radius, func() {
		paintScatter(p, ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: 14}, 2, colYou.Alpha(0.34), func(u, v float32) float32 {
			return u*u*0.95 - v*0.8
		})
	})
}

// ditherRule is a divider that thins out into pixels away from the label.
func ditherRule(c *ui.Context, flip bool) {
	ui.Box(c).Grow(1).Height(2).Draw(func(p *ui.Painter, r ui.Rect) {
		cols := int(r.W / 2)
		for x := range cols {
			near := (float32(x) + 0.5) / float32(cols)
			if flip {
				near = 1 - near
			}
			if near*near*1.1 > (bayer8[x/8%8][x%8]+0.5)/64 {
				p.Fill(ui.Rect{X: r.X + float32(x)*2, Y: r.Y, W: 2, H: 2}, ui.RGBA(255, 255, 255, 0.13), 0)
			}
		}
	})
}

// relayMark is the tray icon's mark, drawn in Relay's green.
func relayMark(c *ui.Context, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		k := r.W / 32
		for _, m := range markRects {
			p.Fill(ui.Rect{
				X: r.X + float32(m.Min.X)*k, Y: r.Y + float32(m.Min.Y)*k,
				W: float32(m.Dx()) * k, H: float32(m.Dy()) * k,
			}, colRelay, 0)
		}
	})
}
