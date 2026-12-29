package tui

import (
	"encoding/base64"
	"os/exec"
	"runtime"
	"strings"
)

func CopyToClipboard(text string) (string, error) {
	osc52 := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"

	candidates := [][]string{
		{"pbcopy"},
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
	}
	if runtime.GOOS == "windows" {
		candidates = [][]string{{"clip"}}
	}
	var lastErr error
	for _, cmdArgs := range candidates {
		if _, err := exec.LookPath(cmdArgs[0]); err != nil {
			continue
		}
		cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return osc52, nil
		} else {
			lastErr = err
		}
	}
	return osc52, lastErr
}
