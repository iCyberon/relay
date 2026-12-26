package skill

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/icyberon/relay/internal/buildinfo"
	"github.com/icyberon/relay/internal/harness"
)

//go:embed SKILL.md
var Content string

var versionMarkerRE = regexp.MustCompile(`<!--\s*relay-skill-version:\s*([^\s>]+)\s*-->`)

type InstallResult struct {
	Target      string `json:"target"`
	DisplayName string `json:"display_name"`
	Path        string `json:"path"`
	Detected    bool   `json:"detected"`
	Status      string `json:"status"`
}

type SkillStatus struct {
	Target           string `json:"target"`
	DisplayName      string `json:"display_name"`
	Path             string `json:"path"`
	Detected         bool   `json:"detected"`
	State            string `json:"state"`
	InstalledVersion string `json:"installed_version,omitempty"`
	CurrentVersion   string `json:"current_version"`
}

func Render() string {
	return strings.ReplaceAll(Content, "{{VERSION}}", buildinfo.Version)
}

func ParseInstalledVersion(content string) string {
	m := versionMarkerRE.FindStringSubmatch(content)
	if len(m) < 2 {
		return "unknown"
	}
	return strings.TrimSpace(m[1])
}

func Targets() (map[string]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	out := make(map[string]string, len(harness.All()))
	for _, spec := range harness.All() {
		out[spec.ID] = filepath.Join(home, spec.SkillRelPath)
	}
	return out, nil
}

func Status() ([]SkillStatus, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	return StatusInHome(home), nil
}

func StatusInHome(home string) []SkillStatus {
	rendered := []byte(Render())
	all := harness.All()
	out := make([]SkillStatus, 0, len(all))
	for _, spec := range all {
		path := filepath.Join(home, spec.SkillRelPath)
		detected := harness.IsDetected(spec, home)
		st := SkillStatus{
			Target:         spec.ID,
			DisplayName:    spec.DisplayName,
			Path:           path,
			Detected:       detected,
			State:          "not-installed",
			CurrentVersion: buildinfo.Version,
		}
		if data, err := os.ReadFile(path); err == nil {
			st.InstalledVersion = ParseInstalledVersion(string(data))
			if bytes.Equal(data, rendered) {
				st.State = "up-to-date"
			} else {
				st.State = "outdated"
			}
		}
		out = append(out, st)
	}
	return out
}

func Install(target string, dryRun bool) ([]InstallResult, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	return InstallInHome(home, target, dryRun)
}

func InstallInHome(home, target string, dryRun bool) ([]InstallResult, error) {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = "all"
	}

	var selected []harness.Spec
	switch target {
	case "all":
		selected = harness.All()
	case "detected":
		selected = harness.Detect(home)
		if len(selected) == 0 {
			if agy, ok := harness.Lookup("antigravity"); ok {
				selected = []harness.Spec{agy}
			}
		}
	default:
		seen := make(map[string]bool)
		for _, raw := range strings.Split(target, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			spec, ok := harness.Lookup(raw)
			if !ok {
				return nil, fmt.Errorf("unknown harness %q (run `relay harnesses` to list supported targets)", raw)
			}
			if !seen[spec.ID] {
				seen[spec.ID] = true
				selected = append(selected, spec)
			}
		}
		if len(selected) == 0 {
			return nil, fmt.Errorf("no valid targets specified")
		}
	}

	rendered := []byte(Render())
	results := make([]InstallResult, 0, len(selected))
	for _, spec := range selected {
		res, err := writeOneSkill(home, spec, rendered, dryRun, false)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

func UpdateInstalled(includeDetected, dryRun bool) ([]InstallResult, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	return UpdateInstalledInHome(home, includeDetected, dryRun)
}

func UpdateInstalledInHome(home string, includeDetected, dryRun bool) ([]InstallResult, error) {
	rendered := []byte(Render())
	var results []InstallResult
	for _, spec := range harness.All() {
		path := filepath.Join(home, spec.SkillRelPath)
		_, statErr := os.Stat(path)
		installed := statErr == nil
		detected := harness.IsDetected(spec, home)
		if !installed && !(includeDetected && detected) {
			continue
		}
		res, err := writeOneSkill(home, spec, rendered, dryRun, true)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

func writeOneSkill(home string, spec harness.Spec, rendered []byte, dryRun, updateMode bool) (InstallResult, error) {
	path := filepath.Join(home, spec.SkillRelPath)
	detected := harness.IsDetected(spec, home)
	res := InstallResult{
		Target:      spec.ID,
		DisplayName: spec.DisplayName,
		Path:        path,
		Detected:    detected,
	}

	existing, err := os.ReadFile(path)
	existed := err == nil
	if existed && bytes.Equal(existing, rendered) {
		res.Status = "up-to-date"
		return res, nil
	}

	if dryRun {
		if updateMode {
			if existed {
				res.Status = "would-update"
			} else {
				res.Status = "would-install"
			}
		} else {
			res.Status = "dry-run"
		}
		return res, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return res, fmt.Errorf("create dir for %s: %w", spec.ID, err)
	}
	if err := os.WriteFile(path, rendered, 0o644); err != nil {
		return res, fmt.Errorf("write skill for %s: %w", spec.ID, err)
	}
	if existed {
		res.Status = "updated"
	} else {
		res.Status = "installed"
	}
	return res, nil
}

func CodexHookSnippet(roomFlag, dirFlag, agentName string) string {
	if strings.TrimSpace(agentName) == "" {
		agentName = "codex"
	}
	var args []string
	args = append(args, "relay", "inbox", "--as", agentName, "--exit-if-unread")
	if strings.TrimSpace(roomFlag) != "" {
		args = append(args, "--room", roomFlag)
	} else if strings.TrimSpace(dirFlag) != "" {
		args = append(args, "--dir", dirFlag)
	} else {
		args = append(args, "--dir", ".")
	}
	cmd := strings.Join(args, " ")

	return fmt.Sprintf(`# Add to ~/.codex/config.toml (then run /hooks inside Codex to trust it)
[features]
hooks = true

[[hooks.Stop]]
[[hooks.Stop.hooks]]
type = "command"
command = "%s"
`, cmd)
}
