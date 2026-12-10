package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

var t0 = time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)

type harness struct {
	m     Model
	now   time.Time
	saves int
}

func newHarness(st *study.State) *harness {
	h := &harness{now: t0}
	if st == nil {
		st = &study.State{}
	}
	h.m = New(Options{
		State: st,
		Theme: theme.Dark,
		Now:   func() time.Time { return h.now },
		Save:  func(*study.State) error { h.saves++; return nil },
	})
	h.m.step = stepNone // past the start-up questions; onboard_test.go covers them
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	return h
}

func (h *harness) send(msg tea.Msg) tea.Cmd {
	nm, cmd := h.m.Update(msg)
	h.m = nm.(Model)
	return cmd
}

func (h *harness) keys(ks ...tea.KeyType) {
	for _, k := range ks {
		h.send(tea.KeyMsg{Type: k})
	}
}

func (h *harness) typ(s string) { h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }

// pause is a person taking a breath between key presses.
func (h *harness) pause() { h.m.lastKeyAt = time.Time{} }

func (h *harness) screen() string { return ansi.Strip(h.m.View()) }

func TestAddTasksThenLight(t *testing.T) {
	h := newHarness(nil)
	if !strings.Contains(h.screen(), "- [ ] enter task here...") {
		t.Fatalf("missing placeholder:\n%s", h.screen())
	}
	h.typ("read chapter 3")
	h.keys(tea.KeyEnter)
	h.typ("problem set 4")
	h.keys(tea.KeyEnter)

	st := h.m.st
	if len(st.Tasks) != 2 || st.Tasks[1].Text != "problem set 4" {
		t.Fatalf("tasks = %+v", st.Tasks)
	}
	if st.Lit() {
		t.Fatal("adding tasks must not light the fire")
	}
	if len(h.m.input) != 0 || h.m.cursor != h.m.inputRow() {
		t.Fatal("after adding, the input should be empty and focused")
	}

	// Enter on the empty line lights the fire; the planned tasks stay.
	h.keys(tea.KeyEnter)
	if !st.Lit() || len(st.Tasks) != 2 {
		t.Fatalf("expected a lit fire with 2 tasks, got lit=%v tasks=%d", st.Lit(), len(st.Tasks))
	}
	if h.saves < 3 {
		t.Errorf("expected a save per change, got %d", h.saves)
	}
}

func TestFinishingATaskTakesTwoEnters(t *testing.T) {
	st := &study.State{LitAt: t0}
	st.AddTask("flashcards")
	h := newHarness(st)

	h.keys(tea.KeyUp, tea.KeyEnter)
	if st.Tasks[0].Done {
		t.Fatal("one enter must only ask")
	}
	if !strings.Contains(h.screen(), "done? ↵") {
		t.Fatalf("expected the done? prompt:\n%s", h.screen())
	}
	h.keys(tea.KeyEnter)
	if !st.Tasks[0].Done {
		t.Fatal("second enter should finish the task")
	}
	if len(h.m.bursts) == 0 {
		t.Error("finishing a task should throw sparks")
	}
	if !strings.Contains(h.screen(), "- [x] flashcards") {
		t.Fatalf("expected a checked box:\n%s", h.screen())
	}

	// Unchecking asks too.
	h.pause()
	h.keys(tea.KeyEnter, tea.KeyEnter)
	if st.Tasks[0].Done {
		t.Fatal("two enters on a done task should undo it")
	}
}

func TestOtherKeysCancelTheQuestion(t *testing.T) {
	st := &study.State{LitAt: t0}
	st.AddTask("a")
	st.AddTask("b")
	h := newHarness(st)

	h.keys(tea.KeyUp, tea.KeyEnter, tea.KeyEsc, tea.KeyEnter)
	if h.m.confirm != confirmDone || st.Tasks[1].Done {
		t.Fatal("esc should cancel, so the next enter only asks again")
	}
	h.keys(tea.KeyUp, tea.KeyEnter) // moving away cancels; this asks about "a"
	if st.Tasks[1].Done || st.Tasks[0].Done {
		t.Fatal("moving must not confirm anything")
	}

	// Questions also expire on their own.
	h.m.confirmAt = time.Now().Add(-confirmTimeout - time.Second)
	h.m.advance(time.Now())
	if h.m.confirm != confirmNone {
		t.Fatal("the question should time out")
	}
}

