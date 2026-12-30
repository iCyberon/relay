package desktop

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// MarkRects defines Relay's geometric mark on a 32x32 grid: a room and four agents.
var MarkRects = []image.Rectangle{
	image.Rect(13, 13, 19, 19),
	image.Rect(6, 11, 9, 21),
	image.Rect(23, 11, 26, 21),
	image.Rect(11, 6, 21, 9),
	image.Rect(11, 23, 21, 26),
}

// AppIconImage renders Relay's app icon using analytic SDF anti-aliasing.
// The dark squircle badge fills ~80% of the canvas (~10% margin per side) to
// match native macOS Dock/Spotlight optical sizing while looking crisp on
// Linux and Windows launchers as well.
func AppIconImage(size int) *image.NRGBA {
	if size <= 0 {
		size = 512
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fsize := float64(size)
	cx := fsize * 0.5
	cy := fsize * 0.5

	// Badge geometry in normalized [0..1] space centered at (0.5, 0.5).
	badgeHalf := fsize * 0.405
	// Squircle corner radius (~22.5% of badge width for Apple HIG feel).
	badgeRad := badgeHalf * 0.45

	// Mark geometry: map the 32x32 grid inside the badge with generous breathing room.
	markSpan := badgeHalf * 1.48
	markOriginX := cx - markSpan*0.5
	markOriginY := cy - markSpan*0.5
	markScale := markSpan / 32.0

	type markBox struct {
		cx, cy, hx, hy, r float64
	}
	boxes := make([]markBox, len(MarkRects))
	for i, mr := range MarkRects {
		x0 := markOriginX + float64(mr.Min.X)*markScale
		y0 := markOriginY + float64(mr.Min.Y)*markScale
		x1 := markOriginX + float64(mr.Max.X)*markScale
		y1 := markOriginY + float64(mr.Max.Y)*markScale
		hx := (x1 - x0) * 0.5
		hy := (y1 - y0) * 0.5
		// Subtle rounded corners on the geometric mark bars.
		r := math.Min(hx, hy) * 0.22
		boxes[i] = markBox{
			cx: (x0 + x1) * 0.5,
			cy: (y0 + y1) * 0.5,
			hx: hx,
			hy: hy,
			r:  r,
		}
	}

	// Precompute glow radius for soft center phosphor aura.
	glowRadius := badgeHalf * 0.92
	borderWidth := math.Max(1.0, fsize*0.008)

	// Base colors.
	bgTopR, bgTopG, bgTopB := 0x1C/255.0, 0x22/255.0, 0x1F/255.0
	bgBotR, bgBotG, bgBotB := 0x0B/255.0, 0x0F/255.0, 0x0D/255.0

	markTopR, markTopG, markTopB := 0x52/255.0, 0xFF/255.0, 0xAA/255.0
	markBotR, markBotG, markBotB := 0x26/255.0, 0xE6/255.0, 0x87/255.0

	glowR, glowG, glowB := 0x33/255.0, 0xFF/255.0, 0x99/255.0

	// Subtle drop shadow under the badge for larger sizes.
	shadowOffsetY := fsize * 0.018
	shadowBlur := math.Max(1.0, fsize*0.028)

	for py := 0; py < size; py++ {
		y := float64(py) + 0.5
		// Vertical gradient parameter across the badge height.
		tvBadge := clamp01((y - (cy - badgeHalf)) / (2.0 * badgeHalf))

		bgR := lerp(bgTopR, bgBotR, tvBadge)
		bgG := lerp(bgTopG, bgBotG, tvBadge)
		bgB := lerp(bgTopB, bgBotB, tvBadge)

		mkR := lerp(markTopR, markBotR, tvBadge)
		mkG := lerp(markTopG, markBotG, tvBadge)
		mkB := lerp(markTopB, markBotB, tvBadge)

		for px := 0; px < size; px++ {
			x := float64(px) + 0.5

			// Distance to squircle badge.
			bd := sdSquircle(x-cx, y-cy, badgeHalf, badgeRad)
			badgeAlpha := clamp01(0.5 - bd)

			// Soft drop shadow outside the badge.
			sdShadow := sdSquircle(x-cx, y-(cy+shadowOffsetY), badgeHalf, badgeRad)
			shadowAlpha := 0.0
			if sdShadow > -shadowBlur && sdShadow < shadowBlur*1.8 {
				sh := clamp01(1.0 - (sdShadow+shadowBlur*0.1)/(shadowBlur*1.6))
				shadowAlpha = sh * sh * 0.32
			}

			if badgeAlpha <= 0 && shadowAlpha <= 0 {
				continue
			}

			// Start with shadow behind badge (premultiplied-like blend into transparent canvas).
			outR, outG, outB, outA := 0.0, 0.0, 0.0, shadowAlpha

			if badgeAlpha > 0 {
				r, g, b := bgR, bgG, bgB

				// Soft center phosphor radial glow inside the badge.
				dx := x - cx
				dy := y - cy
				dist := math.Sqrt(dx*dx + dy*dy)
				if dist < glowRadius {
					gt := 1.0 - dist/glowRadius
					glow := gt * gt * 0.14
					r = r + (glowR-r)*glow
					g = g + (glowG-g)*glow
					b = b + (glowB-b)*glow
				}

				// Subtle inner perimeter rim highlight (brighter along top edge).
				if bd > -borderWidth*2.2 && bd < 0.5 {
					inner := clamp01(1.0 + bd/borderWidth)
					// Slight top bias for studio-lit obsidian feel.
					topBias := 1.0 - tvBadge
					rimStrength := (0.06 + 0.11*topBias) * inner
					rimR := 0.90 - 0.30*tvBadge
					rimG := 1.00 - 0.18*tvBadge
					rimB := 0.95 - 0.25*tvBadge
					r = lerp(r, rimR, rimStrength)
					g = lerp(g, rimG, rimStrength)
					b = lerp(b, rimB, rimStrength)
				}

				// Composite Relay's 5-piece mark inside the badge.
				markDist := math.MaxFloat64
				for i := range boxes {
					mb := &boxes[i]
					d := sdRoundedBox(x-mb.cx, y-mb.cy, mb.hx, mb.hy, mb.r)
					if d < markDist {
						markDist = d
					}
				}
				markAlpha := clamp01(0.5 - markDist)
				if markAlpha > 0 {
					// Tiny crisp inner glow around the mark edges for extra polish on large icons.
					r = lerp(r, mkR, markAlpha)
					g = lerp(g, mkG, markAlpha)
					b = lerp(b, mkB, markAlpha)
				} else if markDist < fsize*0.035 {
					haloT := 1.0 - markDist/(fsize*0.035)
					halo := haloT * haloT * 0.18
					r = r + (glowR-r)*halo
					g = g + (glowG-g)*halo
					b = b + (glowB-b)*halo
				}

				// Composite badge over shadow.
				invBA := 1.0 - badgeAlpha
				finalA := badgeAlpha + outA*invBA
				if finalA > 0 {
					outR = (r*badgeAlpha + outR*outA*invBA) / finalA
					outG = (g*badgeAlpha + outG*outA*invBA) / finalA
					outB = (b*badgeAlpha + outB*outA*invBA) / finalA
					outA = finalA
				}
			}

			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(clamp01(outR)*255 + 0.5),
				G: uint8(clamp01(outG)*255 + 0.5),
				B: uint8(clamp01(outB)*255 + 0.5),
				A: uint8(clamp01(outA)*255 + 0.5),
			})
		}
	}
	return img
}

