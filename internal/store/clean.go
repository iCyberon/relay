package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const storeConfigFile = "config.json"

func ParseDurationDays(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 7 * 24 * time.Hour, nil
	}
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(s)
}

func (s *Store) configPath() string {
	return filepath.Join(s.BaseDir, storeConfigFile)
}

func (s *Store) LoadConfig() StoreConfig {
	cfg := StoreConfig{CleanOlderThan: "7d"}
	if err := readJSON(s.configPath(), &cfg); err == nil {
		if strings.TrimSpace(cfg.CleanOlderThan) == "" {
			cfg.CleanOlderThan = "7d"
		}
	}
	return cfg
}

func (s *Store) SaveConfig(cfg StoreConfig) error {
	if strings.TrimSpace(cfg.CleanOlderThan) == "" {
		cfg.CleanOlderThan = "7d"
	}
	if err := os.MkdirAll(s.BaseDir, 0o755); err != nil {
		return err
	}
	return writeJSONAtomic(s.configPath(), cfg)
}

func (s *Store) Clean(opts CleanOptions) (CleanResult, error) {
	rooms, err := s.ListRooms()
	if err != nil {
		return CleanResult{}, err
	}
	threshold := opts.OlderThan
	if threshold <= 0 {
		threshold = 7 * 24 * time.Hour
	}

	now := time.Now().UTC()
	res := CleanResult{DryRun: opts.DryRun}
	for _, r := range rooms {
		if r.ActivePeers > 0 {
			res.Kept++
			continue
		}
		stale := !r.LastActivity.IsZero() && now.Sub(r.LastActivity) >= threshold
		empty := opts.IncludeEmpty && r.TotalEvents == 0
		if !stale && !empty {
			res.Kept++
			continue
		}
		if !opts.DryRun {
			if err := os.RemoveAll(s.RoomPath(r.Meta.ID)); err != nil {
				return res, fmt.Errorf("remove room %s: %w", r.Meta.ID, err)
			}
		}
		res.Removed = append(res.Removed, r)
	}
	return res, nil
}

func (s *Store) CheckCleanupAdvice() (CleanupAdvice, error) {
	cfg := s.LoadConfig()
	olderThan, err := ParseDurationDays(cfg.CleanOlderThan)
	if err != nil {
		olderThan = 7 * 24 * time.Hour
		cfg.CleanOlderThan = "7d"
	}

	now := time.Now().UTC()
	advice := CleanupAdvice{
		OlderThan: cfg.CleanOlderThan,
		AutoClean: cfg.AutoClean,
	}

	if cfg.AutoClean && (cfg.LastAutoClean.IsZero() || now.Sub(cfg.LastAutoClean) >= 6*time.Hour) {
		res, err := s.Clean(CleanOptions{OlderThan: olderThan, IncludeEmpty: true})
		if err != nil {
			return advice, err
		}
		cfg.LastAutoClean = now
		_ = s.SaveConfig(cfg)
		advice.AutoCleaned = len(res.Removed)
		if advice.AutoCleaned > 0 {
			advice.Message = fmt.Sprintf("auto-cleaned %d idle room(s) older than %s", advice.AutoCleaned, cfg.CleanOlderThan)
		}
		return advice, nil
	}

	rooms, err := s.ListRooms()
	if err != nil {
		return advice, err
	}
	idleTotal := 0
	for _, r := range rooms {
		if r.ActivePeers > 0 {
			continue
		}
		idleTotal++
		if !r.LastActivity.IsZero() && now.Sub(r.LastActivity) >= olderThan {
			advice.StaleCount++
		}
	}
	if (advice.StaleCount >= 3 || idleTotal >= 12) && (cfg.LastCleanPrompt.IsZero() || now.Sub(cfg.LastCleanPrompt) >= 24*time.Hour) {
		advice.Suggest = true
		count := advice.StaleCount
		if count == 0 {
			count = idleTotal
		}
		advice.Message = fmt.Sprintf("%d idle rooms (older than %s) — run 'relay clean' or 'relay clean --auto-clean on'", count, cfg.CleanOlderThan)
		cfg.LastCleanPrompt = now
		_ = s.SaveConfig(cfg)
	}
	return advice, nil
}
