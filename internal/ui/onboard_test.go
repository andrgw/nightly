package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

// fresh opens nightly the way main does, questions and all.
func fresh(t *testing.T, st *study.State, server string, demo bool) *roomHarness {
	t.Helper()
	if st == nil {
		st = &study.State{}
	}
	rh := &roomHarness{harness: &harness{now: t0}}
	rh.m = New(Options{
		State:  st,
		Theme:  theme.Dark,
		Now:    func() time.Time { return rh.now },
		Save:   func(*study.State) error { rh.saves++; return nil },
		Server: server,
		Demo:   demo,
		Dial: func(_, code string, me room.Presence) RoomConn {
			c := &fakeConn{code: code, updates: make(chan room.Update, 4), left: make(chan struct{}), sent: []room.Presence{me}}
			rh.conns = append(rh.conns, c)
			return c
		},
	})
	rh.send(tea.WindowSizeMsg{Width: 100, Height: 34})
	return rh
}

func TestFirstLaunchAsksYourNameThenAboutRooms(t *testing.T) {
	rh := fresh(t, nil, "http://rooms.test", false)
	if rh.m.step != stepName || !strings.Contains(rh.screen(), "what should friends call you?") {
		t.Fatalf("a first launch should ask for a name:\n%s", rh.screen())
	}
	// Enter with nothing typed asks again.
	rh.keys(tea.KeyEnter)
	if rh.m.step != stepName || !strings.Contains(rh.screen(), "type a name") {
		t.Fatalf("an empty name should be asked again:\n%s", rh.screen())
	}
	rh.typ("Maya R")
	rh.keys(tea.KeyEnter)
	if rh.m.st.Name != "Maya R" || rh.m.step != stepRoom {
		t.Fatalf("name %q, step %d", rh.m.st.Name, rh.m.step)
	}
	screen := rh.screen()
	for _, want := range []string{"hi Maya R. study with friends?", "start a room", "join a room", "study solo"} {
		if !strings.Contains(screen, want) {
			t.Errorf("missing %q:\n%s", want, screen)
		}
	}
	// Starting a room is the first choice.
	rh.keys(tea.KeyEnter)
	if rh.m.step != stepNone || len(rh.conns) != 1 || rh.m.st.LastPick != "start" {
		t.Fatalf("start a room: step %d, %d connections, pick %q", rh.m.step, len(rh.conns), rh.m.st.LastPick)
	}
	if !strings.Contains(rh.screen(), "joined room "+rh.conns[0].code) {
		t.Fatalf("expected the code to share:\n%s", rh.screen())
	}
	if rh.conns[0].last().Name != "Maya R" {
		t.Error("the room should know the name just given")
	}
}

func TestTheNameCanBeSkipped(t *testing.T) {
	rh := fresh(t, nil, "http://rooms.test", false)
	rh.keys(tea.KeyEsc)
	if rh.m.st.Name != "" || rh.m.step != stepRoom || strings.Contains(rh.screen(), "hi ") {
		t.Fatalf("skipping should leave no name and go on to rooms:\n%s", rh.screen())
	}
}

func TestStudyingSoloIsRemembered(t *testing.T) {
	st := &study.State{Name: "ana"}
	rh := fresh(t, st, "http://rooms.test", false)
	rh.keys(tea.KeyDown, tea.KeyDown, tea.KeyEnter)
	if rh.m.step != stepNone || len(rh.conns) != 0 || st.LastPick != "solo" {
		t.Fatalf("solo: step %d, %d connections, pick %q", rh.m.step, len(rh.conns), st.LastPick)
	}
	if !strings.Contains(rh.screen(), "light the fire") {
		t.Fatalf("after the questions comes the fire:\n%s", rh.screen())
	}
	// Next time, the same choice is offered first.
	again := fresh(t, st, "http://rooms.test", false)
	if again.m.step != stepRoom || picks[again.m.pick].key != "solo" {
		t.Fatalf("expected solo to be offered first, got %q", picks[again.m.pick].key)
	}
	again.keys(tea.KeyEnter)
	if again.m.step != stepNone || len(again.conns) != 0 {
		t.Fatal("one enter should go straight to the fire")
	}
}

func TestJoiningByCode(t *testing.T) {
	rh := fresh(t, &study.State{Name: "ana"}, "http://rooms.test", false)
	rh.keys(tea.KeyDown, tea.KeyEnter)
	if rh.m.step != stepCode || !strings.Contains(rh.screen(), "what's the room code?") {
		t.Fatalf("join a room should ask for the code:\n%s", rh.screen())
	}
	rh.typ("nope")
	rh.keys(tea.KeyEnter)
	if rh.m.step != stepCode || !strings.Contains(rh.screen(), "doesn't look like a room code") {
		t.Fatalf("a bad code should be refused:\n%s", rh.screen())
	}
	rh.keys(tea.KeyCtrlU)
	rh.typ("k7q2-xm4p")
	rh.keys(tea.KeyEnter)
	if rh.m.step != stepNone || len(rh.conns) != 1 || rh.conns[0].code != "k7q2xm4p" {
		t.Fatalf("joining by code failed: step %d", rh.m.step)
	}

	// Esc from the code goes back to the choices.
	back := fresh(t, &study.State{Name: "ana"}, "http://rooms.test", false)
	back.keys(tea.KeyDown, tea.KeyEnter, tea.KeyEsc)
	if back.m.step != stepRoom {
		t.Fatalf("esc from the code should go back, step %d", back.m.step)
	}
}

func TestNoQuestionsWhenTheyDontApply(t *testing.T) {
	cases := map[string]*roomHarness{
		"a fire still burning": fresh(t, &study.State{LitAt: t0}, "http://rooms.test", false),
		"demo mode":            fresh(t, nil, "http://rooms.test", true),
		"rejoining a room":     fresh(t, &study.State{Name: "ana", Room: "k7q2xm4p", RoomServer: "http://rooms.test", Key: room.NewKey()}, "http://rooms.test", false),
	}
	for name, rh := range cases {
		if rh.m.step != stepNone {
			t.Errorf("%s: expected no questions, got step %d", name, rh.m.step)
		}
	}
	// With no server, the name is still asked, but not about rooms.
	rh := fresh(t, nil, "", false)
	rh.typ("ana")
	rh.keys(tea.KeyEnter)
	if rh.m.step != stepNone {
		t.Fatalf("with no server there's nothing to ask about rooms, step %d", rh.m.step)
	}
}

func TestQuestionsComeBeforeTheFire(t *testing.T) {
	rh := fresh(t, nil, "http://rooms.test", false)
	rh.typ("read chapter 3")
	rh.keys(tea.KeyEnter)
	if len(rh.m.st.Tasks) != 0 || rh.m.st.Lit() {
		t.Fatal("answering a question must not add a task or light the fire")
	}
	if cmd := rh.send(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil {
		t.Fatal("ctrl+c should still quit during the questions")
	}
}

func TestQuestionsFitSmallTerminals(t *testing.T) {
	rh := fresh(t, nil, "http://rooms.test", false)
	for _, sz := range [][2]int{{80, 30}, {44, 12}, {30, 8}, {22, 4}, {10, 2}} {
		rh.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		lines := strings.Split(rh.m.View(), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
	}
}
