package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
)

var kittyDiacritics = []rune{0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D}

func DetectKittyGraphics(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" || m == "auto" {
		m = strings.ToLower(strings.TrimSpace(os.Getenv("RELAY_GRAPHICS")))
	}
	switch m {
	case "off", "false", "0", "none", "text":
		return false
	case "kitty", "on", "true", "1":
		return true
	}
	if os.Getenv("TMUX") != "" {
		return false
	}
	term := strings.ToLower(os.Getenv("TERM"))
	termProg := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	if os.Getenv("KITTY_WINDOW_ID") != "" || term == "xterm-kitty" {
		return true
	}
	if os.Getenv("GHOSTTY_RESOURCES_DIR") != "" || termProg == "ghostty" || strings.Contains(term, "ghostty") {
		return true
	}
	return false
}

func KittyUploadVirtualPNG(pngBytes []byte, id, cols, rows int) string {
	enc := base64.StdEncoding.EncodeToString(pngBytes)
	const chunkSize = 4096
	var b strings.Builder
	for i := 0; i < len(enc); i += chunkSize {
		end := i + chunkSize
		more := 1
		if end >= len(enc) {
			end = len(enc)
			more = 0
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=T,f=100,U=1,q=2,i=%d,c=%d,r=%d,m=%d;%s\x1b\\", id, cols, rows, more, enc[i:end])
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, enc[i:end])
		}
	}
	return b.String()
}

func KittyDeleteImage(id int) string {
	return fmt.Sprintf("\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", id)
}

func KittyDeleteAll() string {
	return "\x1b_Ga=d,d=A,q=2\x1b\\"
}

func KittyPlaceholderGrid(id, cols, rows int) string {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if rows > len(kittyDiacritics) {
		rows = len(kittyDiacritics)
	}
	var b strings.Builder
	for r := 0; r < rows; r++ {
		fmt.Fprintf(&b, "\x1b[38;5;%dm", id)
		b.WriteRune(0x10EEEE)
		b.WriteRune(kittyDiacritics[r])
		b.WriteRune(kittyDiacritics[0])
		for c := 1; c < cols; c++ {
			b.WriteRune(0x10EEEE)
		}
		b.WriteString("\x1b[39m")
		if r < rows-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func encodeFastPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func RenderKittyBannerPNG(cols, rows int, phase float64, pulses []SignalPulse) ([]byte, error) {
	if cols < 4 {
		cols = 4
	}
	if rows < 1 {
		rows = 1
	}
	w := min(1600, cols*8)
	h := min(96, rows*16)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	stops := []RGB{ColObsidian, ColSurface, ColEmeraldDeep, ColEmeraldMid, ColPhosphor}

	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		edgeFade := 0.34 + 0.66*(1.0-math.Abs(ny-0.48)*1.55)
		if edgeFade < 0.2 {
			edgeFade = 0.2
		}
		scan := 1.0
		if y%3 == 2 {
			scan = 0.78
		}
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			w1 := 0.5 + 0.5*math.Sin(nx*13.0+phase*1.7+math.Cos(ny*4.0-phase*0.8)*0.6)
			w2 := 0.5 + 0.5*math.Sin(nx*29.0-phase*2.3+ny*5.5)
			w3 := 0.5 + 0.5*math.Cos((nx-0.5)*7.5+phase*0.9)
			val := (0.44*w1 + 0.24*w2 + 0.32*w3) * edgeFade * scan * 0.72

			threshold := bayer8[y%8][x%8] / 64.0
			scaled := val * float64(len(stops)-1)
			idx := clampInt(int(math.Floor(scaled)), 0, len(stops)-2)
			frac := scaled - float64(idx)
			out := stops[idx]
			if frac > threshold {
				out = stops[idx+1]
			}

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
			if pulseSum > 0.02 {
				t := math.Min(1.0, pulseSum)
				out = lerpRGB(out, pulseColor, t*(0.45+0.45*threshold))
			}

			img.SetRGBA(x, y, color.RGBA{R: out.R, G: out.G, B: out.B, A: 255})
		}
	}
	return encodeFastPNG(img)
}

