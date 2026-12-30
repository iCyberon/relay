package cli

import (
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/icyberon/relay/internal/store"
)

func isInteractiveTTY(r io.Reader, w io.Writer) bool {
	inFile, okIn := r.(*os.File)
	outFile, okOut := w.(*os.File)
	if !okIn || !okOut || inFile == nil || outFile == nil {
		return false
	}
	inInfo, err := inFile.Stat()
	if err != nil {
		return false
	}
	outInfo, err := outFile.Stat()
	if err != nil {
		return false
	}
	return (inInfo.Mode()&os.ModeCharDevice) != 0 && (outInfo.Mode()&os.ModeCharDevice) != 0
}

func stripSystemLaunchArgs(args []string) []string {
	if len(args) == 0 {
		return args
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		// macOS LaunchServices passes -psn_0_123456 when launching older/some .app bundles.
		if strings.HasPrefix(a, "-psn_") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func isMacAppBundle(exePath string) bool {
	return runtime.GOOS == "darwin" && strings.Contains(exePath, ".app/Contents/MacOS/")
}

func resolveLaunchTarget(
	stdin io.Reader,
	stdout io.Writer,
	exePath string,
	cfg store.GUIConfig,
	forceGUI, forceTUI, forceMenubar, forceWindow bool,
) (useGUI bool, guiMode string) {
	if forceMenubar {
		guiMode = "menubar"
	} else if forceWindow {
		guiMode = "window"
	} else {
		guiMode = store.NormalizeGUIMode(cfg.Mode)
	}

	if forceGUI || forceMenubar || forceWindow {
		return true, guiMode
	}
	if forceTUI {
		return false, guiMode
	}
	if isMacAppBundle(exePath) {
		return true, guiMode
	}

	switch store.NormalizeLaunchDefault(cfg.LaunchDefault) {
	case "gui":
		return true, guiMode
	case "tui":
		return false, guiMode
	default:
		if !isInteractiveTTY(stdin, stdout) {
			return true, guiMode
		}
		return false, guiMode
	}
}
