package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/andrgw/nightly/internal/fire"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

const (
	cardWidth    = 36 // the column everything sits in
	minCardWidth = 22
	marginRight  = 2
	marginBottom = 1
	minFlameRows = 3
	placeholder  = "enter task here..."
)

type styles struct {
	flame                  [fire.MaxHeat + 1]lipgloss.Style
	log, logShade, smoke   lipgloss.Style
	timer, accent, prompt  lipgloss.Style
	text, dim, done, faint lipgloss.Style
	cursor                 lipgloss.Style
}

func newStyles(t theme.Theme) styles {
	fg := func(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	s := styles{
		log:      fg(t.Log),
		logShade: fg(t.LogShade),
		smoke:    fg(t.Smoke),
		timer:    fg(t.Timer).Bold(true),
		accent:   fg(t.Accent),
		prompt:   fg(t.Timer),
		text:     lipgloss.NewStyle(),
		dim:      fg(t.Dim),
		done:     fg(t.Dim).Strikethrough(true),
		faint:    fg(t.Faint),
		cursor:   lipgloss.NewStyle().Reverse(true),
	}
	if t.Text != "" {
		s.text = fg(t.Text)
	}
	for h := 1; h <= fire.MaxHeat; h++ {
		s.flame[h] = fg(t.Flame[h])
	}
	return s
}

// View draws the card in the bottom-right corner.
func (m Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	cw := min(cardWidth, m.width-marginRight)
	room := m.height - marginBottom
	if cw < minCardWidth || room < 3 {
		// Too small for the card: just the clock, if even that fits.
		aw := m.width - marginRight
		if aw < 1 || room < 1 {
			return ""
		}
		return m.place(fitWidth(m.statusLine(), aw), aw, room)
	}

	// Below the fire: the clock, then the tasks, then a hint. Tasks give up
	// rows before the flames shrink past minFlameRows.
	head := []string{center(m.statusLine(), cw)}
	if sub := m.subLine(); sub != "" {
		head = append(head, center(sub, cw))
	}
	head = append(head, "")
	foot := []string{"", m.hintLine()}
	fireBlock := 1 + fire.BaseRows + minFlameRows // blank line, logs, flames
	taskRoom := max(1, room-len(head)-len(foot)-fireBlock)
	tasks := m.taskLines(cw, taskRoom)

	below := append(append(head, tasks...), foot...)
	flameRows := min(fire.MaxFlameRows, room-len(below)-1-fire.BaseRows)

	var lines []string
	if flameRows >= 1 {
		lines = append(m.fireLines(cw, flameRows), "")
	} else if len(below) > room {
		below = below[len(below)-room:]
	}
	lines = append(lines, below...)
	for i, l := range lines {
		lines[i] = padRight(l, cw)
	}
	return m.place(strings.Join(lines, "\n"), cw, room)
}

// place anchors a block of the given width in the bottom-right corner,
// leaving the margins clear.
func (m Model) place(block string, w, h int) string {
	return lipgloss.Place(max(w, m.width-marginRight), max(h, 1), lipgloss.Right, lipgloss.Bottom, block)
}

func (m Model) fireLines(cw, flameRows int) []string {
	grid := fire.Render(fire.Frame{
		Size:   m.size,
		T:      m.t,
		Seed:   m.seed,
		Bursts: m.bursts,
		Smoke:  m.smoke(),
		Glow:   m.glow(),
	}, flameRows)

	// Center the picture in the card, cropping the sides if it's narrow.
	crop := max(0, fire.Width-cw)
	left := crop / 2
	pad := strings.Repeat(" ", max(0, (cw-fire.Width)/2))

	lines := make([]string, len(grid))
	for i, row := range grid {
		row = row[left : fire.Width-(crop-left)]
		var b strings.Builder
		b.WriteString(pad)
		// Group runs of one color into a single styled span.
		for j := 0; j < len(row); {
			st, ok := m.cellStyle(row[j])
			k := j + 1
			for k < len(row) {
				st2, ok2 := m.cellStyle(row[k])
				if ok2 != ok || (ok && st2.GetForeground() != st.GetForeground()) {
					break
				}
				k++
			}
			var run strings.Builder
			for _, c := range row[j:k] {
				run.WriteRune(c.Ch)
			}
			if ok {
				b.WriteString(st.Render(run.String()))
			} else {
				b.WriteString(run.String())
			}
			j = k
		}
		lines[i] = b.String()
	}
	return lines
}

func (m Model) cellStyle(c fire.Cell) (lipgloss.Style, bool) {
	switch c.Kind {
	case fire.Flame, fire.Spark, fire.Ember:
		return m.sty.flame[max(1, min(int(c.Heat), fire.MaxHeat))], true
	case fire.Log:
		return m.sty.log, true
	case fire.LogShade:
		return m.sty.logShade, true
	case fire.Smoke:
		return m.sty.smoke, true
	}
	return lipgloss.Style{}, false
}

// statusLine is the clock while the fire burns, or an invitation to light
// it.
func (m Model) statusLine() string {
	var s string
	switch {
	case m.confirm == confirmPutOut:
		s = m.sty.accent.Render("put out the fire? ↵")
	case m.st.Lit():
		s = m.sty.timer.Render(study.Format(m.st.Elapsed(m.now())))
	case m.cursor == fireRow || (m.cursor == m.inputRow() && len(m.input) == 0):
		s = m.sty.prompt.Render("light the fire ↵")
	default:
		s = m.sty.prompt.Render("light the fire")
	}
	if m.cursor == fireRow && m.confirm != confirmPutOut {
		s = m.sty.accent.Render("› ") + s + m.sty.accent.Render(" ‹")
	}
	return s
}

// subLine sums up the day when there's more to it than the current fire.
func (m Model) subLine() string {
	now := m.now()
	today := m.st.Today(now)
	if today < time.Second || (m.st.Lit() && today-m.st.Elapsed(now) < time.Second) {
		return ""
	}
	s := "today " + study.FormatShort(today)
	if n := m.st.DoneToday(now); n > 0 && !m.st.Lit() {
		s += fmt.Sprintf(" · %d done", n)
	}
	return m.sty.dim.Render(s)
}

// taskLines lists the tasks and the new-task line, scrolled to keep the
// cursor in view when there are more than fit in room.
func (m Model) taskLines(cw, room int) []string {
	n := len(m.st.Tasks)
	first, last := 0, n // the window of tasks shown, last exclusive
	if n+1 > room {
		show := max(0, room-1) // one row is the new-task line
		focus := min(max(m.cursor, 0), n)
		last = min(n, max(focus+1, show))
		first = max(0, last-show)
	}
	var lines []string
	for i := first; i < last; i++ {
		if i == first && first > 0 && last-first >= 2 {
			lines = append(lines, m.sty.faint.Render(fmt.Sprintf("  ↑ %d more", first+1)))
			continue
		}
		lines = append(lines, m.taskLine(i, cw))
	}
	return append(lines, m.inputLine(cw))
}

func (m Model) taskLine(i, cw int) string {
	t := m.st.Tasks[i]
	box, text := "- [ ] ", m.sty.text
	if t.Done {
		box, text = "- [x] ", m.sty.done
	}
	boxStyle := m.sty.dim
	if m.cursor == i {
		boxStyle = m.sty.accent
	}
	suffix := ""
	if m.confirmRow == i {
		switch m.confirm {
		case confirmDone:
			suffix = "  done? ↵"
		case confirmUndo:
			suffix = "  undo? ↵"
		case confirmRemove:
			suffix = "  remove? ⌫"
		}
	}
	room := cw - runewidth.StringWidth(box) - runewidth.StringWidth(suffix)
	return boxStyle.Render(box) + text.Render(runewidth.Truncate(t.Text, room, "…")) + m.sty.accent.Render(suffix)
}

func (m Model) inputLine(cw int) string {
	focused := m.cursor == m.inputRow()
	box := m.sty.dim.Render("- [ ] ")
	if focused {
		box = m.sty.accent.Render("- [ ] ")
	}
	if len(m.input) == 0 {
		if focused {
			return box + m.sty.cursor.Render(placeholder[:1]) + m.sty.dim.Render(placeholder[1:])
		}
		return box + m.sty.dim.Render(placeholder)
	}
	text := string(m.input)
	room := cw - 6 - 1 // the box, and the cursor after the text
	if runewidth.StringWidth(text) > room {
		text = "…" + tail(text, room-1)
	}
	if !focused {
		return box + m.sty.text.Render(text)
	}
	return box + m.sty.text.Render(text) + m.sty.cursor.Render(" ")
}

// hintLine shows the keys that do something right now.
func (m Model) hintLine() string {
	if m.err != nil {
		return m.sty.accent.Render(runewidth.Truncate("can't save: "+m.err.Error(), cardWidth, "…"))
	}
	var h string
	onTask := m.cursor >= 0 && m.cursor < m.inputRow()
	switch {
	case m.confirm == confirmPutOut:
		h = "↵ put it out · esc keep it going"
	case m.confirm == confirmRemove:
		h = "⌫ remove · esc keep"
	case m.confirm != confirmNone:
		h = "↵ confirm · esc cancel"
	case m.cursor == fireRow && m.st.Lit():
		h = "↵ put out · ↓ tasks"
	case m.cursor == fireRow:
		h = "↵ light · ↓ tasks"
	case onTask && m.st.Tasks[m.cursor].Done:
		h = "↵ undo · ⌫ remove · ↑↓ move"
	case onTask:
		h = "↵ done · ⌫ remove · ↑↓ move"
	case len(m.input) > 0:
		h = "↵ add · esc clear"
	case m.st.Lit():
		h = "↑↓ select · ^c leave"
	default:
		h = "type a task · ^c quit"
	}
	return m.sty.faint.Render(h)
}

// fitWidth truncates a styled line to w columns.
func fitWidth(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(max(w, 0)).Render(s)
}

func center(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return strings.Repeat(" ", gap/2) + s
	}
	return s
}

func padRight(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// tail returns the last w columns of s.
func tail(s string, w int) string {
	rs := []rune(s)
	width := 0
	i := len(rs)
	for i > 0 {
		cw := runewidth.RuneWidth(rs[i-1])
		if width+cw > w {
			break
		}
		width += cw
		i--
	}
	return string(rs[i:])
}