func TestEnterDoesNotConfirmARemoval(t *testing.T) {
	st := &study.State{}
	st.AddTask("keep me")
	h := newHarness(st)
	h.keys(tea.KeyUp, tea.KeyBackspace, tea.KeyEnter)
	if len(st.Tasks) != 1 {
		t.Fatal("enter should cancel a pending removal, not confirm it")
	}
}

func TestHeldKeysDontChainConfirmations(t *testing.T) {
	st := &study.State{LitAt: t0}
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		st.AddTask(s)
	}
	h := newHarness(st)
	h.keys(tea.KeyUp, tea.KeyUp, tea.KeyUp, tea.KeyUp, tea.KeyUp)
	for i := 0; i < 10; i++ { // backspace held down
		h.keys(tea.KeyBackspace)
	}
	if len(st.Tasks) != 4 {
		t.Fatalf("holding backspace removed %d tasks, want 1", 5-len(st.Tasks))
	}
	// A deliberate press after a pause works again.
	h.pause()
	h.keys(tea.KeyBackspace)
	h.keys(tea.KeyBackspace)
	if len(st.Tasks) != 3 {
		t.Fatalf("after a pause, two presses should remove one more: %d left", len(st.Tasks))
	}

	// A third quick enter after putting the fire out must not relight it.
	h.pause()
	h.keys(tea.KeyUp, tea.KeyUp, tea.KeyUp, tea.KeyUp, tea.KeyUp)
	h.keys(tea.KeyEnter, tea.KeyEnter, tea.KeyEnter)
	if st.Lit() || len(st.History) != 1 {
		t.Fatalf("lit=%v history=%d: triple enter should only put the fire out", st.Lit(), len(st.History))
	}
}

func TestIgnitionSparksStartFresh(t *testing.T) {
	h := newHarness(nil)
	h.m.started = time.Now().Add(-10 * time.Second) // ten seconds in, m.t still 0
	h.keys(tea.KeyEnter)
	if len(h.m.bursts) != 1 || h.m.bursts[0] < 9.9 {
		t.Fatalf("burst stamped at %v, want about 10s", h.m.bursts)
	}
}

func TestRemovingATask(t *testing.T) {
	st := &study.State{}
	st.AddTask("keep")
	st.AddTask("drop")
	h := newHarness(st)

	h.keys(tea.KeyUp, tea.KeyBackspace)
	if len(st.Tasks) != 2 || !strings.Contains(h.screen(), "remove? ⌫") {
		t.Fatal("one backspace should only ask")
	}
	h.keys(tea.KeyBackspace)
	if len(st.Tasks) != 1 || st.Tasks[0].Text != "keep" {
		t.Fatalf("tasks = %+v", st.Tasks)
	}
	if h.m.cursor != 1 {
		t.Errorf("cursor = %d, want the input line", h.m.cursor)
	}
}

func TestPuttingTheFireOut(t *testing.T) {
	st := &study.State{LitAt: t0}
	st.AddTask("essay")
	h := newHarness(st)
	h.now = t0.Add(42 * time.Minute)

	h.keys(tea.KeyUp, tea.KeyUp)
	if h.m.cursor != fireRow {
		t.Fatalf("cursor = %d, want the fire", h.m.cursor)
	}
	h.keys(tea.KeyEnter)
	if !st.Lit() || !strings.Contains(h.screen(), "put out the fire?") {
		t.Fatal("one enter should only ask")
	}
	h.keys(tea.KeyEnter)
	if st.Lit() || len(st.Tasks) != 0 || len(st.History) != 1 {
		t.Fatalf("fire should be out with tasks filed away: %+v", st)
	}
	if got := st.History[0].Duration(); got != 42*time.Minute {
		t.Errorf("session lasted %v", got)
	}
	if h.m.smoke() <= 0 {
		t.Error("a fire that was just put out should smoke")
	}
	if !strings.Contains(h.screen(), "today 42m") {
		t.Errorf("expected the day's total:\n%s", h.screen())
	}
}

