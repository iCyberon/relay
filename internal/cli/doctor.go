package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/icyberon/relay/internal/buildinfo"
	"github.com/icyberon/relay/internal/desktop"
	"github.com/icyberon/relay/internal/harness"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/rex"
	"github.com/icyberon/relay/internal/skill"
	"github.com/icyberon/relay/internal/store"
	"github.com/icyberon/relay/internal/updater"
)

type doctorReport struct {
	Version         string `json:"version"`
	BinaryPath      string `json:"binary_path"`
	StoreDir        string `json:"store_dir"`
	StoreWritable   bool   `json:"store_writable"`
	StoreError      string `json:"store_error,omitempty"`
	TotalRooms      int    `json:"total_rooms"`
	ActiveRooms     int    `json:"active_rooms"`
	StaleRooms      int    `json:"stale_rooms"`
	AutoClean       bool   `json:"auto_clean"`
	CleanOlderThan  string `json:"clean_older_than"`
	HarnessesFound  int    `json:"harnesses_detected"`
	SkillsInstalled int    `json:"skills_installed"`
	SkillsOutdated  int    `json:"skills_outdated"`
	RexDetected     bool   `json:"rex_detected,omitempty"`
	RexBlock        string `json:"rex_block,omitempty"`
	RexVersion      string `json:"rex_version,omitempty"`
	RexResumeReady  bool   `json:"rex_resume_ready,omitempty"`
	MinamoEnabled   bool   `json:"minamo_enabled,omitempty"`
	MinamoMode      string `json:"minamo_mode,omitempty"`
	MinamoAPIURL    string `json:"minamo_api_url,omitempty"`
	MinamoKeySource string `json:"minamo_key_source,omitempty"`
	MinamoKeyKind     string `json:"minamo_key_kind,omitempty"`
	MemoryOnboarded   bool   `json:"memory_onboarded"`
	MemoryMode        string `json:"memory_mode,omitempty"`
	MemoryWriteTarget string `json:"memory_write_target,omitempty"`
	MemorySources     int    `json:"memory_sources"`
	DesktopInstalled  bool   `json:"desktop_installed"`
	DesktopUpToDate   bool   `json:"desktop_up_to_date"`
	DesktopPath       string `json:"desktop_path,omitempty"`
	LatestVersion     string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available,omitempty"`
	UpdateError     string `json:"update_error,omitempty"`
}

