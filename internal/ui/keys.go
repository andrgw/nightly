package ui

import (
	"math"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/andrgw/nightly/internal/study"
)

// key handles a key press.
func (m Model) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.step != stepNone {
		return m.stepKey(msg)
	}
	if m.help { // any key closes the help
		m.help = false
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		return m, nil
	}
	// After a confirmed action, a held key or a third quick tap must not
	// start the next one (removing the next task, relighting the fire).
	now := time.Now()
	repeat := msg.Type == m.lastKey && now.Sub(m.lastKeyAt) < repeatGap
	m.lastKey, m.lastKeyAt = msg.Type, now
	if m.holding {
		if msg.Type == m.hold && repeat {
			return m, nil
		}
		m.holding = false
	}

	// Any key answers or cancels a pending question.
	prev, prevRow := m.confirm, m.confirmRow
	m.confirm = confirmNone
	confirming := func(k confirmKind) bool { return prev == k && prevRow == m.cursor }

	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyCtrlD:
		if len(m.input) == 0 {
			return m, tea.Quit
		}
	case tea.KeyEsc:
		switch {
		case prev != confirmNone:
		case len(m.input) > 0:
			m.input = nil
		default:
			m.cursor = m.inputRow()
		}
	case tea.KeyUp, tea.KeyCtrlP, tea.KeyShiftTab:
		m.move(-1)
	case tea.KeyDown, tea.KeyCtrlN, tea.KeyTab:
		m.move(1)
	case tea.KeyEnter:
		switch {
		case prev == confirmRemove:
			// Enter doesn't confirm a removal; it only cancels it.
		case prev != confirmNone && prevRow == m.cursor:
			m.resolve(prev)
			m.holding, m.hold = true, msg.Type
		case m.cursor == fireRow:
			if m.st.Lit() {
				m.ask(confirmPutOut)
			} else {
				m.light()
			}
		case m.cursor < m.inputRow():
			if m.st.Tasks[m.cursor].Done {
				m.ask(confirmUndo)
			} else {
				m.ask(confirmDone)
			}
		case len(m.input) > 0 && m.input[0] == '/':
			line := string(m.input)
			m.input = nil
			cmd := m.command(line)
			kick := m.kick() // not inline: m must be read after kick changes it
			return m, tea.Batch(kick, cmd)
		case len(m.input) > 0 && m.st.Full():
			m.say("that's plenty of tasks for one fire · finish or remove a few")
		case len(m.input) > 0:
			if m.st.AddTask(string(m.input)) {
				m.input = nil
				m.cursor = m.inputRow()
				m.persist()
			}
		case !m.st.Lit():
			m.light()
		}
		cmd := m.kick()
		return m, cmd
	case tea.KeyBackspace, tea.KeyCtrlH, tea.KeyDelete:
		switch {
		case m.cursor == m.inputRow():
			if msg.Alt {
				m.deleteWord()
			} else if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
			}
		case m.cursor >= 0 && confirming(confirmRemove):
			m.resolve(confirmRemove)
			m.holding, m.hold = true, msg.Type
		case m.cursor >= 0:
			m.ask(confirmRemove)
		}
	case tea.KeyCtrlU:
		m.input = nil
	case tea.KeyCtrlW:
		m.deleteWord()
	case tea.KeySpace:
		m.typeRunes([]rune{' '})
	case tea.KeyRunes:
		if !msg.Alt {
			m.typeRunes(msg.Runes)
		}
	}
	return m, nil
}

func (m *Model) move(d int) {
	m.cursor = max(fireRow, min(m.cursor+d, m.inputRow()))
}

func (m *Model) ask(k confirmKind) {
	m.confirm, m.confirmRow, m.confirmAt = k, m.cursor, time.Now()
}

// resolve carries out a question the user just confirmed.
func (m *Model) resolve(k confirmKind) {
	switch k {
	case confirmDone:
		m.st.SetDone(m.cursor, true, m.now())
		m.burst()
	case confirmUndo:
		m.st.SetDone(m.cursor, false, m.now())
	case confirmRemove:
		m.st.RemoveTask(m.cursor)
		m.cursor = min(m.cursor, m.inputRow())
	case confirmPutOut:
		m.st.PutOut(m.now())
		m.outAt = m.clock()
		m.cursor = m.inputRow()
	}
	m.persist()
}

func (m *Model) light() {
	m.st.Light(m.now())
	m.level = study.Level(m.st.Today(m.now()))
	m.outAt = math.Inf(-1)
	m.burst()
	m.cursor = m.inputRow()
	m.persist()
}

// typeRunes adds typed or pasted text to the new-task line, moving there
// first if a task was selected.
func (m *Model) typeRunes(rs []rune) {
	m.cursor = m.inputRow()
	for _, r := range rs {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			r = ' '
		}
		if r == ' ' && (len(m.input) == 0 || m.input[len(m.input)-1] == ' ') {
			continue
		}
		if len(m.input) >= study.MaxTaskLen {
			break
		}
		m.input = append(m.input, r)
	}
}

func (m *Model) deleteWord() {
	i := len(m.input)
	for i > 0 && m.input[i-1] == ' ' {
		i--
	}
	for i > 0 && m.input[i-1] != ' ' {
		i--
	}
	m.input = m.input[:i]
}