// AppIconPNG renders Relay's app icon as a PNG byte slice.
func AppIconPNG(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, AppIconImage(size))
	return buf.Bytes()
}

// AppIconICNS builds a valid Apple .icns file containing PNG representations
// for all standard and Retina icon slots.
func AppIconICNS() []byte {
	type icnsEntry struct {
		ostype string
		size   int
	}
	entries := []icnsEntry{
		{"icp4", 16},
		{"icp5", 32},
		{"icp6", 64},
		{"ic07", 128},
		{"ic08", 256},
		{"ic09", 512},
		{"ic10", 1024},
		{"ic11", 32},  // 16x16@2x
		{"ic12", 64},  // 32x32@2x
		{"ic13", 256}, // 128x128@2x
		{"ic14", 512}, // 256x256@2x
	}

	cache := make(map[int][]byte, 7)
	getPNG := func(sz int) []byte {
		if b, ok := cache[sz]; ok {
			return b
		}
		b := AppIconPNG(sz)
		cache[sz] = b
		return b
	}

	var body bytes.Buffer
	for _, e := range entries {
		data := getPNG(e.size)
		body.WriteString(e.ostype)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}

	var out bytes.Buffer
	out.Grow(8 + body.Len())
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}

// AppIconICO builds a valid Windows .ico file containing PNG-compressed frames
// at 16, 32, 48, 64, 128, and 256 pixels.
func AppIconICO() []byte {
	sizes := []int{16, 32, 48, 64, 128, 256}
	payloads := make([][]byte, len(sizes))
	for i, sz := range sizes {
		payloads[i] = AppIconPNG(sz)
	}

	var out bytes.Buffer
	// ICONDIR header (6 bytes).
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))            // reserved
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))            // type: icon
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(payloads))) // count

	offset := uint32(6 + 16*len(payloads))
	for i, sz := range sizes {
		dim := uint8(sz)
		if sz >= 256 {
			dim = 0 // 0 means 256 in ICO format
		}
		out.WriteByte(dim)                                              // width
		out.WriteByte(dim)                                              // height
		out.WriteByte(0)                                                // color count
		out.WriteByte(0)                                                // reserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))          // color planes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))         // bits per pixel
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(payloads[i])))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(payloads[i]))
	}
	for _, p := range payloads {
		out.Write(p)
	}
	return out.Bytes()
}

