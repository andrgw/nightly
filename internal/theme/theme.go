// Package theme holds the colors nightly draws with. The fire palette is
// sampled from a warm, glowing hearth: red-orange flame, an orange-to-amber
// body and a pale glow at the core, among warm brown stones. There's a set
// for dark and for light terminal backgrounds, because pale yellows that glow
// on black wash out on white, and a hand-picked twin of each for terminals
// with only 256 colors.
package theme

import (
	"fmt"
	"math"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/andrgw/nightly/internal/fire"
)

// Theme is one complete set of colors for a terminal background.
type Theme struct {
	Dark bool

	// Flame[1] is the coolest visible heat, Flame[8] the hottest. Flame[0]
	// is unused so heat levels index the array directly.
	Flame [fire.MaxHeat + 1]lipgloss.Color

	// Solid colors the rocks, wood and ground, from unlit to right beside
	// the flame.
	Solid map[fire.Kind]Ramp

	Smoke lipgloss.Color

	Timer  lipgloss.Color // the running clock and other warm accents
	Accent lipgloss.Color // selection and prompts
	Text   lipgloss.Color // task text; empty means the terminal's own color
	Dim    lipgloss.Color // placeholders, done tasks, hints
	Faint  lipgloss.Color // the quietest hint text
}

// Ramp is one solid thing's color at each light level, unlit first.
type Ramp [fire.MaxLight + 1]lipgloss.Color

// Dark is for black or near-black terminals.
var Dark = Theme{
	Dark: true,
	Flame: [fire.MaxHeat + 1]lipgloss.Color{
		"",
		"#b5401f", // ember
		"#d9482a",
		"#ed4f2e", // red-orange
		"#f0642f",
		"#f37e36", // orange
		"#f59a38",
		"#f7b54c", // amber
		"#ffd98f", // pale glow
	},
	Solid: firelit("#f07238", 0.7, map[fire.Kind]lipgloss.Color{
		fire.Stone:      "#6e5a52",
		fire.StoneEdge:  "#8f7a6f",
		fire.StoneShade: "#43342f",
		fire.Wood:       "#8a5a44",
		fire.WoodShade:  "#5a3426",
		fire.WoodEnd:    "#b98458",
		fire.Ground:     "#54443e",
	}),
	Smoke:  "#5e5a58",
	Timer:  "#f6b34b",
	Accent: "#f39933",
	Dim:    "#77706c",
	Faint:  "#4f4a47",
}

// Light is for white or pale terminals. The flame ramp starts pale so its
// edges fade into the background, and tops out at amber instead of cream.
var Light = Theme{
	Flame: [fire.MaxHeat + 1]lipgloss.Color{
		"",
		"#f0b494",
		"#ea8a5f",
		"#e5532e", // red-orange
		"#ec5f2c",
		"#ef7331",
		"#f2892f", // orange
		"#f39c2a",
		"#f5ab25", // amber core
	},
	Solid: firelit("#e2552a", 0.6, map[fire.Kind]lipgloss.Color{
		fire.Stone:      "#8f7f76",
		fire.StoneEdge:  "#ab9c93",
		fire.StoneShade: "#625249",
		fire.Wood:       "#7a4a35",
		fire.WoodShade:  "#4e2c20",
		fire.WoodEnd:    "#a0694a",
		fire.Ground:     "#c4b5ac",
	}),
	Smoke:  "#b3adaa",
	Timer:  "#c94226",
	Accent: "#d9541e",
	Dim:    "#9a918c",
	Faint:  "#c2bab5",
}

// Dark256 and Light256 are Dark and Light for terminals with only the 256
// standard colors, like macOS Terminal before macOS 26. The usual rounding
// to those works channel by channel, which merges flame shades, loses the
// shadows and turns the rocks gray. These are picked by hand instead: as
// close to the originals as people see them (CIEDE2000), in the same hues,
// with every flame shade distinct. They're xterm color numbers 16 to 255,
// which look the same in every terminal; 0 to 15 follow the terminal's own
// theme.
var (
	Dark256 = Theme{
		Dark: true,
		Flame: [fire.MaxHeat + 1]lipgloss.Color{
			"",
			"124", // #af0000
			"160", // #d70000
			"202", // #ff5f00
			"209", // #ff875f
			"208", // #ff8700
			"215", // #ffaf5f
			"214", // #ffaf00
			"222", // #ffd787
		},
		Solid: map[fire.Kind]Ramp{
			fire.Stone:      {"95", "95", "130", "166"},
			fire.StoneEdge:  {"138", "137", "173", "173"},
			fire.StoneShade: {"237", "95", "130", "166"},
			fire.Wood:       {"95", "130", "166", "166"},
			fire.WoodShade:  {"52", "88", "130", "166"},
			fire.WoodEnd:    {"137", "173", "173", "173"},
			fire.Ground:     {"238", "95", "130", "166"},
		},
		Smoke:  "240",
		Timer:  "214",
		Accent: "208",
		Dim:    "243",
		Faint:  "239",
	}

	Light256 = Theme{
		Flame: [fire.MaxHeat + 1]lipgloss.Color{
			"",
			"216", // #ffaf87
			"173", // #d7875f
			"196", // #ff0000
			"166", // #d75f00
			"202", // #ff5f00
			"208", // #ff8700
			"215", // #ffaf5f
			"214", // #ffaf00
		},
		Solid: map[fire.Kind]Ramp{
			fire.Stone:      {"244", "138", "131", "167"},
			fire.StoneEdge:  {"247", "138", "173", "173"},
			fire.StoneShade: {"240", "95", "95", "131"},
			fire.Wood:       {"95", "124", "124", "160"},
			fire.WoodShade:  {"52", "88", "88", "124"},
			fire.WoodEnd:    {"130", "130", "166", "166"},
			fire.Ground:     {"250", "181", "173", "173"},
		},
		Smoke:  "249",
		Timer:  "160",
		Accent: "166",
		Dim:    "246",
		Faint:  "250",
	}
)

// For returns the theme for a background.
func For(dark bool) Theme {
	if dark {
		return Dark
	}
	return Light
}

// Fit returns t as it should be drawn on a terminal with color profile p:
// its hand-picked twin when the terminal only has 256 colors.
func (t Theme) Fit(p termenv.Profile) Theme {
	if p != termenv.ANSI256 {
		return t
	}
	if t.Dark {
		return Dark256
	}
	return Light256
}

// CellColor is the color to draw a picture cell in, or "" for a blank cell.
func (t Theme) CellColor(c fire.Cell) lipgloss.Color {
	switch c.Kind {
	case fire.Empty:
		return ""
	case fire.Flame, fire.Spark, fire.Ember:
		return t.Flame[max(1, min(int(c.Heat), fire.MaxHeat))]
	case fire.Smoke:
		return t.Smoke
	}
	return t.Solid[c.Kind][min(int(c.Light), fire.MaxLight)]
}

// firelit gives each base color a ramp that warms it toward light, by up to
// warmth right beside the flame.
func firelit(light lipgloss.Color, warmth float64, bases map[fire.Kind]lipgloss.Color) map[fire.Kind]Ramp {
	ramps := make(map[fire.Kind]Ramp, len(bases))
	for k, base := range bases {
		var r Ramp
		for l := range r {
			r[l] = Mix(base, light, warmth*float64(l)/fire.MaxLight)
		}
		ramps[k] = r
	}
	return ramps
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