func RenderKittyActivityChartPNG(cols, rows int, buckets []float64) ([]byte, error) {
	if cols < 8 {
		cols = 8
	}
	if rows < 2 {
		rows = 2
	}
	w := min(1600, cols*8)
	h := min(128, rows*16)
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: ColObsidian.R, G: ColObsidian.G, B: ColObsidian.B, A: 255})
		}
	}

	gridCol := color.RGBA{R: ColBorderDim.R, G: ColBorderDim.G, B: ColBorderDim.B, A: 255}
	for gy := 1; gy < 4; gy++ {
		y := gy * h / 4
		for x := 0; x < w; x++ {
			if (x/6)%2 == 0 {
				img.SetRGBA(x, y, gridCol)
			}
		}
	}
	for gx := 1; gx < 6; gx++ {
		x := gx * w / 6
		for y := 0; y < h; y++ {
			if (y/5)%2 == 0 {
				img.SetRGBA(x, y, gridCol)
			}
		}
	}

	sample := func(x int) float64 {
		if len(buckets) == 0 {
			return 0.04
		}
		if len(buckets) == 1 {
			return clampFloat(buckets[0], 0, 1)
		}
		f := float64(x) / float64(max(1, w-1)) * float64(len(buckets)-1)
		i0 := clampInt(int(math.Floor(f)), 0, len(buckets)-1)
		i1 := min(len(buckets)-1, i0+1)
		t := f - float64(i0)
		return clampFloat(buckets[i0]*(1-t)+buckets[i1]*t, 0, 1)
	}

	padTop := 8.0
	padBot := 6.0
	plotH := float64(h) - padTop - padBot
	crestY := make([]float64, w)
	for x := 0; x < w; x++ {
		v := sample(x)
		y := padTop + (1.0-v)*plotH
		crestY[x] = y

		top := int(math.Floor(y))
		for py := max(0, top); py < h; py++ {
			frac := 1.0 - float64(py-top)/math.Max(1.0, float64(h-top))
			thresh := bayer8[py%8][x%8] / 64.0
			if frac*0.72 > thresh {
				c := lerpRGB(ColEmeraldDeep, ColEmeraldMid, frac)
				img.SetRGBA(x, py, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
			}
		}
	}

	for x := 0; x < w; x++ {
		cy := crestY[x]
		normV := 1.0 - (cy-padTop)/math.Max(1.0, plotH)
		lineCol := lerpRGB(ColPhosphor, ColAmber, math.Max(0, (normV-0.65)/0.35))
		for dy := -3; dy <= 3; dy++ {
			py := int(math.Round(cy)) + dy
			if py < 0 || py >= h {
				continue
			}
			dist := math.Abs(float64(py) - cy)
			if dist <= 1.25 {
				img.SetRGBA(x, py, color.RGBA{R: lineCol.R, G: lineCol.G, B: lineCol.B, A: 255})
			} else if dist <= 3.0 {
				blend := (1.0 - (dist-1.25)/1.75) * 0.45
				prev := img.RGBAAt(x, py)
				c := lerpRGB(RGB{prev.R, prev.G, prev.B}, lineCol, blend)
				img.SetRGBA(x, py, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
			}
		}
	}

	if len(buckets) > 1 {
		for i, v := range buckets {
			if v < 0.72 {
				continue
			}
			cx := int(math.Round(float64(i) / float64(len(buckets)-1) * float64(w-1)))
			cy := int(math.Round(padTop + (1.0-clampFloat(v, 0, 1))*plotH))
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					if dx*dx+dy*dy <= 5 {
						px, py := cx+dx, cy+dy
						if px >= 0 && px < w && py >= 0 && py < h {
							img.SetRGBA(px, py, color.RGBA{R: ColBright.R, G: ColBright.G, B: ColBright.B, A: 255})
						}
					}
				}
			}
		}
	}

	return encodeFastPNG(img)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
