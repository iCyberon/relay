package tui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/store"
)

func ShouldNotifyEvent(ev store.Event) (string, string, bool) {
	switch ev.Type {
	case store.EventTypeMsg:
		if ev.To == "human" {
			return fmt.Sprintf("relay: %s → @human", ev.From), ev.Body, true
		}
		if ev.Kind == store.KindQuestion {
			return fmt.Sprintf("relay: question from %s", ev.From), ev.Body, true
		}
	case store.EventTypePeerPing:
		return "relay: liveness ping", ev.Body, true
	}
	return "", "", false
}

func sanitizeNotifyText(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\x07", "")
	s = strings.ReplaceAll(s, "\x1b", "")
	return truncate(strings.TrimSpace(s), 140)
}

func FormatOSC9(title, body string) string {
	msg := sanitizeNotifyText(title)
	if b := sanitizeNotifyText(body); b != "" {
		msg += " — " + b
	}
	return "\x1b]9;" + msg + "\x07"
}

func SendNotification(mode, title, body string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "auto"
	}
	switch m {
	case "off", "none", "0", "false":
		return ""
	case "bell":
		return "\a"
	case "osc9":
		return FormatOSC9(title, body)
	case "desktop":
		if runtime.GOOS == "darwin" {
			t := strings.ReplaceAll(sanitizeNotifyText(title), `"`, `'`)
			b := strings.ReplaceAll(sanitizeNotifyText(body), `"`, `'`)
			script := fmt.Sprintf(`display notification "%s" with title "%s"`, b, t)
			go func() {
				_ = exec.Command("osascript", "-e", script).Run()
			}()
		}
		return "\a"
	default:
		if rex.InRex() {
			return "\a"
		}
		return FormatOSC9(title, body) + "\a"
	}
}
