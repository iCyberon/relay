package tui

import (
	"fmt"
	"math"
	"strings"
)

type SignalPulse struct {
	OriginX   float64
	Age       float64
	Intensity float64
	Color     RGB
}

var bayer4 = [4][4]float64{
	{0.0 / 16.0, 8.0 / 16.0, 2.0 / 16.0, 10.0 / 16.0},
	{12.0 / 16.0, 4.0 / 16.0, 14.0 / 16.0, 6.0 / 16.0},
	{3.0 / 16.0, 11.0 / 16.0, 1.0 / 16.0, 9.0 / 16.0},
	{15.0 / 16.0, 7.0 / 16.0, 13.0 / 16.0, 5.0 / 16.0},
}

var bayer8 = [8][8]float64{
	{0, 32, 8, 40, 2, 34, 10, 42},
	{48, 16, 56, 24, 50, 18, 58, 26},
	{12, 44, 4, 36, 14, 46, 6, 38},
	{60, 28, 52, 20, 62, 30, 54, 22},
	{3, 35, 11, 43, 1, 33, 9, 41},
	{51, 19, 59, 27, 49, 17, 57, 25},
	{15, 47, 7, 39, 13, 45, 5, 37},
	{63, 31, 55, 23, 61, 29, 53, 21},
}

func lerpRGB(a, b RGB, t float64) RGB {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	return RGB{
		R: uint8(float64(a.R) + (float64(b.R)-float64(a.R))*t),
		G: uint8(float64(a.G) + (float64(b.G)-float64(a.G))*t),
		B: uint8(float64(a.B) + (float64(b.B)-float64(a.B))*t),
	}
}

func writeFG(b *strings.Builder, c RGB) {
	fmt.Fprintf(b, "\x1b[38;2;%d;%d;%dm", c.R, c.G, c.B)
}

func writeBG(b *strings.Builder, c RGB) {
	fmt.Fprintf(b, "\x1b[48;2;%d;%d;%dm", c.R, c.G, c.B)
}

func resetANSI(b *strings.Builder) {
	b.WriteString("\x1b[0m")
}

