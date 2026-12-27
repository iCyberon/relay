package tui

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func TestDetectKittyGraphics(t *testing.T) {
	t.Setenv("RELAY_GRAPHICS", "")
	t.Setenv("TMUX", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "rex")

	if DetectKittyGraphics("off") {
		t.Fatal("expected off to disable kitty graphics")
	}
	if !DetectKittyGraphics("kitty") {
		t.Fatal("expected explicit kitty mode to enable")
	}
	if DetectKittyGraphics("auto") {
		t.Fatal("expected auto to disable on unknown TERM_PROGRAM")
	}

	t.Setenv("TERM_PROGRAM", "ghostty")
	if !DetectKittyGraphics("auto") {
		t.Fatal("expected auto to enable on Ghostty without tmux")
	}

	t.Setenv("TMUX", "/tmp/tmux-1000/default,123,0")
	if DetectKittyGraphics("auto") {
		t.Fatal("expected auto to disable inside tmux")
	}
}

func TestKittyPNGRenderAndProtocol(t *testing.T) {
	pulses := []SignalPulse{{OriginX: 0.35, Age: 0.4, Intensity: 0.9, Color: harnessRGB("claude")}}
	banner, err := RenderKittyBannerPNG(80, 3, 1.2, pulses)
	if err != nil {
		t.Fatalf("RenderKittyBannerPNG: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(banner))
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		t.Fatalf("invalid banner PNG: %v %+v", err, cfg)
	}

	chart, err := RenderKittyActivityChartPNG(60, 4, []float64{0.1, 0.4, 0.9, 0.2, 0.75, 0.5})
	if err != nil {
		t.Fatalf("RenderKittyActivityChartPNG: %v", err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(chart)); err != nil {
		t.Fatalf("invalid chart PNG: %v", err)
	}

	upload := KittyUploadVirtualPNG(banner, 10, 80, 3)
	if !strings.HasPrefix(upload, "\x1b_Ga=T,f=100,U=1,q=2,i=10,c=80,r=3,") || !strings.HasSuffix(upload, "\x1b\\") {
		t.Fatalf("unexpected upload sequence prefix/suffix")
	}

	grid := KittyPlaceholderGrid(10, 20, 3)
	if got := strings.Count(grid, "\n") + 1; got != 3 {
		t.Fatalf("placeholder rows = %d, want 3", got)
	}
	if !strings.ContainsRune(grid, 0x10EEEE) {
		t.Fatal("expected U+10EEEE placeholder rune in grid")
	}
}
