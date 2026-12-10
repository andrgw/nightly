// Package theme holds the colors nightly draws with. The fire palette is
// sampled from a warm, glowing hearth: deep maroon embers, crimson and
// red-orange flame, and an amber-to-cream core. Each color has a variant for
// dark and for light terminal backgrounds, because pale yellows that glow on
// black wash out on white.
package theme

import (
	"fmt"
	"math"

	"github.com/charmbracelet/lipgloss"

	"github.com/andrgw/nightly/internal/fire"
)

// Theme is one complete set of colors for a terminal background.
type Theme struct {
	Dark bool

	// Flame[1] is the coolest visible heat, Flame[8] the hottest. Flame[0]
	// is unused so heat levels index the slice directly.
	Flame [fire.MaxHeat + 1]lipgloss.Color

	// Rocks, wood and ground in the dark. Firelight warms them toward
	// Firelight, by up to Warmth at full light.
	Stone, StoneEdge, StoneShade lipgloss.Color
	Wood, WoodShade, WoodEnd     lipgloss.Color
	Ground                       lipgloss.Color
	Firelight                    lipgloss.Color
	Warmth                       float64

	Smoke lipgloss.Color

	Timer  lipgloss.Color // the running clock and other warm accents
	Accent lipgloss.Color // selection and prompts
	Text   lipgloss.Color // task text; empty means the terminal's own color
	Dim    lipgloss.Color // placeholders, done tasks, hints
	Faint  lipgloss.Color // the quietest hint text
}

// Dark is for black or near-black terminals.
var Dark = Theme{
	Dark: true,
	Flame: [fire.MaxHeat + 1]lipgloss.Color{
		"",
		"#6f2b21", // ember
		"#9e2a1f",
		"#d02821", // crimson
		"#ed442e", // red-orange
		"#f07238",
		"#f39933", // orange
		"#f6b34b", // amber
		"#ffd38a", // cream core
	},
	Stone:      "#635b56",
	StoneEdge:  "#857b74",
	StoneShade: "#3d3734",
	Wood:       "#8a5a44",
	WoodShade:  "#5a3426",
	WoodEnd:    "#b98458",
	Ground:     "#4a4441",
	Firelight:  "#f07238",
	Warmth:     0.7,
	Smoke:      "#5e5a58",
	Timer:      "#f6b34b",
	Accent:     "#f39933",
	Text:       "",
	Dim:        "#77706c",
	Faint:      "#4f4a47",
}

// Light is for white or pale terminals. The flame ramp starts pale so its
// edges fade into the background, and tops out at amber instead of cream.
var Light = Theme{
	Dark: false,
	Flame: [fire.MaxHeat + 1]lipgloss.Color{
		"",
		"#ecb9a6",
		"#e3826a",
		"#d02821", // crimson
		"#e23d27",
		"#ed552c",
		"#f07238",
		"#f3922f", // orange
		"#f5a623", // amber core
	},
	Stone:      "#8a817b",
	StoneEdge:  "#a9a09a",
	StoneShade: "#5d5550",
	Wood:       "#7a4a35",
	WoodShade:  "#4e2c20",
	WoodEnd:    "#a0694a",
	Ground:     "#bdb5af",
	Firelight:  "#e2552a",
	Warmth:     0.6,
	Smoke:      "#b3adaa",
	Timer:      "#c94226",
	Accent:     "#d9541e",
	Text:       "",
	Dim:        "#9a918c",
	Faint:      "#c2bab5",
}

// For returns the theme for a background.
func For(dark bool) Theme {
	if dark {
		return Dark
	}
	return Light
}

// CellColor is the color to draw a picture cell in, or "" for a blank cell.
func (t Theme) CellColor(c fire.Cell) lipgloss.Color {
	var base lipgloss.Color
	switch c.Kind {
	case fire.Flame, fire.Spark, fire.Ember:
		return t.Flame[max(1, min(int(c.Heat), fire.MaxHeat))]
	case fire.Smoke:
		return t.Smoke
	case fire.Stone:
		base = t.Stone
	case fire.StoneEdge:
		base = t.StoneEdge
	case fire.StoneShade:
		base = t.StoneShade
	case fire.Wood:
		base = t.Wood
	case fire.WoodShade:
		base = t.WoodShade
	case fire.WoodEnd:
		base = t.WoodEnd
	case fire.Ground:
		base = t.Ground
	default:
		return ""
	}
	if c.Light == 0 {
		return base
	}
	return Mix(base, t.Firelight, t.Warmth*float64(c.Light)/fire.MaxLight)
}

// Mix blends hex color a toward b by t, from 0 (all a) to 1 (all b).
func Mix(a, b lipgloss.Color, t float64) lipgloss.Color {
	ar, ag, ab, ok1 := rgb(a)
	br, bg, bb, ok2 := rgb(b)
	if !ok1 || !ok2 {
		return a
	}
	mix := func(x, y float64) int { return int(math.Round(x + (y-x)*t)) }
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", mix(ar, br), mix(ag, bg), mix(ab, bb)))
}

func rgb(c lipgloss.Color) (r, g, b float64, ok bool) {
	var ri, gi, bi int
	if _, err := fmt.Sscanf(string(c), "#%02x%02x%02x", &ri, &gi, &bi); err != nil {
		return 0, 0, 0, false
	}
	return float64(ri), float64(gi), float64(bi), true
}
