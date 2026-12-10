package theme

import (
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/andrgw/nightly/internal/fire"
)

func lipglossColor(s string) lipgloss.Color { return lipgloss.Color(s) }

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
		if got := Mix(lipglossColor(tc.a), lipglossColor(tc.b), tc.t); string(got) != tc.want {
			t.Errorf("Mix(%s, %s, %v) = %s, want %s", tc.a, tc.b, tc.t, got, tc.want)
		}
	}
}

func TestEveryCellHasAColor(t *testing.T) {
	for _, th := range []Theme{Dark, Light} {
		for k := fire.Flame; k <= fire.Ground; k++ {
			for light := uint8(0); light <= fire.MaxLight; light++ {
				if th.CellColor(fire.Cell{Kind: k, Heat: 3, Light: light}) == "" {
					t.Errorf("kind %d light %d has no color", k, light)
				}
			}
		}
		if th.CellColor(fire.Cell{Kind: fire.Empty}) != "" {
			t.Error("empty cells should have no color")
		}
	}
}
