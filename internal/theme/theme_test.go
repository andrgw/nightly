package theme

import (
	"slices"
	"strconv"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/andrgw/nightly/internal/fire"
)

var themes = map[string]Theme{"Dark": Dark, "Light": Light, "Dark256": Dark256, "Light256": Light256}

func TestMix(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		t    float64
		want string
	}{
		{"#000000", "#ffffff", 0, "#000000"},
		{"#000000", "#ffffff", 1, "#ffffff"},
		{"#000000", "#ffffff", 0.5, "#808080"},
		{"#ff0000", "#0000ff", 0.25, "#bf0040"},
		{"not a color", "#ffffff", 0.5, "not a color"},
	} {
		if got := Mix(lipgloss.Color(tc.a), lipgloss.Color(tc.b), tc.t); string(got) != tc.want {
			t.Errorf("Mix(%s, %s, %v) = %s, want %s", tc.a, tc.b, tc.t, got, tc.want)
		}
	}
}

func TestEveryCellHasAColor(t *testing.T) {
	for name, th := range themes {
		for k := fire.Flame; k <= fire.Ground; k++ {
			for light := uint8(0); light <= fire.MaxLight; light++ {
				if th.CellColor(fire.Cell{Kind: k, Heat: 3, Light: light}) == "" {
					t.Errorf("%s: kind %d light %d has no color", name, k, light)
				}
			}
		}
		if th.CellColor(fire.Cell{Kind: fire.Empty}) != "" {
			t.Errorf("%s: empty cells should have no color", name)
		}
	}
}

func TestFirelightWarmsTheRocks(t *testing.T) {
	r := Dark.Solid[fire.Stone]
	if r[0] != "#6e5a52" {
		t.Errorf("unlit stone is %s, want its own color", r[0])
	}
	if want := Mix("#6e5a52", "#f07238", 0.7); r[fire.MaxLight] != want {
		t.Errorf("stone beside the flame is %s, want %s", r[fire.MaxLight], want)
	}
}

// Each heat should look different, or the flame loses its shape: rounding
// Dark to 256 colors left six shades of the eight.
func TestFlameShadesDiffer(t *testing.T) {
	for name, th := range themes {
		seen := map[lipgloss.Color]int{}
		for i, c := range th.Flame[1:] {
			if j, ok := seen[c]; ok {
				t.Errorf("%s: heat %d and %d are both %s", name, j+1, i+1, c)
			}
			seen[c] = i
		}
	}
}

// The 256-color themes may only use xterm colors 16 to 255, which look the
// same everywhere, and nothing may vanish into the background: rounding
// Dark to 256 colors drew its shadows black on black.
func TestStandardColorsThatShow(t *testing.T) {
	tooClose := map[bool][]int{true: {16, 232, 233, 234, 235}, false: {231, 253, 254, 255}}
	for _, name := range []string{"Dark256", "Light256"} {
		th := themes[name]
		colors := append([]lipgloss.Color{th.Smoke, th.Timer, th.Accent, th.Dim, th.Faint}, th.Flame[1:]...)
		for _, r := range th.Solid {
			colors = append(colors, r[:]...)
		}
		for _, c := range colors {
			n, err := strconv.Atoi(string(c))
			switch {
			case err != nil || n < 16 || n > 255:
				t.Errorf("%s uses %q, want an xterm color from 16 to 255", name, c)
			case slices.Contains(tooClose[th.Dark], n):
				t.Errorf("%s uses %d, too close to its background", name, n)
			}
		}
	}
}

func TestFit(t *testing.T) {
	for _, tc := range []struct {
		th   Theme
		p    termenv.Profile
		want string
	}{
		{Dark, termenv.TrueColor, "Dark"},
		{Dark, termenv.ANSI256, "Dark256"},
		{Light, termenv.ANSI256, "Light256"},
		{Light, termenv.ANSI, "Light"},
		{Dark256, termenv.ANSI256, "Dark256"},
	} {
		if got := tc.th.Fit(tc.p); got.Flame != themes[tc.want].Flame {
			t.Errorf("Fit(%v) gave the wrong colors, want %s", tc.p, tc.want)
		}
	}
}