func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs := newFS("doctor", stderr)
	var storeDir string
	var checkUpdate, asJSON bool
	fs.StringVar(&storeDir, "store", "", "override relay store path")
	fs.BoolVar(&checkUpdate, "check-update", false, "query GitHub Releases for latest version")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return ExitErr
	}

	st := store.New(storeDir)
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	rep := doctorReport{
		Version:    buildinfo.Version,
		BinaryPath: exe,
		StoreDir:   st.BaseDir,
	}

	rexEnv := rex.Detect()
	rep.RexDetected = rexEnv.InRex
	rep.RexBlock = rexEnv.BlockID
	rep.RexVersion = rexEnv.TermVersion
	rep.RexResumeReady = rexEnv.ResumeReady
	if rexEnv.BinaryPath != "" && rep.RexVersion == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		if info, err := rex.Whoami(ctx); err == nil {
			rep.RexVersion = info.RexVersion
		}
		cancel()
	}

	if err := store.CheckWritable(st.BaseDir); err != nil {
		rep.StoreError = err.Error()
	} else {
		rep.StoreWritable = true
	}

	cfg := st.LoadConfig()
	rep.AutoClean = cfg.AutoClean
	rep.CleanOlderThan = cfg.CleanOlderThan
	rep.MinamoEnabled = cfg.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1"
	rep.MinamoMode = minamo.NormalizeMode(cfg.Minamo.Mode)
	if rk, err := minamo.ResolveKey(cfg.Minamo); err == nil {
		rep.MinamoAPIURL = rk.APIURL
		rep.MinamoKeySource = rk.Source
		rep.MinamoKeyKind = rk.Kind
	}
	rep.MemoryOnboarded = cfg.Memory.Onboarded
	rep.MemoryMode = memory.NormalizeMode(cfg.Memory.Mode)
	rep.MemoryWriteTarget = memory.NormalizeWriteTarget(cfg.Memory.WriteTarget)
	if room, err := store.ResolveRoom("", "."); err == nil {
		rep.MemorySources = len(memory.Open(st, room, "").Sources())
	}
	olderThan, err := store.ParseDurationDays(cfg.CleanOlderThan)
	if err != nil {
		olderThan = 7 * 24 * time.Hour
	}
	if rooms, err := st.ListRooms(); err == nil {
		rep.TotalRooms = len(rooms)
		now := time.Now().UTC()
		for _, r := range rooms {
			if r.ActivePeers > 0 {
				rep.ActiveRooms++
			} else if !r.LastActivity.IsZero() && now.Sub(r.LastActivity) >= olderThan {
				rep.StaleRooms++
			}
		}
	}

	home, _ := os.UserHomeDir()
	rep.HarnessesFound = len(harness.Detect(home))
	if statuses, err := skill.Status(); err == nil {
		for _, s := range statuses {
			if s.State == "up-to-date" {
				rep.SkillsInstalled++
			} else if s.State == "outdated" {
				rep.SkillsInstalled++
				rep.SkillsOutdated++
			}
		}
	}

	desk := desktop.Status(desktop.Options{})
	rep.DesktopInstalled = desk.Installed
	rep.DesktopUpToDate = desk.UpToDate
	rep.DesktopPath = desk.Path

	if checkUpdate {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		chk, err := updater.Check(ctx, updater.Config{CurrentVersion: buildinfo.Version})
		if err != nil {
			rep.UpdateError = err.Error()
		} else {
			rep.LatestVersion = chk.LatestVersion
			rep.UpdateAvailable = chk.UpdateAvailable
		}
	}

	if asJSON {
		writeJSON(stdout, rep)
		return ExitOK
	}

	okMark := "ok"
	if !rep.StoreWritable {
		okMark = "FAIL: " + rep.StoreError
	}
	fmt.Fprintf(stdout, "relay doctor (%s)\n", rep.Version)
	fmt.Fprintf(stdout, "  binary:     %s\n", rep.BinaryPath)
	fmt.Fprintf(stdout, "  store:      %s (%s)\n", rep.StoreDir, okMark)
	fmt.Fprintf(stdout, "  rooms:      %d total, %d active, %d stale (>%s)\n", rep.TotalRooms, rep.ActiveRooms, rep.StaleRooms, rep.CleanOlderThan)
	fmt.Fprintf(stdout, "  auto-clean: %v (run 'relay clean --auto-clean on' to enable)\n", rep.AutoClean)
	fmt.Fprintf(stdout, "  harnesses:  %d detected, %d skills installed, %d outdated\n", rep.HarnessesFound, rep.SkillsInstalled, rep.SkillsOutdated)
	if rep.RexDetected {
		parts := []string{"detected"}
		if rep.RexVersion != "" {
			parts = append(parts, rep.RexVersion)
		}
		if rep.RexBlock != "" {
			parts = append(parts, "block="+rex.ShortBlockID(rep.RexBlock))
		}
		parts = append(parts, fmt.Sprintf("resume=%v", rep.RexResumeReady))
		fmt.Fprintf(stdout, "  rex:        %s\n", strings.Join(parts, ", "))
	} else {
		fmt.Fprintf(stdout, "  rex:        not detected\n")
	}
	if rep.MinamoEnabled || rep.MinamoKeySource != "none" {
		mKey := rep.MinamoKeySource
		if rep.MinamoKeyKind != "" {
			mKey += "/" + rep.MinamoKeyKind
		}
		fmt.Fprintf(stdout, "  minamo:     enabled=%v mode=%s key=%s (%s)\n", rep.MinamoEnabled, rep.MinamoMode, mKey, rep.MinamoAPIURL)
	} else {
		fmt.Fprintf(stdout, "  minamo:     not configured\n")
	}
	fmt.Fprintf(stdout, "  memory:     mode=%s write=%s onboarded=%v sources=%d\n", rep.MemoryMode, rep.MemoryWriteTarget, rep.MemoryOnboarded, rep.MemorySources)
	if rep.DesktopInstalled {
		state := "outdated"
		if rep.DesktopUpToDate {
			state = "up-to-date"
		}
		fmt.Fprintf(stdout, "  desktop:    %s (%s)\n", state, rep.DesktopPath)
	} else {
		fmt.Fprintf(stdout, "  desktop:    not installed\n")
	}
	if rep.SkillsOutdated > 0 {
		fmt.Fprintf(stdout, "  hint:       run 'relay skills update' to refresh %d outdated skill(s)\n", rep.SkillsOutdated)
	}
	if !rep.DesktopInstalled {
		fmt.Fprintf(stdout, "  hint:       run 'relay desktop install' to add Relay to your app launcher\n")
	} else if !rep.DesktopUpToDate {
		fmt.Fprintf(stdout, "  hint:       run 'relay desktop install' to refresh the outdated desktop launcher\n")
	}
	if rep.StaleRooms >= 3 && !rep.AutoClean {
		fmt.Fprintf(stdout, "  hint:       run 'relay clean' to remove %d stale idle room(s)\n", rep.StaleRooms)
	}
	if checkUpdate {
		if rep.UpdateError != "" {
			fmt.Fprintf(stdout, "  update:     error (%s)\n", rep.UpdateError)
		} else if rep.UpdateAvailable {
			fmt.Fprintf(stdout, "  update:     %s -> %s available (run 'relay update')\n", rep.Version, rep.LatestVersion)
		} else {
			fmt.Fprintf(stdout, "  update:     up to date (%s)\n", rep.LatestVersion)
		}
	}
	return ExitOK
}
