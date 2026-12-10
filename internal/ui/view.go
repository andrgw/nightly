package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/andrgw/nightly/internal/fire"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

const (
	cardWidth      = fire.Width + 2 // the column everything sits in
	minCardWidth   = 22
	marginRight    = 1
	marginBottom   = 1
	minTaskRows    = 4 // task lines kept on screen before the picture gives up rows
	minPictureRows = 4
	placeholder    = "enter task here..."
)

type styles struct {
	th                     theme.Theme
	cells                  map[lipgloss.Color]lipgloss.Style // picture colors, made as needed
	codes                  map[lipgloss.Color][2]string      // the escape codes before and after text in each color
	timer, accent, prompt  lipgloss.Style
	text, dim, done, faint lipgloss.Style
	cursor                 lipgloss.Style
}

func newStyles(t theme.Theme) styles {
	fg := func(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	s := styles{
		th:     t,
		cells:  map[lipgloss.Color]lipgloss.Style{},
		codes:  map[lipgloss.Color][2]string{},
		timer:  fg(t.Timer).Bold(true),
		accent: fg(t.Accent),
		prompt: fg(t.Timer),
		text:   lipgloss.NewStyle(),
		dim:    fg(t.Dim),
		done:   fg(t.Dim).Strikethrough(true),
		faint:  fg(t.Faint),
		cursor: lipgloss.NewStyle().Reverse(true),
	}
	if t.Text != "" {
		s.text = fg(t.Text)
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

	// The questions before the fire, or the help, take the place of the
	// clock and tasks.
	if m.step != stepNone || m.help {
		below := m.stepLines(cw)
		if m.help {
			below = m.helpLines(cw)
		}
		lines := below
		if rows := min(fire.MaxRows, room-len(below)-1); rows >= minPictureRows {
			lines = append(append(m.fireLines(cw, rows), ""), below...)
		} else if len(lines) > room {
			lines = lines[:room]
		}
		for i, l := range lines {
			lines[i] = padRight(fitWidth(l, cw), cw)
		}
		return m.place(strings.Join(lines, "\n"), cw, room)
	}

	// Below the fire: the clock, then the tasks, then a hint. Tasks get as
	// many rows as they need while the picture keeps fire.MinRows; past
	// that they keep a few rows and scroll, and the picture shrinks.
	head := []string{center(m.statusLine(), cw)}
	if sub := m.subLine(); sub != "" {
		head = append(head, center(sub, cw))
	}
	// The room sits beside the fire when there's width for it, else
	// under the clock.
	panel := m.roomLines()
	beside := panel != nil && m.width-marginRight >= cw+panelGap+panelWidth
	if panel != nil && !beside {
		head = append(head, "")
		for _, l := range panel {
			head = append(head, fitWidth(l, cw))
		}
	}
	head = append(head, "")
	foot := []string{"", m.hintLine()}
	avail := room - len(head) - len(foot) - 1 // the picture's blank line
	want := len(m.st.Tasks) + 1
	taskRoom := max(1, min(want, max(min(want, minTaskRows), avail-fire.MinRows)))
	taskRoom = max(1, min(taskRoom, room-len(head)-len(foot)))
	tasks := m.taskLines(cw, taskRoom)

	below := append(append(head, tasks...), foot...)
	pictureRows := min(fire.MaxRows, room-len(below)-1)
	if pictureRows < minPictureRows {
		pictureRows = 0
	}

	var lines []string
	if pictureRows >= 1 {
		lines = append(m.fireLines(cw, pictureRows), "")
	} else if len(below) > room {
		below = squeeze(head, tasks, foot, room)
	}
	lines = append(lines, below...)
	for i, l := range lines {
		lines[i] = padRight(fitWidth(l, cw), cw)
	}
	if beside && pictureRows > 0 {
		lines = besidePicture(lines, panel, pictureRows)
		return m.place(strings.Join(lines, "\n"), panelWidth+panelGap+cw, room)
	}
	return m.place(strings.Join(lines, "\n"), cw, room)
}

// squeeze fits the clock, tasks and hint into a very short terminal: the
// blank spacer lines go first, then the hint, then tasks from the top, so
// the clock and the new-task line stay.
func squeeze(head, tasks, foot []string, room int) []string {
	solid := func(ls []string) []string {
		var out []string
		for _, l := range ls {
			if l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	head, foot = solid(head), solid(foot)
	if len(head)+len(tasks)+len(foot) > room {
		foot = nil
	}
	if over := len(head) + len(tasks) - room; over > 0 {
		tasks = tasks[min(over, len(tasks)-1):]
	}
	out := append(append(head, tasks...), foot...)
	return out[:min(len(out), room)]
}

// besidePicture puts the room list in a column left of the card, its last
// line level with the bottom of the picture.
func besidePicture(lines, panel []string, pictureRows int) []string {
	panel = panel[:min(len(panel), pictureRows)]
	start := pictureRows - len(panel)
	blank := strings.Repeat(" ", panelWidth+panelGap)
	for i, l := range lines {
		col := blank
		if i >= start && i < start+len(panel) {
			col = padRight(fitWidth(panel[i-start], panelWidth), panelWidth+panelGap)
		}
		lines[i] = col + l
	}
	return lines
}

// place anchors a block of the given width in the bottom-right corner,
// leaving the margins clear.
func (m Model) place(block string, w, h int) string {
	return lipgloss.Place(max(w, m.width-marginRight), max(h, 1), lipgloss.Right, lipgloss.Bottom, block)
}

func (m Model) fireLines(cw, rows int) []string {
	grid := fire.Render(fire.Frame{
		Size:   m.size,
		T:      m.t,
		Seed:   m.seed,
		Bursts: m.bursts,
		Smoke:  m.smoke(),
		Glow:   m.glow(),
	}, rows)

	// Center the picture in the card, cropping the sides if it's narrow.
	crop := max(0, fire.Width-cw)
	left := crop / 2
	pad := strings.Repeat(" ", max(0, (cw-fire.Width)/2))

	// This runs every frame, so it writes escape codes directly: a color
	// change starts a new run, and spaces join whatever run is open, since
	// they look the same in any color. That keeps the output, and the
	// terminal's work drawing it, small.
	lines := make([]string, len(grid))
	var b strings.Builder
	for i, row := range grid {
		row = row[left : fire.Width-(crop-left)]
		b.Reset()
		b.WriteString(pad)
		var open lipgloss.Color
		for _, c := range row {
			col := m.sty.th.CellColor(c)
			if c.Ch != ' ' && col != "" && col != open {
				// Switching straight to the next color needs no reset in
				// between: every run sets only the text color.
				b.WriteString(m.code(col)[0])
				open = col
			}
			b.WriteRune(c.Ch)
		}
		if open != "" {
			b.WriteString(m.code(open)[1])
		}
		lines[i] = b.String()
	}
	return lines
}

// code is the escape codes that start and end text in a color, worked out
// once per color for the terminal's color support.
func (m Model) code(col lipgloss.Color) [2]string {
	if c, ok := m.sty.codes[col]; ok {
		return c
	}
	s := lipgloss.NewStyle().Foreground(col).Render("x")
	i := strings.IndexByte(s, 'x')
	c := [2]string{s[:i], s[i+1:]}
	m.sty.codes[col] = c
	return c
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
	first, last := taskWindow(n, min(max(m.cursor, 0), n), max(0, room-1))
	var lines []string
	if first > 0 {
		lines = append(lines, m.sty.faint.Render(fmt.Sprintf("  ↑ %d more", first)))
	}
	for i := first; i < last; i++ {
		lines = append(lines, m.taskLine(i, cw))
	}
	if last < n {
		lines = append(lines, m.sty.faint.Render(fmt.Sprintf("  ↓ %d more", n-last)))
	}
	return append(lines, m.inputLine(cw))
}

// taskWindow picks which of n tasks to show in slots rows, keeping task
// focus in view (focus n is the new-task line, under the last task). When
// tasks are hidden above or below, a row says how many, so the window
// shrinks to make room for it.
func taskWindow(n, focus, slots int) (first, last int) {
	if n <= slots {
		return 0, n
	}
	if slots < 3 {
		// No room for counts: just the focused task, or the last one.
		f := min(focus, n-1)
		return f, f + min(slots, 1)
	}
	show := slots - 2 // room for a count above and below
	first = max(0, min(focus-show/2, n-show))
	last = first + show
	// A count that isn't needed gives its row back to a task.
	if first == 0 {
		last++
	} else if last == n {
		first--
	}
	return first, last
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
	room := cw - ansi.StringWidth(box) - ansi.StringWidth(suffix)
	return boxStyle.Render(box) + text.Render(ansi.Truncate(t.Text, room, "…")) + m.sty.accent.Render(suffix)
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
	if w := ansi.StringWidth(text); w > room {
		text = ansi.TruncateLeft(text, w-(room-1), "…")
	}
	if !focused {
		return box + m.sty.text.Render(text)
	}
	return box + m.sty.text.Render(text) + m.sty.cursor.Render(" ")
}

// hintLine shows the keys that do something right now.
func (m Model) hintLine() string {
	// A failed save matters more than any notice.
	if m.err != nil {
		return m.sty.accent.Render(ansi.Truncate("can't save: "+m.err.Error(), cardWidth, "…"))
	}
	if m.notice != "" {
		return m.sty.accent.Render(ansi.Truncate(m.notice, cardWidth, "…"))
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
		h = "↑↓ select · /help · ^c leave"
	default:
		h = "type a task · /help · ^c quit"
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