// AppIconSVG returns a crisp standalone SVG version of Relay's app icon for
// Freedesktop scalable icon themes on Linux.
func AppIconSVG() []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024" width="1024" height="1024">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="#1C221F"/>
      <stop offset="100%" stop-color="#0B0F0D"/>
    </linearGradient>
    <radialGradient id="glow" cx="50%" cy="50%" r="48%">
      <stop offset="0%" stop-color="#33FF99" stop-opacity="0.16"/>
      <stop offset="100%" stop-color="#33FF99" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="rim" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="#E6FFF2" stop-opacity="0.22"/>
      <stop offset="100%" stop-color="#99D1B3" stop-opacity="0.06"/>
    </linearGradient>
    <linearGradient id="mark" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="#52FFAA"/>
      <stop offset="100%" stop-color="#26E687"/>
    </linearGradient>
  </defs>
  <rect x="97" y="97" width="830" height="830" rx="186" fill="url(#bg)"/>
  <rect x="97" y="97" width="830" height="830" rx="186" fill="url(#glow)"/>
  <rect x="99" y="99" width="826" height="826" rx="184" fill="none" stroke="url(#rim)" stroke-width="4"/>
  <g fill="url(#mark)">
    <rect x="455" y="455" width="114" height="114" rx="12"/>
    <rect x="322" y="417" width="57" height="190" rx="6"/>
    <rect x="645" y="417" width="57" height="190" rx="6"/>
    <rect x="417" y="322" width="190" height="57" rx="6"/>
    <rect x="417" y="645" width="190" height="57" rx="6"/>
  </g>
</svg>
`)
}

// sdRoundedBox returns signed distance to a box of half-extents (hx, hy) with corner radius r.
func sdRoundedBox(px, py, hx, hy, r float64) float64 {
	qx := math.Abs(px) - hx + r
	qy := math.Abs(py) - hy + r
	outside := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

// sdSquircle approximates Apple's continuous-curvature superellipse rounded square
// with a smooth superellipse corner blend (fast and visually clean across all sizes).
func sdSquircle(px, py, half, r float64) float64 {
	// Blend slightly higher exponent than circular corner via chamfered rounded-box shaping.
	ax := math.Abs(px)
	ay := math.Abs(py)
	inner := half - r
	if ax <= inner || ay <= inner {
		return math.Max(ax, ay) - half
	}
	qx := (ax - inner) / r
	qy := (ay - inner) / r
	// L^p norm with p=2.6 approximates Apple's continuous squircle corner.
	const p = 2.6
	d := math.Pow(math.Pow(qx, p)+math.Pow(qy, p), 1.0/p)
	return (d - 1.0) * r
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
