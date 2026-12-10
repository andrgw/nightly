// Package study keeps track of fires: when one was lit, the tasks that go
// with it, and the fires that came before.
package study

import (
	"time"

	"github.com/andrgw/nightly/internal/text"
)

const (
	// MaxTaskLen caps a task's length in characters.
	MaxTaskLen = 120
	// MaxTasks caps how many tasks one fire can hold.
	MaxTasks = 50
	// maxHistory caps how many past fires are kept, so the state file
	// stays small. That's years of studying.
	maxHistory = 2000
)

// Task is one thing to get done while the fire burns.
type Task struct {
	Text   string    `json:"text"`
	Done   bool      `json:"done,omitempty"`
	DoneAt time.Time `json:"done_at,omitzero"`
}

// Session is a fire that has been put out.
type Session struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Tasks []Task    `json:"tasks,omitempty"`
}

// Duration is how long the fire burned.
func (s Session) Duration() time.Duration { return s.End.Sub(s.Start) }

// Done counts the session's finished tasks.
func (s Session) Done() int { return countDone(s.Tasks) }

// State is everything nightly remembers between runs.
type State struct {
	// LitAt is when the current fire was lit. It is zero while the fire is
	// out.
	LitAt time.Time `json:"lit_at,omitzero"`
	// Tasks belong to the current fire. Tasks added while the fire is out
	// are plans for the next one.
	Tasks []Task `json:"tasks,omitempty"`
	// History holds every fire that has been put out, oldest first.
	History []Session `json:"history,omitempty"`

	// For studying with others: your secret master key (each room gets
	// its own key made from it), the name your room sees, the room you're
	// in and the server it's on, and the server to use.
	Key        string `json:"key,omitempty"`
	Name       string `json:"name,omitempty"`
	Room       string `json:"room,omitempty"`
	RoomServer string `json:"room_server,omitempty"`
	Server     string `json:"server,omitempty"`
	// LastPick is what they chose last time nightly asked whether to study
	// with friends: start, join or solo.
	LastPick string `json:"last_pick,omitempty"`
}

// Lit reports whether the fire is burning.
func (s *State) Lit() bool { return !s.LitAt.IsZero() }

// Light starts a fire. It does nothing if one is already burning.
func (s *State) Light(now time.Time) {
	if !s.Lit() {
		s.LitAt = now.Round(0) // wall time only; see Elapsed
	}
}

// PutOut ends the current fire, files it in the history and clears its
// tasks so the next fire starts fresh. It returns the finished session.
func (s *State) PutOut(now time.Time) Session {
	if !s.Lit() {
		return Session{}
	}
	now = now.Round(0)
	if now.Before(s.LitAt) {
		now = s.LitAt
	}
	sess := Session{Start: s.LitAt, End: now, Tasks: s.Tasks}
	s.History = append(s.History, sess)
	if over := len(s.History) - maxHistory; over > 0 {
		s.History = append(s.History[:0:0], s.History[over:]...)
	}
	s.LitAt = time.Time{}
	s.Tasks = nil
	return sess
}

// Elapsed is how long the current fire has been burning, by the wall clock:
// it counts time the computer spent asleep, and reads the same after a
// restart as before one.
func (s *State) Elapsed(now time.Time) time.Duration {
	now = now.Round(0)
	if !s.Lit() || now.Before(s.LitAt) {
		return 0
	}
	return now.Sub(s.LitAt)
}

// AddTask adds a task to the end of the list. Whitespace is tidied, and an
// empty task, or one past MaxTasks, is ignored. It reports whether a task
// was added.
func (s *State) AddTask(text string) bool {
	text = CleanTask(text)
	if text == "" || s.Full() {
		return false
	}
	s.Tasks = append(s.Tasks, Task{Text: text})
	return true
}

// Full reports whether the fire already has MaxTasks tasks.
func (s *State) Full() bool { return len(s.Tasks) >= MaxTasks }

// SetDone marks task i finished or not.
func (s *State) SetDone(i int, done bool, now time.Time) {
	if i < 0 || i >= len(s.Tasks) {
		return
	}
	s.Tasks[i].Done = done
	s.Tasks[i].DoneAt = time.Time{}
	if done {
		s.Tasks[i].DoneAt = now.Round(0)
	}
}

// RemoveTask deletes task i.
func (s *State) RemoveTask(i int) {
	if i < 0 || i >= len(s.Tasks) {
		return
	}
	s.Tasks = append(s.Tasks[:i], s.Tasks[i+1:]...)
}

// day is the span of the study day the totals are counted over: the day of
// the burning fire, or of now when the fire is out.
func (s *State) day(now time.Time) (start, end time.Time) {
	t := now
	if s.Lit() {
		t = s.LitAt
	}
	start = dayStart(t)
	return start, dayStart(start.Add(28 * time.Hour))
}

// Today is the total time studied on the current study day, including the
// fire that is burning now.
func (s *State) Today(now time.Time) time.Duration {
	start, end := s.day(now)
	var total time.Duration
	for _, h := range s.History {
		if !h.Start.Before(start) && h.Start.Before(end) {
			total += h.Duration()
		}
	}
	return total + s.Elapsed(now)
}

// DoneToday counts the tasks finished on the current study day.
func (s *State) DoneToday(now time.Time) int {
	start, end := s.day(now)
	n := countDone(s.Tasks)
	for _, h := range s.History {
		if !h.Start.Before(start) && h.Start.Before(end) {
			n += h.Done()
		}
	}
	return n
}

// dayStart is 4am local time on the study day t belongs to. Days roll over
// at 4am, so a late night that runs past midnight still belongs to the
// evening it started in.
func dayStart(t time.Time) time.Time {
	y, m, d := t.Add(-4 * time.Hour).Date()
	return time.Date(y, m, d, 4, 0, 0, 0, t.Location())
}

// growth lists how much study in a day it takes to reach each fire size.
var growth = []time.Duration{
	0,
	15 * time.Minute,
	45 * time.Minute,
	90 * time.Minute,
	150 * time.Minute,
	240 * time.Minute,
}

// Level is the fire's size step for a day's study, from 1 (kindling) to
// MaxLevel (roaring).
func Level(today time.Duration) int {
	lvl := 0
	for i, g := range growth {
		if today >= g {
			lvl = i
		}
	}
	return lvl + 1
}

// MaxLevel is the biggest the fire gets.
var MaxLevel = len(growth)

// Size converts a level into a fire size between 0 and 1.
func Size(level int) float64 {
	level = max(1, min(level, MaxLevel))
	return 0.22 + 0.78*float64(level-1)/float64(MaxLevel-1)
}

// CleanTask makes task text safe to keep and show: whitespace collapses to
// single spaces, characters that aren't printable (terminal escape codes,
// invisible formatting) are dropped, and the length is capped.
func CleanTask(s string) string { return text.Clean(s, MaxTaskLen) }

// tidy cleans state loaded from disk, in case the file was edited by hand.
func (s *State) tidy() {
	kept := s.Tasks[:0]
	for _, t := range s.Tasks {
		if t.Text = CleanTask(t.Text); t.Text != "" {
			kept = append(kept, t)
		}
	}
	s.Tasks = kept
}

func countDone(ts []Task) int {
	n := 0
	for _, t := range ts {
		if t.Done {
			n++
		}
	}
	return n
}
