package study

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormat(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{-5 * time.Second, "0s"},
		{38 * time.Second, "38s"},
		{65 * time.Second, "1m 05s"},
		{2*time.Hour + 20*time.Minute + 38*time.Second, "2h 20m 38s"},
		{2*time.Hour + 5*time.Second, "2h 00m 05s"},
		{26*time.Hour + 12*time.Second, "1d 02h 00m 12s"},
		{(365+3)*24*time.Hour + time.Hour, "1y 3d 01h 00m 00s"},
		{1500 * time.Millisecond, "1s"},
	}
	for _, c := range cases {
		if got := Format(c.d); got != c.want {
			t.Errorf("Format(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestFormatShort(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{38 * time.Second, "38s"},
		{45*time.Minute + 59*time.Second, "45m"},
		{3*time.Hour + 2*time.Minute + 30*time.Second, "3h 02m"},
	}
	for _, c := range cases {
		if got := FormatShort(c.d); got != c.want {
			t.Errorf("FormatShort(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestHistoryIsCapped(t *testing.T) {
	var s State
	t0 := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	for i := 0; i < maxHistory+10; i++ {
		s.Light(t0.Add(time.Duration(i) * time.Hour))
		s.PutOut(t0.Add(time.Duration(i)*time.Hour + time.Minute))
	}
	if len(s.History) != maxHistory || !s.History[0].Start.Equal(t0.Add(10*time.Hour)) {
		t.Fatalf("history has %d fires starting %v", len(s.History), s.History[0].Start)
	}
}

func TestSavesIgnoreLeftoverTempFiles(t *testing.T) {
	dir := t.TempDir()
	store, st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// A file planted where an older version put its temporary file: a
	// symlink to somewhere else must not be followed or overwritten.
	target := filepath.Join(dir, "target")
	os.WriteFile(target, []byte("keep me"), 0o644)
	os.Symlink(target, filepath.Join(dir, "state.json.tmp"))
	st.AddTask("x")
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "keep me" {
		t.Fatal("saving followed a planted symlink")
	}
	if info, _ := os.Stat(filepath.Join(dir, "state.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("state.json is %o", info.Mode().Perm())
	}
}

func TestFireLifecycle(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local)
	var s State
	s.AddTask("  read   chapter\n3 ")
	if s.Tasks[0].Text != "read chapter 3" {
		t.Fatalf("task text not cleaned: %q", s.Tasks[0].Text)
	}
	if s.AddTask(" \t ") {
		t.Fatal("blank task was added")
	}

	s.Light(t0)
	s.Light(t0.Add(time.Hour)) // already lit: must not restart the clock
	if got := s.Elapsed(t0.Add(90 * time.Second)); got != 90*time.Second {
		t.Fatalf("Elapsed = %v", got)
	}
	s.SetDone(0, true, t0.Add(time.Minute))
	s.AddTask("problem set 4")

	sess := s.PutOut(t0.Add(time.Hour))
	if s.Lit() || len(s.Tasks) != 0 {
		t.Fatal("putting the fire out should clear it and its tasks")
	}
	if sess.Duration() != time.Hour || sess.Done() != 1 || len(sess.Tasks) != 2 {
		t.Fatalf("unexpected session %+v", sess)
	}

	// A second fire the same evening adds to the day's total.
	s.Light(t0.Add(2 * time.Hour))
	now := t0.Add(2*time.Hour + 30*time.Minute)
	if got := s.Today(now); got != 90*time.Minute {
		t.Fatalf("Today = %v, want 1h30m", got)
	}
	if got := s.DoneToday(now); got != 1 {
		t.Fatalf("DoneToday = %d, want 1", got)
	}
}

func TestClocksIgnoreTheMonotonicReading(t *testing.T) {
	// time.Now carries a monotonic reading that stops while a laptop
	// sleeps. Kept, it would make a fire's clock skip the sleep until the
	// next restart.
	var s State
	s.Light(time.Now())
	if strings.Contains(s.LitAt.String(), "m=") {
		t.Fatalf("LitAt kept a monotonic reading: %v", s.LitAt)
	}
	sess := s.PutOut(time.Now())
	if strings.Contains(sess.End.String(), "m=") {
		t.Fatalf("End kept a monotonic reading: %v", sess.End)
	}
}

func TestStudyDayRollsOverAt4am(t *testing.T) {
	evening := time.Date(2026, 12, 9, 22, 0, 0, 0, time.Local)
	lateNight := time.Date(2026, 12, 10, 2, 0, 0, 0, time.Local)
	morning := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)

	// A fire lit before midnight keeps counting toward that evening.
	var s State
	s.Light(evening)
	if got := s.Today(lateNight); got != 4*time.Hour {
		t.Errorf("Today = %v, want 4h", got)
	}
	s.PutOut(evening.Add(time.Hour))
	if got := s.Today(lateNight); got != time.Hour {
		t.Errorf("at 2am the evening's hour should still count, got %v", got)
	}
	if got := s.Today(morning); got != 0 {
		t.Errorf("9am starts a new day, got %v", got)
	}
}

func TestLevels(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want int
	}{
		{0, 1},
		{14 * time.Minute, 1},
		{15 * time.Minute, 2},
		{2 * time.Hour, 4},
		{10 * time.Hour, MaxLevel},
	}
	for _, c := range cases {
		if got := Level(c.d); got != c.want {
			t.Errorf("Level(%v) = %d, want %d", c.d, got, c.want)
		}
	}
	if Size(1) <= 0 || Size(MaxLevel) != 1 || Size(2) <= Size(1) {
		t.Error("sizes should grow from small to 1")
	}
}

func TestStoreRoundTripAndLock(t *testing.T) {
	dir := t.TempDir()
	store, st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.AddTask("flashcards")
	st.Light(time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}

	if _, _, err := Open(dir); !errors.Is(err, ErrBusy) {
		t.Fatalf("second Open = %v, want ErrBusy", err)
	}
	store.Close()

	store2, st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	if !st2.Lit() || len(st2.Tasks) != 1 || st2.Tasks[0].Text != "flashcards" {
		t.Fatalf("state did not survive a round trip: %+v", st2)
	}
}

func TestTasksCantCarryTerminalTricks(t *testing.T) {
	for in, want := range map[string]string{
		"read\x1b[2J chapter\x07 3": "read[2J chapter 3",
		"a\u009bb":                  "ab",
		"\u202ereversed":            "reversed",
		"tabs\tand\nnewlines":       "tabs and newlines",
	} {
		if got := CleanTask(in); got != want {
			t.Errorf("CleanTask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStateIsPrivateAndCleanedOnLoad(t *testing.T) {
	dir := t.TempDir()
	hostile := `{"tasks":[{"text":"ok"},{"text":"\u001b]0;pwned\u0007"},{"text":"\u001b"}]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(hostile), 0o644); err != nil {
		t.Fatal(err)
	}
	store, st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if len(st.Tasks) != 2 || st.Tasks[1].Text != "]0;pwned" {
		t.Fatalf("tasks after load: %+v", st.Tasks)
	}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("state.json is %o, want 600: it holds tasks and the room key", perm)
	}
}

func TestOpenRefusesCorruptState(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(dir); err == nil {
		t.Fatal("expected an error for a corrupt state file")
	}
	// The failed Open must not leave the lock held.
	if s, _, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("still expected the corrupt-file error")
	} else if errors.Is(err, ErrBusy) {
		t.Fatal("lock leaked after a failed Open")
	}
}
