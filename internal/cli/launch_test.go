package cli

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/icyberon/relay/internal/store"
)

func TestResolveLaunchTarget(t *testing.T) {
	nonTTY := &bytes.Buffer{}

	tests := []struct {
		name         string
		exe          string
		cfg          store.GUIConfig
		forceGUI     bool
		forceTUI     bool
		forceMenubar bool
		forceWindow  bool
		wantGUI      bool
		wantMode     string
	}{
		{
			name:     "non-tty auto opens gui window",
			cfg:      store.GUIConfig{},
			wantGUI:  true,
			wantMode: "window",
		},
		{
			name:     "non-tty auto respects configured menubar",
			cfg:      store.GUIConfig{Mode: "menubar"},
			wantGUI:  true,
			wantMode: "menubar",
		},
		{
			name:     "configured tui overrides non-tty auto",
			cfg:      store.GUIConfig{LaunchDefault: "tui"},
			wantGUI:  false,
			wantMode: "window",
		},
		{
			name:     "force tui wins over configured gui",
			cfg:      store.GUIConfig{LaunchDefault: "gui"},
			forceTUI: true,
			wantGUI:  false,
			wantMode: "window",
		},
		{
			name:         "force menubar overrides mode and tui default",
			cfg:          store.GUIConfig{Mode: "window", LaunchDefault: "tui"},
			forceMenubar: true,
			wantGUI:      true,
			wantMode:     "menubar",
		},
		{
			name:        "force window overrides menubar config",
			cfg:         store.GUIConfig{Mode: "menubar", LaunchDefault: "tui"},
			forceWindow: true,
			wantGUI:     true,
			wantMode:    "window",
		},
		{
			name:     "force gui uses configured mode",
			cfg:      store.GUIConfig{Mode: "menubar", LaunchDefault: "tui"},
			forceGUI: true,
			wantGUI:  true,
			wantMode: "menubar",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotGUI, gotMode := resolveLaunchTarget(nonTTY, nonTTY, tc.exe, tc.cfg, tc.forceGUI, tc.forceTUI, tc.forceMenubar, tc.forceWindow)
			if gotGUI != tc.wantGUI || gotMode != tc.wantMode {
				t.Fatalf("got (%v, %q), want (%v, %q)", gotGUI, gotMode, tc.wantGUI, tc.wantMode)
			}
		})
	}

	if runtime.GOOS == "darwin" {
		if !isMacAppBundle("/Applications/Relay.app/Contents/MacOS/relay") {
			t.Fatal("expected macOS .app bundle detected")
		}
		if isMacAppBundle("/opt/homebrew/bin/relay") {
			t.Fatal("did not expect plain binary detected as .app bundle")
		}
	}
}
