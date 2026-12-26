package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Spec struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"display_name"`
	Short        string   `json:"short"`
	Aliases      []string `json:"aliases,omitempty"`
	SkillRelPath string   `json:"skill_rel_path"`
	DetectDirs   []string `json:"detect_dirs,omitempty"`
	DetectBin    string   `json:"detect_bin,omitempty"`
	WaitMode     string   `json:"wait_mode"`
	R            uint8    `json:"-"`
	G            uint8    `json:"-"`
	B            uint8    `json:"-"`
	Hex          string   `json:"hex"`
	PulseOrigin  float64  `json:"-"`
}

var specs = []Spec{
	{
		ID:           "claude",
		DisplayName:  "Claude Code",
		Short:        "CLD",
		Aliases:      []string{"claude-code", "claudecode"},
		SkillRelPath: ".claude/skills/relay/SKILL.md",
		DetectDirs:   []string{".claude"},
		DetectBin:    "claude",
		WaitMode:     "bg-exit",
		R:            255, G: 140, B: 66,
		Hex:         "#FF8C42",
		PulseOrigin: 0.08,
	},
	{
		ID:           "codex",
		DisplayName:  "OpenAI Codex CLI",
		Short:        "CDX",
		Aliases:      []string{"codex-cli", "openai-codex"},
		SkillRelPath: ".codex/skills/relay/SKILL.md",
		DetectDirs:   []string{".codex"},
		DetectBin:    "codex",
		WaitMode:     "fg-hook",
		R:            51, G: 255, B: 153,
		Hex:         "#33FF99",
		PulseOrigin: 0.12,
	},
	{
		ID:           "antigravity",
		DisplayName:  "Antigravity",
		Short:        "AGY",
		Aliases:      []string{"agy", "universal"},
		SkillRelPath: ".agents/skills/relay/SKILL.md",
		DetectDirs:   []string{".agents", ".gemini/antigravity-cli"},
		DetectBin:    "agy",
		WaitMode:     "bg-exit",
		R:            56, G: 232, B: 255,
		Hex:         "#38E8FF",
		PulseOrigin: 0.15,
	},
	{
		ID:           "cursor",
		DisplayName:  "Cursor",
		Short:        "CUR",
		Aliases:      []string{"cursor-ide"},
		SkillRelPath: ".cursor/skills/relay/SKILL.md",
		DetectDirs:   []string{".cursor"},
		DetectBin:    "cursor",
		WaitMode:     "fg-mcp",
		R:            167, G: 139, B: 250,
		Hex:         "#A78BFA",
		PulseOrigin: 0.19,
	},
	{
		ID:           "windsurf",
		DisplayName:  "Windsurf",
		Short:        "WDS",
		Aliases:      []string{"cascade", "codeium"},
		SkillRelPath: ".windsurf/skills/relay/SKILL.md",
		DetectDirs:   []string{".windsurf", ".codeium/windsurf"},
		DetectBin:    "windsurf",
		WaitMode:     "fg-mcp",
		R:            45, G: 212, B: 191,
		Hex:         "#2DD4BF",
		PulseOrigin: 0.22,
	},
	{
		ID:           "opencode",
		DisplayName:  "OpenCode",
		Short:        "OPN",
		Aliases:      []string{"open-code"},
		SkillRelPath: ".config/opencode/skills/relay/SKILL.md",
		DetectDirs:   []string{".config/opencode"},
		DetectBin:    "opencode",
		WaitMode:     "fg-mcp",
		R:            244, G: 114, B: 182,
		Hex:         "#F472B6",
		PulseOrigin: 0.26,
	},
	{
		ID:           "gemini",
		DisplayName:  "Gemini CLI",
		Short:        "GEM",
		Aliases:      []string{"gemini-cli"},
		SkillRelPath: ".gemini/skills/relay/SKILL.md",
		DetectDirs:   []string{".gemini"},
		DetectBin:    "gemini",
		WaitMode:     "fg-mcp",
		R:            96, G: 165, B: 250,
		Hex:         "#60A5FA",
		PulseOrigin: 0.30,
	},
	{
		ID:           "pi",
		DisplayName:  "Pi Coding Agent",
		Short:        "PIA",
		Aliases:      []string{"pi-agent", "pi-coding-agent"},
		SkillRelPath: ".pi/agent/skills/relay/SKILL.md",
		DetectDirs:   []string{".pi", ".pi/agent"},
		DetectBin:    "pi",
		WaitMode:     "bg-exit",
		R:            52, G: 211, B: 153,
		Hex:         "#34D399",
		PulseOrigin: 0.33,
	},
	{
		ID:           "grok",
		DisplayName:  "Grok CLI",
		Short:        "GRK",
		Aliases:      []string{"grok-cli", "grok-build", "xai"},
		SkillRelPath: ".grok/skills/relay/SKILL.md",
		DetectDirs:   []string{".grok"},
		DetectBin:    "grok",
		WaitMode:     "fg-mcp",
		R:            248, G: 250, B: 252,
		Hex:         "#F8FAFC",
		PulseOrigin: 0.37,
	},
	{
		ID:           "meta",
		DisplayName:  "Meta / Llama Agent",
		Short:        "MTA",
		Aliases:      []string{"meta-code", "llama", "llama-cli", "devmate"},
		SkillRelPath: ".meta/skills/relay/SKILL.md",
		DetectDirs:   []string{".meta", ".llama"},
		DetectBin:    "llama",
		WaitMode:     "fg-mcp",
		R:            59, G: 130, B: 246,
		Hex:         "#3B82F6",
		PulseOrigin: 0.40,
	},
	{
		ID:           "cline",
		DisplayName:  "Cline",
		Short:        "CLN",
		SkillRelPath: ".cline/skills/relay/SKILL.md",
		DetectDirs:   []string{".cline"},
		WaitMode:     "fg-mcp",
		R:            251, G: 146, B: 60,
		Hex:         "#FB923C",
		PulseOrigin: 0.44,
	},
	{
		ID:           "roo",
		DisplayName:  "Roo Code",
		Short:        "ROO",
		Aliases:      []string{"roo-code", "roocode"},
		SkillRelPath: ".roo/skills/relay/SKILL.md",
		DetectDirs:   []string{".roo"},
		WaitMode:     "fg-mcp",
		R:            232, G: 121, B: 249,
		Hex:         "#E879F9",
		PulseOrigin: 0.47,
	},
	{
		ID:           "copilot",
		DisplayName:  "GitHub Copilot",
		Short:        "COP",
		Aliases:      []string{"github-copilot", "gh-copilot"},
		SkillRelPath: ".copilot/skills/relay/SKILL.md",
		DetectDirs:   []string{".copilot"},
		WaitMode:     "fg-mcp",
		R:            147, G: 197, B: 253,
		Hex:         "#93C5FD",
		PulseOrigin: 0.51,
	},
	{
		ID:           "amp",
		DisplayName:  "Amp",
		Short:        "AMP",
		Aliases:      []string{"sourcegraph-amp"},
		SkillRelPath: ".config/agents/skills/relay/SKILL.md",
		DetectDirs:   []string{".config/amp", ".config/agents"},
		DetectBin:    "amp",
		WaitMode:     "fg-mcp",
		R:            250, G: 204, B: 21,
		Hex:         "#FACC15",
		PulseOrigin: 0.55,
	},
	{
		ID:           "kiro",
		DisplayName:  "Kiro CLI",
		Short:        "KIR",
		Aliases:      []string{"kiro-cli"},
		SkillRelPath: ".kiro/skills/relay/SKILL.md",
		DetectDirs:   []string{".kiro"},
		DetectBin:    "kiro",
		WaitMode:     "fg-mcp",
		R:            192, G: 132, B: 252,
		Hex:         "#C084FC",
		PulseOrigin: 0.58,
	},
	{
		ID:           "goose",
		DisplayName:  "Goose",
		Short:        "GOS",
		Aliases:      []string{"block-goose"},
		SkillRelPath: ".config/goose/skills/relay/SKILL.md",
		DetectDirs:   []string{".config/goose", ".goose"},
		DetectBin:    "goose",
		WaitMode:     "fg-mcp",
		R:            253, G: 224, B: 71,
		Hex:         "#FDE047",
		PulseOrigin: 0.62,
	},
	{
		ID:           "droid",
		DisplayName:  "Factory Droid",
		Short:        "DRD",
		Aliases:      []string{"factory", "factory-droid"},
		SkillRelPath: ".factory/skills/relay/SKILL.md",
		DetectDirs:   []string{".factory", ".droid"},
		DetectBin:    "droid",
		WaitMode:     "fg-mcp",
		R:            248, G: 113, B: 113,
		Hex:         "#F87171",
		PulseOrigin: 0.65,
	},
	{
		ID:           "kilo",
		DisplayName:  "Kilo Code",
		Short:        "KLO",
		Aliases:      []string{"kilocode", "kilo-code"},
		SkillRelPath: ".kilocode/skills/relay/SKILL.md",
		DetectDirs:   []string{".kilocode"},
		WaitMode:     "fg-mcp",
		R:            251, G: 113, B: 133,
		Hex:         "#FB7185",
		PulseOrigin: 0.69,
	},
	{
		ID:           "trae",
		DisplayName:  "Trae",
		Short:        "TRA",
		Aliases:      []string{"trae-ide"},
		SkillRelPath: ".trae/skills/relay/SKILL.md",
		DetectDirs:   []string{".trae", ".trae-cn"},
		DetectBin:    "trae",
		WaitMode:     "fg-mcp",
		R:            34, G: 211, B: 238,
		Hex:         "#22D3EE",
		PulseOrigin: 0.72,
	},
	{
		ID:           "qwen",
		DisplayName:  "Qwen Code",
		Short:        "QWN",
		Aliases:      []string{"qwen-code"},
		SkillRelPath: ".qwen/skills/relay/SKILL.md",
		DetectDirs:   []string{".qwen"},
		DetectBin:    "qwen",
		WaitMode:     "fg-mcp",
		R:            129, G: 140, B: 248,
		Hex:         "#818CF8",
		PulseOrigin: 0.76,
	},
	{
		ID:           "crush",
		DisplayName:  "Crush",
		Short:        "CRS",
		Aliases:      []string{"charm-crush"},
		SkillRelPath: ".config/crush/skills/relay/SKILL.md",
		DetectDirs:   []string{".config/crush", ".crush"},
		DetectBin:    "crush",
		WaitMode:     "fg-mcp",
		R:            236, G: 72, B: 153,
		Hex:         "#EC4899",
		PulseOrigin: 0.80,
	},
	{
		ID:           "augment",
		DisplayName:  "Augment Code",
		Short:        "AUG",
		Aliases:      []string{"augment-code", "auggie"},
		SkillRelPath: ".augment/skills/relay/SKILL.md",
		DetectDirs:   []string{".augment"},
		DetectBin:    "auggie",
		WaitMode:     "fg-mcp",
		R:            74, G: 222, B: 128,
		Hex:         "#4ADE80",
		PulseOrigin: 0.83,
	},
	{
		ID:           "continue",
		DisplayName:  "Continue",
		Short:        "CNT",
		Aliases:      []string{"continue-dev"},
		SkillRelPath: ".continue/skills/relay/SKILL.md",
		DetectDirs:   []string{".continue"},
		WaitMode:     "fg-mcp",
		R:            56, G: 189, B: 248,
		Hex:         "#38BDF8",
		PulseOrigin: 0.87,
	},
	{
		ID:           "junie",
		DisplayName:  "JetBrains Junie",
		Short:        "JUN",
		Aliases:      []string{"jetbrains-junie"},
		SkillRelPath: ".junie/skills/relay/SKILL.md",
		DetectDirs:   []string{".junie"},
		WaitMode:     "fg-mcp",
		R:            163, G: 230, B: 53,
		Hex:         "#A3E635",
		PulseOrigin: 0.90,
	},
	{
		ID:           "vibe",
		DisplayName:  "Mistral Vibe",
		Short:        "VIB",
		Aliases:      []string{"mistral-vibe", "mistral"},
		SkillRelPath: ".vibe/skills/relay/SKILL.md",
		DetectDirs:   []string{".vibe"},
		DetectBin:    "vibe",
		WaitMode:     "fg-mcp",
		R:            249, G: 115, B: 22,
		Hex:         "#F97316",
		PulseOrigin: 0.94,
	},
}

func All() []Spec {
	out := make([]Spec, len(specs))
	for i, s := range specs {
		cp := s
		if len(s.Aliases) > 0 {
			cp.Aliases = append([]string(nil), s.Aliases...)
		}
		if len(s.DetectDirs) > 0 {
			cp.DetectDirs = append([]string(nil), s.DetectDirs...)
		}
		out[i] = cp
	}
	return out
}

func Lookup(name string) (Spec, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return Spec{}, false
	}
	for _, s := range specs {
		if s.ID == key {
			return s, true
		}
		for _, alias := range s.Aliases {
			if alias == key {
				return s, true
			}
		}
	}
	return Spec{}, false
}

func Normalize(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return "agent"
	}
	if s, ok := Lookup(key); ok {
		return s.ID
	}
	return key
}

func IsDetected(spec Spec, home string) bool {
	if home != "" {
		for _, dir := range spec.DetectDirs {
			if _, err := os.Stat(filepath.Join(home, dir)); err == nil {
				return true
			}
		}
	}
	if spec.DetectBin != "" {
		if _, err := exec.LookPath(spec.DetectBin); err == nil {
			return true
		}
	}
	return false
}

func Detect(home string) []Spec {
	var found []Spec
	for _, s := range All() {
		if IsDetected(s, home) {
			found = append(found, s)
		}
	}
	return found
}
