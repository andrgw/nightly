// Command readmeart draws the animated picture at the top of the README: a
// burning fire with the clock and a few tasks under it, the way nightly shows
// them in a dark terminal. Frames come from the real renderer.
//
//	go run ./tools/readmeart > docs/nightly.svg
package main

import (
	"fmt"
	"html"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/andrgw/nightly/internal/fire"
	"github.com/andrgw/nightly/internal/theme"
)

const (
	cols     = fire.Width + 2 // nightly's card
	rows     = 14             // picture rows
	frames   = 30
	frameDur = 0.1 // seconds
	fontSize = 14.0
	lineH    = 17.0
	charW    = 8.43 // advance of a 14px monospace character
	padX     = 26.0
	padY     = 22.0
	bg       = "#141110"
	fg       = "#e6e1dc"
)

// span is a run of text in one style.
type span struct {
	text   string
	color  lipgloss.Color
	bold   bool
	strike bool
	cursor bool
}

func main() {
	th := theme.Dark
	var below [][]span
	timer := "2h 20m 38s"
	below = append(below,
		nil,
		[]span{{text: strings.Repeat(" ", (cols-len(timer))/2)}, {text: timer, color: th.Timer, bold: true}},
		nil,
		[]span{{text: "- [x] ", color: th.Dim}, {text: "read chapter 3", color: th.Dim, strike: true}},
		[]span{{text: "- [ ] ", color: th.Dim}, {text: "problem set 4", color: fg}},
		[]span{{text: "- [ ] ", color: th.Accent}, {text: "e", cursor: true}, {text: "nter task here...", color: th.Dim}},
	)
	height := rows + len(below)
	w := padX*2 + float64(cols)*charW
	h := padY*2 + float64(height)*lineH

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`+"\n", w, h, w, h)
	period := float64(frames) * frameDur
	fmt.Fprintf(&b, `<style>
text{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono","DejaVu Sans Mono",monospace;font-size:%.0fpx;white-space:pre}
.f{visibility:hidden;animation:show %.1fs step-end infinite}
@keyframes show{0%%{visibility:visible}%.3f%%{visibility:hidden}}
</style>
`, fontSize, period, 100.0/frames)
	fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" rx="10" fill="%s"/>`+"\n", w, h, bg)

	for f := 0; f < frames; f++ {
		g := fire.Render(fire.Frame{Size: 0.85, T: 20 + float64(f)*frameDur, Seed: 11, Glow: 1}, rows)
		fmt.Fprintf(&b, `<g class="f" style="animation-delay:%.1fs">`+"\n", float64(f)*frameDur)
		for r, row := range g {
			var line []span
			line = append(line, span{text: " "}) // center the picture in the card
			for _, c := range row {
				col := th.CellColor(c)
				// Spaces show no color, so they join whatever run is open.
				if n := len(line); n > 0 && (line[n-1].color == col || c.Ch == ' ') {
					line[n-1].text += string(c.Ch)
				} else {
					line = append(line, span{text: string(c.Ch), color: col})
				}
			}
			writeLine(&b, r, line)
		}
		b.WriteString("</g>\n")
	}
	for i, line := range below {
		writeLine(&b, rows+i, line)
	}
	b.WriteString("</svg>\n")
	os.Stdout.WriteString(b.String())
}

// writeLine writes one row of text. Every row is stretched to the card's
// width so columns line up whatever monospace font the viewer has.
func writeLine(b *strings.Builder, row int, spans []span) {
	if len(spans) == 0 {
		return
	}
	n := 0
	for _, s := range spans {
		n += len([]rune(s.text))
	}
	if n < cols {
		spans = append(spans, span{text: strings.Repeat(" ", cols-n)})
	}
	y := padY + float64(row)*lineH + fontSize
	// The text cursor is a block behind its character.
	col := 0
	for _, s := range spans {
		if s.cursor {
			fmt.Fprintf(b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`+"\n",
				padX+float64(col)*charW, y-fontSize+1, charW, lineH, fg)
		}
		col += len([]rune(s.text))
	}
	fmt.Fprintf(b, `<text x="%.0f" y="%.1f" textLength="%.1f" lengthAdjust="spacingAndGlyphs" xml:space="preserve">`, padX, y, float64(cols)*charW)
	for _, s := range spans {
		attrs := ""
		switch {
		case s.cursor:
			attrs = fmt.Sprintf(` fill="%s"`, bg)
		case s.color != "":
			attrs = fmt.Sprintf(` fill="%s"`, s.color)
		default:
			attrs = fmt.Sprintf(` fill="%s"`, fg)
		}
		if s.bold {
			attrs += ` font-weight="bold"`
		}
		if s.strike {
			attrs += ` text-decoration="line-through"`
		}
		fmt.Fprintf(b, `<tspan%s>%s</tspan>`, attrs, html.EscapeString(s.text))
	}
	b.WriteString("</text>\n")
}
