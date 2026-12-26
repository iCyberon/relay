package tui

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDitherRenderers(t *testing.T) {
	pulses := []SignalPulse{
		{OriginX: 0.25, Age: 0.4, Intensity: 0.9, Color: harnessRGB("claude")},
		{OriginX: 0.72, Age: 1.1, Intensity: 0.7, Color: harnessRGB("antigravity")},
	}

	for _, w := range []int{10, 40, 120, 200} {
		banner := RenderSignalBanner(w, 3, 1.25, pulses)
		if !utf8.ValidString(banner) {
			t.Fatalf("banner invalid UTF-8 at width %d", w)
		}
		if got := strings.Count(banner, "\n") + 1; got != 3 {
			t.Fatalf("banner rows = %d, want 3 at width %d", got, w)
		}

		bar := RenderDitherBar(w, 0.65, ColPhosphor)
		if !utf8.ValidString(bar) {
			t.Fatalf("bar invalid UTF-8 at width %d", w)
		}

		wave := RenderBrailleWave([]float64{0.1, 0.5, 0.9, 0.3, 0.7}, w/2, 3, 0.8)
		if !utf8.ValidString(wave) {
			t.Fatalf("wave invalid UTF-8 at width %d", w)
		}
		if got := strings.Count(wave, "\n") + 1; got != 3 {
			t.Fatalf("wave rows = %d, want 3 at width %d", got, w)
		}
	}

	quiet := RenderSignalBanner(60, 2, 0.5, nil)
	loud := RenderSignalBanner(60, 2, 0.5, pulses)
	if quiet == loud {
		t.Fatal("expected active SignalPulse to change RenderSignalBanner output")
	}
}
