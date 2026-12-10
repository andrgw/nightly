// Package theme holds the colors nightly draws with. The fire palette is
// sampled from a warm, glowing hearth: deep maroon embers, crimson and
// red-orange flame, and an amber-to-cream core. Each color has a variant for
// dark and for light terminal backgrounds, because pale yellows that glow on
// black wash out on white.
package theme

import "github.com/charmbracelet/lipgloss"

// Theme is one complete set of colors for a terminal background.
type Theme struct {
	Dark bool

	// Flame[1] is the coolest visible heat, Flame[8] the hottest. Flame[0]
	// is unused so heat levels index the slice directly.
	Flame [9]lipgloss.Color

	Log      lipgloss.Color // wood
	LogShade lipgloss.Color // bark and shadow
	Smoke    lipgloss.Color

	Timer  lipgloss.Color // the running clock and other warm accents
	Accent lipgloss.Color // selection and prompts
	Text   lipgloss.Color // task text; empty means the terminal's own color
	Dim    lipgloss.Color // placeholders, done tasks, hints
	Faint  lipgloss.Color // the quietest hint text
}

// Dark is for black or near-black terminals.
var Dark = Theme{
	Dark: true,
	Flame: [9]lipgloss.Color{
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
	Log:      "#8a5a44",
	LogShade: "#5a3426",
	Smoke:    "#5e5a58",
	Timer:    "#f6b34b",
	Accent:   "#f39933",
	Text:     "",
	Dim:      "#77706c",
	Faint:    "#4f4a47",
}

// Light is for white or pale terminals. The ramp starts pale so the flame's
// edges fade into the background, and tops out at amber instead of cream.
var Light = Theme{
	Dark: false,
	Flame: [9]lipgloss.Color{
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
	Log:      "#7a4a35",
	LogShade: "#4e2c20",
	Smoke:    "#b3adaa",
	Timer:    "#c94226",
	Accent:   "#d9541e",
	Text:     "",
	Dim:      "#9a918c",
	Faint:    "#c2bab5",
}

// For returns the theme for a background.
func For(dark bool) Theme {
	if dark {
		return Dark
	}
	return Light
}
