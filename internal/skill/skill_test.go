package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icyberon/relay/internal/buildinfo"
)

func TestInstallDryRunAndAliases(t *testing.T) {
	home := t.TempDir()

	all, err := InstallInHome(home, "all", true)
	if err != nil {
		t.Fatalf("Install all dry-run: %v", err)
	}
	if len(all) != 25 {
		t.Fatalf("expected 25 targets, got %d", len(all))
	}

	subset, err := InstallInHome(home, "pi-agent,grok-cli,llama,pi", true)
	if err != nil {
		t.Fatalf("Install subset dry-run: %v", err)
	}
	if len(subset) != 3 {
		t.Fatalf("expected 3 deduplicated targets, got %d (%+v)", len(subset), subset)
	}
	if subset[0].Target != "pi" || subset[1].Target != "grok" || subset[2].Target != "meta" {
		t.Fatalf("unexpected resolved targets: %+v", subset)
	}

	if _, err := InstallInHome(home, "unknown-tool", true); err == nil {
		t.Fatal("expected error for unknown target")
	}
}

func TestStatusAndUpdateInstalled(t *testing.T) {
	home := t.TempDir()

	res, err := InstallInHome(home, "claude,pi", false)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(res) != 2 || res[0].Status != "installed" || res[1].Status != "installed" {
		t.Fatalf("unexpected install result: %+v", res)
	}

	res2, err := InstallInHome(home, "claude,pi", false)
	if err != nil {
		t.Fatalf("re-install: %v", err)
	}
	if res2[0].Status != "up-to-date" || res2[1].Status != "up-to-date" {
		t.Fatalf("expected up-to-date, got %+v", res2)
	}

	claudePath := filepath.Join(home, ".claude", "skills", "relay", "SKILL.md")
	if err := os.WriteFile(claudePath, []byte("<!-- relay-skill-version: 0.0.1 -->\nold"), 0o644); err != nil {
		t.Fatal(err)
	}

	statuses := StatusInHome(home)
	found := map[string]SkillStatus{}
	for _, s := range statuses {
		found[s.Target] = s
	}
	if found["claude"].State != "outdated" || found["claude"].InstalledVersion != "0.0.1" {
		t.Fatalf("expected claude outdated/0.0.1, got %+v", found["claude"])
	}
	if found["pi"].State != "up-to-date" || found["pi"].InstalledVersion != buildinfo.Version {
		t.Fatalf("expected pi up-to-date/%s, got %+v", buildinfo.Version, found["pi"])
	}
	if found["grok"].State != "not-installed" {
		t.Fatalf("expected grok not-installed, got %+v", found["grok"])
	}

	dry, err := UpdateInstalledInHome(home, false, true)
	if err != nil {
		t.Fatal(err)
	}
	var dryClaude string
	for _, r := range dry {
		if r.Target == "claude" {
			dryClaude = r.Status
		}
	}
	if dryClaude != "would-update" {
		t.Fatalf("expected would-update for claude in dry-run, got %+v", dry)
	}

	upd, err := UpdateInstalledInHome(home, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var updatedClaude bool
	for _, r := range upd {
		if r.Target == "claude" && r.Status == "updated" {
			updatedClaude = true
		}
		if r.Target == "grok" {
			t.Fatalf("did not expect grok to be touched: %+v", upd)
		}
	}
	if !updatedClaude {
		t.Fatalf("expected claude to be updated, got %+v", upd)
	}
	data, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "relay-skill-version: "+buildinfo.Version) {
		t.Fatalf("expected updated version marker in %s", claudePath)
	}
}
