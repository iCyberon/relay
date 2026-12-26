package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllSpecsValidAndUnique(t *testing.T) {
	all := All()
	if len(all) != 25 {
		t.Fatalf("expected 25 harnesses, got %d", len(all))
	}
	ids := map[string]bool{}
	shorts := map[string]bool{}
	for _, s := range all {
		if s.ID == "" || ids[s.ID] {
			t.Fatalf("duplicate or empty ID: %q", s.ID)
		}
		ids[s.ID] = true
		if len(s.Short) != 3 || shorts[s.Short] {
			t.Fatalf("invalid or duplicate Short %q for %s", s.Short, s.ID)
		}
		shorts[s.Short] = true
		if !strings.HasSuffix(s.SkillRelPath, "SKILL.md") {
			t.Fatalf("SkillRelPath must end with SKILL.md, got %q", s.SkillRelPath)
		}
		if s.PulseOrigin <= 0 || s.PulseOrigin >= 1 {
			t.Fatalf("PulseOrigin out of (0,1) for %s: %f", s.ID, s.PulseOrigin)
		}
	}
}

func TestLookupAndNormalize(t *testing.T) {
	cases := map[string]string{
		"claude-code":     "claude",
		"ClaudeCode":      "claude",
		"codex-cli":       "codex",
		"agy":             "antigravity",
		"universal":       "antigravity",
		"cursor-ide":      "cursor",
		"cascade":         "windsurf",
		"open-code":       "opencode",
		"gemini-cli":      "gemini",
		"pi-agent":        "pi",
		"pi-coding-agent": "pi",
		"grok-cli":        "grok",
		"xai":             "grok",
		"llama":           "meta",
		"meta-code":       "meta",
		"roo-code":        "roo",
		"github-copilot":  "copilot",
		"sourcegraph-amp": "amp",
		"kiro-cli":        "kiro",
		"block-goose":     "goose",
		"factory-droid":   "droid",
		"kilocode":        "kilo",
		"trae-ide":        "trae",
		"qwen-code":       "qwen",
		"charm-crush":     "crush",
		"auggie":          "augment",
		"continue-dev":    "continue",
		"jetbrains-junie": "junie",
		"mistral-vibe":    "vibe",
		"MyCustomAgent":   "mycustomagent",
		"":                "agent",
		"human":           "human",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	if _, ok := Lookup("nonexistent"); ok {
		t.Fatal("expected nonexistent lookup to return false")
	}
}

func TestDetectByDir(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".cursor", ".config/opencode", ".pi/agent", ".grok", ".meta", ".vibe"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"cursor", "opencode", "pi", "grok", "meta", "vibe"} {
		s, ok := Lookup(id)
		if !ok {
			t.Fatalf("missing spec %s", id)
		}
		if !IsDetected(s, home) {
			t.Fatalf("expected %s to be detected in %s", id, home)
		}
	}
	detected := Detect(home)
	if len(detected) < 6 {
		t.Fatalf("expected at least 6 detected harnesses, got %d", len(detected))
	}
}