func TestClockRunsWhileLit(t *testing.T) {
	h := newHarness(&study.State{LitAt: t0})
	h.now = t0.Add(2*time.Hour + 20*time.Minute + 38*time.Second)
	if !strings.Contains(h.screen(), "2h 20m 38s") {
		t.Fatalf("expected the clock:\n%s", h.screen())
	}
}

func TestTypingAndEditing(t *testing.T) {
	h := newHarness(nil)
	h.typ("  hello   world")
	if got := string(h.m.input); got != "hello world" {
		t.Fatalf("input = %q", got)
	}
	h.keys(tea.KeyCtrlW)
	if got := string(h.m.input); got != "hello " {
		t.Fatalf("after ctrl+w input = %q", got)
	}
	h.keys(tea.KeyBackspace, tea.KeyBackspace)
	if got := string(h.m.input); got != "hell" {
		t.Fatalf("after backspace input = %q", got)
	}
	h.keys(tea.KeyEsc)
	if len(h.m.input) != 0 {
		t.Fatal("esc should clear the input")
	}
	h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pasted\nline"), Paste: true})
	if got := string(h.m.input); got != "pasted line" {
		t.Fatalf("pasted input = %q", got)
	}
}

func TestQuitKeys(t *testing.T) {
	h := newHarness(nil)
	if cmd := h.send(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil {
		t.Fatal("ctrl+c should quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c should quit")
	}
	h.typ("x")
	if cmd := h.send(tea.KeyMsg{Type: tea.KeyCtrlD}); cmd != nil {
		t.Fatal("ctrl+d with text typed should not quit")
	}
}

func TestSaveErrorsShow(t *testing.T) {
	h := newHarness(nil)
	h.m.save = func(*study.State) error { return errors.New("disk full") }
	h.typ("a")
	h.keys(tea.KeyEnter)
	if !strings.Contains(h.screen(), "can't save: disk full") {
		t.Fatalf("expected the save error:\n%s", h.screen())
	}
}

func TestFireGrowsAndSparksOnLevelUp(t *testing.T) {
	h := newHarness(&study.State{LitAt: t0})
	h.m = settle(h.m, 50)
	small := h.m.size
	h.now = t0.Add(50 * time.Minute)
	h.m = settle(h.m, 50)
	if h.m.size <= small {
		t.Fatalf("fire should grow: %v -> %v", small, h.m.size)
	}
	if h.m.level != study.Level(50*time.Minute) {
		t.Errorf("level = %d", h.m.level)
	}
}

func TestShortTerminalsKeepTheClock(t *testing.T) {
	st := &study.State{LitAt: t0}
	st.AddTask("a")
	st.AddTask("b")
	st.AddTask("c")
	h := newHarness(st)
	h.now = t0.Add(5 * time.Minute)
	for height := 4; height <= 9; height++ {
		h.send(tea.WindowSizeMsg{Width: 60, Height: height})
		if !strings.Contains(h.screen(), "5m 00s") {
			t.Errorf("height %d: the clock is missing:\n%s", height, h.screen())
		}
	}
}

func TestALotOfTasks(t *testing.T) {
	st := &study.State{LitAt: t0}
	for i := 0; i < study.MaxTasks; i++ {
		st.AddTask(fmt.Sprintf("task %02d", i))
	}
	h := newHarness(st)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	screen := h.screen()
	if !strings.Contains(screen, "↑") || !strings.Contains(screen, "more") || !strings.Contains(screen, "enter task here") {
		t.Fatalf("a long list should scroll and keep the new-task line:\n%s", screen)
	}
	// Move to the top: the first task shows, with a count of what's below.
	for i := 0; i < study.MaxTasks; i++ {
		h.keys(tea.KeyUp)
	}
	h.keys(tea.KeyDown) // the first task, just under the clock
	screen = h.screen()
	if !strings.Contains(screen, "task 00") || !strings.Contains(screen, "↓") {
		t.Fatalf("at the top, the first task and a count below should show:\n%s", screen)
	}
	// The list is full: more tasks are refused, with a note.
	h.keys(tea.KeyEsc)
	h.typ("one more")
	h.keys(tea.KeyEnter)
	if len(st.Tasks) != study.MaxTasks || !strings.Contains(h.screen(), "plenty of tasks") {
		t.Fatalf("tasks past the limit should be refused, have %d:\n%s", len(st.Tasks), h.screen())
	}
}

func TestTheFireSlowsDownWhenUnfocused(t *testing.T) {
	h := newHarness(&study.State{LitAt: t0})
	interval := func() time.Duration {
		start := time.Now()
		h.m.tick()() // runs the timer
		return time.Since(start)
	}
	if d := interval(); d > frameInterval+60*time.Millisecond {
		t.Fatalf("focused frames should come every %v, took %v", frameInterval, d)
	}
	h.send(tea.BlurMsg{})
	if d := interval(); d < blurInterval-30*time.Millisecond {
		t.Fatalf("unfocused frames should slow to %v, took %v", blurInterval, d)
	}
	h.send(tea.FocusMsg{})
	if d := interval(); d > frameInterval+60*time.Millisecond {
		t.Fatalf("focus should bring full speed back, took %v", d)
	}
}

func TestTaskWindow(t *testing.T) {
	for _, tc := range []struct{ n, focus, slots, first, last int }{
		{5, 2, 10, 0, 5},    // everything fits
		{20, 0, 6, 0, 5},    // top: no count above, so one more task
		{20, 20, 6, 15, 20}, // the new-task line: the last tasks
		{20, 10, 6, 8, 12},  // the middle: counts above and below
		{20, 7, 2, 7, 8},    // too small for counts
	} {
		first, last := taskWindow(tc.n, tc.focus, tc.slots)
		if first != tc.first || last != tc.last {
			t.Errorf("taskWindow(%d, %d, %d) = %d, %d; want %d, %d", tc.n, tc.focus, tc.slots, first, last, tc.first, tc.last)
		}
		if tc.focus < tc.n && (tc.focus < first || tc.focus >= last) {
			t.Errorf("taskWindow(%d, %d, %d) hides the focused task", tc.n, tc.focus, tc.slots)
		}
	}
}

// The card must always fit the terminal, however small, and sit against
// the bottom-right corner.
func TestViewFitsAnySize(t *testing.T) {
	st := &study.State{LitAt: t0}
	for i := 0; i < 12; i++ {
		st.AddTask(strings.Repeat("long task name ", 4))
	}
	st.AddTask(strings.Repeat("\u2714\ufe0f", 30)) // emoji with a variation selector draw two columns wide
	h := newHarness(st)
	h.m = settle(h.m, 30)
	for _, sz := range [][2]int{{80, 30}, {120, 50}, {44, 16}, {30, 10}, {23, 12}, {27, 20}, {31, 9}, {20, 6}, {10, 3}, {1, 1}, {200, 4}, {60, 5}} {
		h.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		view := h.m.View()
		lines := strings.Split(view, "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: view is %d lines tall", sz[0], sz[1], len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > sz[0] {
				t.Errorf("%dx%d: line %d is %d wide", sz[0], sz[1], i, w)
			}
		}
	}

	// Bottom-right: the last line is the margin, and the card's right edge
	// leaves two columns free.
	h.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	lines := strings.Split(ansi.Strip(h.m.View()), "\n")
	if len(lines) != 30-marginBottom {
		t.Fatalf("view should fill all but the bottom margin, got %d lines", len(lines))
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "select") || len(strings.TrimRight(last, " ")) > 80-marginRight {
		t.Errorf("hint should sit at the bottom right: %q", last)
	}
}
