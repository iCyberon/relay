//go:build nogui

package gui

import "errors"

// Available reports whether this binary includes the native GUI.
func Available() bool { return false }

func Run(cfg Config) error {
	return errors.New("relay was built with -tags nogui; GUI is unavailable")
}
