//go:build nogui

package gui

import "errors"

func Run(cfg Config) error {
	return errors.New("relay was built with -tags nogui; GUI is unavailable")
}