func RenderSignalBanner(width, rows int, phase float64, pulses []SignalPulse) string {
	if width < 4 {
		width = 4
	}
	if rows < 1 {
		rows = 1
	}

	pxH := rows * 2
	var b strings.Builder
	stops := []RGB{ColObsidian, ColSurface, ColEmeraldDeep, ColEmeraldMid, ColPhosphor}

	sample := func(x, y int) RGB {
		nx := float64(x) / float64(width)
		ny := float64(y) / float64(pxH)

		w1 := 0.5 + 0.5*math.Sin(nx*13.0+phase*1.7+math.Cos(ny*4.0-phase*0.8)*0.6)
		w2 := 0.5 + 0.5*math.Sin(nx*29.0-phase*2.3+ny*5.5)
		w3 := 0.5 + 0.5*math.Cos((nx-0.5)*7.5+phase*0.9)
		base := 0.44*w1 + 0.24*w2 + 0.32*w3

		edgeFade := 0.38 + 0.62*(1.0-math.Abs(ny-0.48)*1.55)
		if edgeFade < 0.2 {
			edgeFade = 0.2
		}
		scanline := 1.0
		if y%2 == 1 {
			scanline = 0.78
		}
		val := base * edgeFade * scanline * 0.74

		pulseColor := ColPhosphor
		pulseSum := 0.0
		for _, p := range pulses {
			dist := math.Abs(nx - p.OriginX)
			waveFront := p.Age * 0.42
			ring := math.Exp(-math.Pow((dist-waveFront)/0.075, 2))
			core := math.Exp(-math.Pow(dist/0.05, 2)) * math.Exp(-p.Age*2.2)
			decay := math.Exp(-p.Age*0.85) * p.Intensity
			energy := (ring*0.85 + core*1.1) * decay
			if energy > 0.01 {
				weight := energy / (pulseSum + energy + 1e-6)
				pulseColor = lerpRGB(pulseColor, p.Color, weight)
				pulseSum += energy
			}
		}

		threshold := bayer8[y%8][x%8] / 64.0
		scaled := val * float64(len(stops)-1)
		idx := int(math.Floor(scaled))
		frac := scaled - float64(idx)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(stops)-1 {
			idx = len(stops) - 2
			frac = 1
		}
		out := stops[idx]
		if frac > threshold {
			out = stops[idx+1]
		}

		if pulseSum > 0.02 {
			t := math.Min(1.0, pulseSum)
			pt := bayer4[y%4][x%4]
			if t > pt*0.75 {
				out = lerpRGB(out, pulseColor, math.Min(1.0, t*0.92))
			} else {
				out = lerpRGB(out, pulseColor, t*0.35)
			}
		}
		return out
	}

	for r := 0; r < rows; r++ {
		topY := r * 2
		botY := topY + 1
		for x := 0; x < width; x++ {
			top := sample(x, topY)
			bot := sample(x, botY)
			writeFG(&b, top)
			writeBG(&b, bot)
			b.WriteRune('▀')
		}
		resetANSI(&b)
		if r < rows-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func RenderDitherBar(width int, fraction float64, color RGB) string {
	if width < 1 {
		return ""
	}
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}

	glyphs := []rune{' ', '░', '▒', '▓', '█'}
	var b strings.Builder
	for x := 0; x < width; x++ {
		pos := float64(x) / float64(width)
		fillEnd := fraction
		if pos+1.0/float64(width) <= fillEnd {
			edge := math.Max(0, 1.0-(fillEnd-pos)*3.5)
			c := lerpRGB(color, ColBright, edge*0.35)
			writeFG(&b, c)
			b.WriteRune('█')
		} else if pos < fillEnd+0.12 {
			local := (fillEnd + 0.12 - pos) / 0.12
			thresh := bayer4[0][x%4]
			level := int(math.Round((local + (0.5 - thresh)*0.45) * float64(len(glyphs)-1)))
			if level < 0 {
				level = 0
			}
			if level >= len(glyphs) {
				level = len(glyphs) - 1
			}
			c := lerpRGB(ColBorderDim, color, local)
			writeFG(&b, c)
			b.WriteRune(glyphs[level])
		} else {
			writeFG(&b, ColBorderDim)
			b.WriteRune('░')
		}
	}
	resetANSI(&b)
	return b.String()
}

func RenderBrailleWave(buckets []float64, width, rows int, phase float64) string {
	if width < 2 {
		width = 2
	}
	if rows < 1 {
		rows = 1
	}
	pxW := width * 2
	pxH := rows * 4

	// braille dot bits [row][col]
	dotBits := [4][2]rune{
		{0x01, 0x08},
		{0x02, 0x10},
		{0x04, 0x20},
		{0x40, 0x80},
	}

	grid := make([][]rune, rows)
	rowEnergy := make([]float64, rows)
	for r := range grid {
		grid[r] = make([]rune, width)
	}

	sampleBucket := func(px int) float64 {
		nx := float64(px) / float64(pxW)
		base := 0.08 + 0.045*math.Sin(nx*14.0-phase*2.1)
		if len(buckets) == 0 {
			return base
		}
		fidx := nx * float64(len(buckets)-1)
		i0 := int(math.Floor(fidx))
		i1 := i0 + 1
		if i0 < 0 {
			i0 = 0
		}
		if i1 >= len(buckets) {
			i1 = len(buckets) - 1
		}
		frac := fidx - float64(i0)
		v := buckets[i0]*(1-frac) + buckets[i1]*frac
		v = v + 0.04*math.Abs(math.Sin(nx*22.0-phase*2.8))
		if v < base {
			v = base
		}
		if v > 1 {
			v = 1
		}
		return v
	}

	for px := 0; px < pxW; px++ {
		amp := sampleBucket(px)
		topPy := int(math.Round((1.0 - amp) * float64(pxH-1)))
		if topPy < 0 {
			topPy = 0
		}
		if topPy >= pxH {
			topPy = pxH - 1
		}
		cellX := px / 2
		dotX := px % 2
		for py := topPy; py < pxH; py++ {
			cellY := py / 4
			dotY := py % 4
			distFromCrest := float64(py-topPy) / float64(pxH)
			if py == topPy || bayer4[py%4][px%4] > distFromCrest*0.85 {
				grid[cellY][cellX] |= dotBits[dotY][dotX]
			}
			if amp > rowEnergy[cellY] {
				rowEnergy[cellY] = amp
			}
		}
	}

	var b strings.Builder
	for r := 0; r < rows; r++ {
		rowRatio := 1.0 - float64(r)/float64(max(1, rows-1))
		c := lerpRGB(ColEmeraldMid, ColPhosphor, rowRatio*0.85)
		if rowEnergy[r] > 0.78 && r == 0 {
			c = lerpRGB(ColPhosphor, ColAmber, 0.75)
		}
		writeFG(&b, c)
		for cx := 0; cx < width; cx++ {
			b.WriteRune(0x2800 + grid[r][cx])
		}
		resetANSI(&b)
		if r < rows-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func RenderDitherRule(width int, color RGB) string {
	if width < 1 {
		return ""
	}
	var b strings.Builder
	for x := 0; x < width; x++ {
		dist := math.Abs(float64(x)/float64(max(1, width-1))-0.5) * 2.0
		t := 1.0 - dist*0.82
		c := lerpRGB(ColObsidian, color, t)
		writeFG(&b, c)
		if t > 0.62 {
			b.WriteRune('─')
		} else if t > 0.35 {
			b.WriteRune('┄')
		} else {
			b.WriteRune('·')
		}
	}
	resetANSI(&b)
	return b.String()
}
