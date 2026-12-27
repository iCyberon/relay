package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/icyberon/relay/internal/harness"
)

type RGB struct {
	R, G, B uint8
}

var (
	ColObsidian    = RGB{8, 12, 10}
	ColSurface     = RGB{13, 20, 16}
	ColBorderDim   = RGB{30, 58, 44}
	ColEmeraldDeep = RGB{18, 62, 42}
	ColEmeraldMid  = RGB{26, 132, 82}
	ColPhosphor    = RGB{51, 255, 153}
	ColAmber       = RGB{255, 176, 0}
	ColBright      = RGB{232, 255, 243}
	ColMuted       = RGB{90, 120, 104}
	ColDanger      = RGB{255, 92, 92}

	ColHuman      = RGB{255, 209, 102}
	ColAgentOther = RGB{180, 210, 195}
)

var (
	HexObsidian    = lipgloss.Color("#080C0A")
	HexSurface     = lipgloss.Color("#0D1410")
	HexSelectBG    = lipgloss.Color("#14241C")
	HexElevatedHot = lipgloss.Color("#172B21")
	HexBorderDim   = lipgloss.Color("#1E3A2C")
	HexBorderAct   = lipgloss.Color("#33FF99")
	HexAmber       = lipgloss.Color("#FFB000")
	HexBright      = lipgloss.Color("#E8FFF3")
	HexText        = lipgloss.Color("#CFE6DA")
	HexMuted       = lipgloss.Color("#5A7868")
	HexDim         = lipgloss.Color("#3D5649")
	HexDanger      = lipgloss.Color("#FF5C5C")
	HexCodex     = lipgloss.Color("#33FF99")
	HexHuman     = lipgloss.Color("#FFD166")
	HexCyan      = lipgloss.Color("#38E8FF")
)

func harnessRGB(name string) RGB {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "human" {
		return ColHuman
	}
	if spec, ok := harness.Lookup(key); ok {
		return RGB{spec.R, spec.G, spec.B}
	}
	return ColAgentOther
}

func harnessHex(name string) lipgloss.Color {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "human" {
		return HexHuman
	}
	if spec, ok := harness.Lookup(key); ok {
		return lipgloss.Color(spec.Hex)
	}
	return lipgloss.Color("#B4D2C3")
}

func harnessShort(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "human" {
		return "HUM"
	}
	if spec, ok := harness.Lookup(key); ok {
		return spec.Short
	}
	if len(key) >= 3 {
		return strings.ToUpper(key[:3])
	}
	return "AGT"
}
