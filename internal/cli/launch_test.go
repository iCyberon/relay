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
		// Clicking Relay.app must still launch the GUI even if LaunchDefault is set to "tui".
		gotGUI, gotMode := resolveLaunchTarget(nonTTY, nonTTY, "/Applications/Relay.app/Contents/MacOS/relay", store.GUIConfig{LaunchDefault: "tui"}, false, false, false, false)
		if !gotGUI || gotMode != "window" {
			t.Fatalf("macOS .app with tui default got (%v, %q), want (true, %q)", gotGUI, gotMode, "window")
		}
	}
}

func TestStripSystemLaunchArgs(t *testing.T) {
	in := []string{"-psn_0_123456", "--window", "-psn_0_999"}
	got := stripSystemLaunchArgs(in)
	if len(got) != 1 || got[0] != "--window" {
		t.Fatalf("stripSystemLaunchArgs(%v) = %v, want [--window]", in, got)
	}
	if out := stripSystemLaunchArgs(nil); len(out) != 0 {
		t.Fatalf("stripSystemLaunchArgs(nil) = %v, want empty", out)
	}
}
