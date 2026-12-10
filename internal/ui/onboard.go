package ui

import (
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/andrgw/nightly/internal/room"
)

// step is where someone is in the questions asked before the fire: their
// name the first time, then whether to study with friends. /name, /room and
// /join still work afterwards.
type step int

const (
	stepNone step = iota // done: the fire and tasks
	stepName
	stepRoom
	stepCode
)

// The choices on the study-with-friends step, in order.
var picks = []struct{ key, label string }{
	{"start", "start a room"},
	{"join", "join a room"},
	{"solo", "study solo"},
}

const maxCodeInput = 16 // room codes are 8 characters, plus room for dashes

// firstStep decides what to ask when nightly opens: nothing in demo mode or
// while a fire is already burning, the name if there isn't one yet, and
// whether to study with friends if not already in a room.
func (m *Model) firstStep() step {
	switch {
	case m.demo || m.st.Lit():
		return stepNone
	case m.st.Name == "":
		return stepName
	}
	return m.roomStep()
}

// roomStep is the study-with-friends question, unless it doesn't apply.
func (m *Model) roomStep() step {
	if m.conn != nil || m.server == "" || m.demo {
		return stepNone
	}
	for i, p := range picks {
		if p.key == m.st.LastPick {
			m.pick = i // offer what they chose last time
		}
	}
	return stepRoom
}

// stepKey handles a key press during the questions.
func (m Model) stepKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	}
	switch m.step {
	case stepName:
		switch msg.Type {
		case tea.KeyEnter:
			name := room.CleanName(string(m.input))
			if name == "" {
				m.say("type a name, or esc to skip")
				return m, nil
			}
			m.st.Name, m.input = name, nil
			m.persist()
			m.step = m.roomStep()
		case tea.KeyEsc:
			m.input = nil
			m.step = m.roomStep()
		default:
			m.edit(msg, room.MaxName)
		}
	case stepRoom:
		switch msg.Type {
		case tea.KeyUp, tea.KeyCtrlP, tea.KeyShiftTab:
			m.pick = (m.pick + len(picks) - 1) % len(picks)
		case tea.KeyDown, tea.KeyCtrlN, tea.KeyTab:
			m.pick = (m.pick + 1) % len(picks)
		case tea.KeyEsc:
			m.step = stepNone
		case tea.KeyEnter:
			m.st.LastPick = picks[m.pick].key
			switch picks[m.pick].key {
			case "start":
				m.step = stepNone
				cmd := m.join(room.NewCode()) // saves the state too
				kick := m.kick()
				return m, tea.Batch(kick, cmd)
			case "join":
				m.step = stepCode
			default:
				m.step = stepNone
			}
			m.persist()
		}
	case stepCode:
		switch msg.Type {
		case tea.KeyEsc:
			m.input = nil
			m.step = stepRoom
		case tea.KeyEnter:
			code, ok := room.NormalizeCode(string(m.input))
			if !ok {
				m.say("that doesn't look like a room code")
				return m, nil
			}
			m.input = nil
			m.step = stepNone
			cmd := m.join(code)
			kick := m.kick()
			return m, tea.Batch(kick, cmd)
		default:
			m.edit(msg, maxCodeInput)
		}
	}
	return m, nil
}

// edit types into, or deletes from, the answer being written.
func (m *Model) edit(msg tea.KeyMsg, limit int) {
	switch msg.Type {
	case tea.KeyBackspace, tea.KeyCtrlH, tea.KeyDelete:
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case tea.KeyCtrlU:
		m.input = nil
	case tea.KeySpace:
		m.input = appendRunes(m.input, []rune{' '}, limit)
	case tea.KeyRunes:
		if !msg.Alt {
			m.input = appendRunes(m.input, msg.Runes, limit)
		}
	}
}

func appendRunes(in, rs []rune, limit int) []rune {
	for _, r := range rs {
		if unicode.IsControl(r) || len(in) >= limit {
			continue
		}
		in = append(in, r)
	}
	return in
}

// stepLines draws the current question, in place of the clock and tasks.
func (m Model) stepLines(cw int) []string {
	answer := func(placeholder string) string {
		box := m.sty.accent.Render("› ")
		if len(m.input) == 0 {
			return box + m.sty.cursor.Render(placeholder[:1]) + m.sty.dim.Render(placeholder[1:])
		}
		text := string(m.input)
		if w := cw - 3; len([]rune(text)) > w {
			text = "…" + string([]rune(text)[len([]rune(text))-(w-1):])
		}
		return box + m.sty.text.Render(text) + m.sty.cursor.Render(" ")
	}
	var lines []string
	switch m.step {
	case stepName:
		lines = []string{
			center(m.sty.prompt.Render("what should friends call you?"), cw),
			"",
			answer("your name"),
			"",
			m.stepHint("↵ next · esc skip"),
		}
	case stepRoom:
		q := "study with friends?"
		if m.st.Name != "" {
			q = "hi " + m.st.Name + ". " + q
		}
		lines = []string{center(m.sty.prompt.Render(q), cw), ""}
		for i, p := range picks {
			if i == m.pick {
				lines = append(lines, m.sty.accent.Render("› "+p.label))
			} else {
				lines = append(lines, m.sty.dim.Render("  "+p.label))
			}
		}
		lines = append(lines, "", m.stepHint("↑↓ choose · ↵ pick · /room and /name work later too"))
	case stepCode:
		lines = []string{
			center(m.sty.prompt.Render("what's the room code?"), cw),
			"",
			answer("k7q2xm4p"),
			"",
			m.stepHint("↵ join · esc back"),
		}
	}
	return lines
}

// stepHint is the hint under a question, or a note in its place.
func (m Model) stepHint(h string) string {
	if m.notice != "" {
		return m.sty.accent.Render(m.notice)
	}
	return m.sty.faint.Render(strings.TrimSpace(h))
}
