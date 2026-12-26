package buildinfo

import (
	"os"
	"strings"
)

var (
	Version = "0.1.0-dev"
	Commit  = "none"
	Date    = "unknown"
	Repo    = "icyberon/relay"
)

func EffectiveRepo(override string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("RELAY_REPO")); v != "" {
		return v
	}
	return Repo
}
