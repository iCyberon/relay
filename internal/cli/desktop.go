package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/icyberon/relay/internal/desktop"
	"github.com/icyberon/relay/internal/gui"
)

func cmdDesktop(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return cmdDesktopStatus(nil, stdout, stderr)
	}
	switch args[0] {
	case "status":
		return cmdDesktopStatus(args[1:], stdout, stderr)
	case "install":
		return cmdDesktopInstall(args[1:], stdout, stderr)
	case "uninstall", "remove":
		return cmdDesktopUninstall(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(args[0], "-") {
			return cmdDesktopStatus(args, stdout, stderr)
		}
		fmt.Fprintf(stderr, "relay desktop: unknown subcommand %q (expected status|install|uninstall)\n", args[0])
		return ExitErr
	}
}

func cmdDesktopStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFS("desktop status", stderr)
	var dir string
	var userOnly, asJSON bool
	fs.StringVar(&dir, "dir", "", "override target directory")
	fs.BoolVar(&userOnly, "user", false, "macOS: check ~/Applications instead of /Applications")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}
	info := desktop.Status(desktop.Options{
		Dir:      dir,
		UserOnly: userOnly,
	})
	if asJSON {
		writeJSON(stdout, info)
		return ExitOK
	}
	if !info.Installed {
		fmt.Fprintf(stdout, "desktop launcher: not installed (%s)\n", info.OS)
		if info.Note != "" {
			fmt.Fprintf(stdout, "  note: %s\n", info.Note)
		}
		fmt.Fprintln(stdout, "  hint: run 'relay desktop install' to add Relay to your app launcher")
		return ExitOK
	}
	state := "outdated"
	if info.UpToDate {
		state = "up-to-date"
	}
	fmt.Fprintf(stdout, "desktop launcher: %s (%s)\n", state, info.OS)
	fmt.Fprintf(stdout, "  path:    %s\n", info.Path)
	if info.IconPath != "" {
		fmt.Fprintf(stdout, "  icon:    %s\n", info.IconPath)
	}
	if info.Version != "" {
		fmt.Fprintf(stdout, "  version: %s\n", info.Version)
	}
	if info.Source != "" {
		fmt.Fprintf(stdout, "  source:  %s\n", info.Source)
	}
	if info.Note != "" {
		fmt.Fprintf(stdout, "  note:    %s\n", info.Note)
	}
	return ExitOK
}

func cmdDesktopInstall(args []string, stdout, stderr io.Writer) int {
	fs := newFS("desktop install", stderr)
	var dir string
	var userOnly, desktopShortcut, dryRun, ifInstalled, asJSON bool
	fs.StringVar(&dir, "dir", "", "override target directory")
	fs.BoolVar(&userOnly, "user", false, "macOS: install to ~/Applications instead of /Applications")
	fs.BoolVar(&desktopShortcut, "desktop-shortcut", false, "Windows: also create a Desktop shortcut")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would be written without modifying files")
	fs.BoolVar(&ifInstalled, "if-installed", false, "only refresh launcher if already installed")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	if !gui.Available() && !dryRun {
		fmt.Fprintln(stderr, "relay desktop install: this binary was built with -tags nogui; rebuild without -tags nogui to install the desktop launcher")
		return ExitErr
	}

	res, err := desktop.Install(desktop.Options{
		Dir:             dir,
		UserOnly:        userOnly,
		DesktopShortcut: desktopShortcut,
		DryRun:          dryRun,
		IfInstalled:     ifInstalled,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay desktop install: %v\n", err)
		return ExitErr
	}
	if asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if res.Action == "skipped" {
		if res.Note != "" {
			fmt.Fprintf(stdout, "skipped: %s\n", res.Note)
		} else {
			fmt.Fprintln(stdout, "skipped")
		}
		return ExitOK
	}
	if res.DryRun {
		fmt.Fprintf(stdout, "would install Relay desktop launcher (%s) -> %s\n", res.OS, res.Path)
		for _, p := range res.Paths {
			fmt.Fprintf(stdout, "  - %s\n", p)
		}
		if res.Note != "" {
			fmt.Fprintf(stdout, "note: %s\n", res.Note)
		}
		return ExitOK
	}
	fmt.Fprintf(stdout, "%s Relay desktop launcher -> %s\n", res.Action, res.Path)
	if res.Note != "" {
		fmt.Fprintf(stdout, "note: %s\n", res.Note)
	}
	return ExitOK
}

func cmdDesktopUninstall(args []string, stdout, stderr io.Writer) int {
	fs := newFS("desktop uninstall", stderr)
	var dir string
	var userOnly, dryRun, asJSON bool
	fs.StringVar(&dir, "dir", "", "override target directory")
	fs.BoolVar(&userOnly, "user", false, "macOS: uninstall from ~/Applications instead of /Applications")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would be removed without deleting files")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	res, err := desktop.Uninstall(desktop.Options{
		Dir:      dir,
		UserOnly: userOnly,
		DryRun:   dryRun,
	})
	if err != nil {
		fmt.Fprintf(stderr, "relay desktop uninstall: %v\n", err)
		return ExitErr
	}
	if asJSON {
		writeJSON(stdout, res)
		return ExitOK
	}
	if res.Action == "skipped" {
		if res.Note != "" {
			fmt.Fprintf(stdout, "skipped: %s\n", res.Note)
		} else {
			fmt.Fprintln(stdout, "skipped")
		}
		return ExitOK
	}
	if res.DryRun {
		fmt.Fprintf(stdout, "would remove Relay desktop launcher (%s):\n", res.OS)
		for _, p := range res.Paths {
			fmt.Fprintf(stdout, "  - %s\n", p)
		}
		return ExitOK
	}
	fmt.Fprintf(stdout, "removed Relay desktop launcher:\n")
	for _, p := range res.Paths {
		fmt.Fprintf(stdout, "  - %s\n", p)
	}
	return ExitOK
}
