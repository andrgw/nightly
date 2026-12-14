package ui

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

type fakeConn struct {
	code    string
	updates chan room.Update

	mu   sync.Mutex
	sent []room.Presence
	left chan struct{}
	once sync.Once
}

func (f *fakeConn) Code() string                { return f.code }
func (f *fakeConn) Updates() <-chan room.Update { return f.updates }
func (f *fakeConn) Send(p room.Presence) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, p)
}
func (f *fakeConn) Leave() { f.once.Do(func() { close(f.left) }) }

func (f *fakeConn) last() room.Presence {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[len(f.sent)-1]
}

type roomHarness struct {
	*harness
	conns []*fakeConn
}

func newRoomHarness(t *testing.T, st *study.State, server string) *roomHarness {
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
		Dial: func(_, code string, me room.Presence) RoomConn {
			c := &fakeConn{code: code, updates: make(chan room.Update, 4), left: make(chan struct{}), sent: []room.Presence{me}}
			rh.conns = append(rh.conns, c)
			return c
		},
	})
	rh.m.step = stepNone // past the start-up questions; onboard_test.go covers them
	rh.send(tea.WindowSizeMsg{Width: 100, Height: 34})
	return rh
}

func (rh *roomHarness) command(s string) {
	rh.typ(s)
	rh.keys(tea.KeyEnter)
}

func (rh *roomHarness) deliver(c *fakeConn, u room.Update) {
	u.At = time.Now()
	rh.send(roomMsg{conn: c, u: u, ok: true})
}

func TestRoomsNeedAServer(t *testing.T) {
	rh := newRoomHarness(t, nil, "")
	rh.command("/room")
	if len(rh.conns) != 0 || !strings.Contains(rh.screen(), "rooms need a server") {
		t.Fatalf("expected a no-server notice:\n%s", rh.screen())
	}
	if len(rh.m.st.Tasks) != 0 {
		t.Fatal("a command must not become a task")
	}
}

func TestStartingAndLeavingARoom(t *testing.T) {
	st := &study.State{LitAt: t0}
	st.AddTask("secret essay topic")
	st.SetDone(0, true, t0)
	rh := newRoomHarness(t, st, "http://rooms.test")
	rh.now = t0.Add(30 * time.Minute)

	rh.command("/room")
	if len(rh.conns) != 1 {
		t.Fatal("/room should connect")
	}
	c := rh.conns[0]
	if _, ok := room.NormalizeCode(c.code); !ok || st.Room != c.code {
		t.Fatalf("room code %q, saved %q", c.code, st.Room)
	}
	if !strings.Contains(rh.screen(), "joined room "+c.code) {
		t.Fatalf("expected the code to share:\n%s", rh.screen())
	}

	// What's shared: the fire and counts, never the task text.
	p := c.last()
	if !p.Lit || p.ElapsedMS != (30*time.Minute).Milliseconds() || p.Done != 1 || p.Total != 1 || !room.ValidKey(p.Key) {
		t.Errorf("shared presence = %+v", p)
	}

	// The room shows up beside the fire.
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Code: c.code, Members: []room.Member{
		{ID: room.PublicID(p.Key), Name: p.Name, Lit: true},
		{ID: "bbbbbbbbbbbbbbbb", Name: "maya", Lit: true, ElapsedMS: (62 * time.Minute).Milliseconds(), Level: 3, Done: 2, Total: 5},
		{ID: "cccccccccccccccc", Name: "leo"},
	}}})
	screen := rh.screen()
	for _, want := range []string{"room " + c.code + " · 3 here", "maya", "1h 02m", "2/5", "leo", "out"} {
		if !strings.Contains(screen, want) {
			t.Errorf("room list missing %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "secret essay topic") && strings.Count(screen, "secret essay topic") > 1 {
		t.Error("task text should only appear in your own list")
	}

	// Finishing work tells the room.
	sent := len(c.sent)
	rh.keys(tea.KeyUp, tea.KeyEnter, tea.KeyEnter) // undo the done task
	if len(c.sent) <= sent || c.last().Done != 0 {
		t.Errorf("changes should be shared, last = %+v", c.last())
	}

	rh.command("/leave")
	select {
	case <-c.left:
	case <-time.After(2 * time.Second):
		t.Fatal("/leave should leave the room")
	}
	if st.Room != "" || strings.Contains(rh.screen(), "· 3 here") {
		t.Error("leaving should forget the room and hide the list")
	}
}

func TestJoiningByCodeAndRejoiningLater(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2-xm4p")
	if len(rh.conns) != 1 || rh.conns[0].code != "k7q2xm4p" {
		t.Fatal("/join should connect to the typed code")
	}
	rh.command("/join nope")
	if len(rh.conns) != 1 || !strings.Contains(rh.screen(), "doesn't look like a room code") {
		t.Fatalf("a bad code should be refused:\n%s", rh.screen())
	}

	// Next launch rejoins the saved room.
	again := newRoomHarness(t, &study.State{Room: "k7q2xm4p", RoomServer: "http://rooms.test", Key: room.NewKey()}, "http://rooms.test")
	if len(again.conns) != 1 || again.conns[0].code != "k7q2xm4p" {
		t.Fatal("should rejoin the room from last time")
	}

	// A room saved on one server is never offered to another: telling a
	// different server the code would let it into the room.
	elsewhere := newRoomHarness(t, &study.State{Room: "k7q2xm4p", RoomServer: "http://rooms.test", Key: room.NewKey()}, "https://evil.example")
	if len(elsewhere.conns) != 0 || elsewhere.m.st.Room != "" {
		t.Fatal("a saved room must not be rejoined on a different server")
	}
}

func TestNamesAndUnknownCommands(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	rh.command("/name  Maya  R ")
	if rh.m.st.Name != "Maya R" || rh.conns[0].last().Name != "Maya R" {
		t.Fatalf("name = %q, shared %q", rh.m.st.Name, rh.conns[0].last().Name)
	}
	rh.command("/dance")
	if !strings.Contains(rh.screen(), "try /help") {
		t.Fatalf("expected command help:\n%s", rh.screen())
	}
}

func TestRoomListMovesUnderTheClockWhenNarrow(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	c := rh.conns[0]
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Code: "k7q2xm4p", Members: []room.Member{
		{ID: "bbbbbbbbbbbbbbbb", Name: "maya", Lit: true, Level: 2},
	}}})
	for _, w := range []int{100, 50} {
		rh.send(tea.WindowSizeMsg{Width: w, Height: 34})
		lines := strings.Split(ansi.Strip(rh.m.View()), "\n")
		found := false
		for _, l := range lines {
			if strings.Contains(l, "maya") {
				found = true
			}
			if len([]rune(l)) > w {
				t.Errorf("width %d: line too wide: %q", w, l)
			}
		}
		if !found {
			t.Errorf("width %d: room list missing", w)
		}
	}
}

func TestComingAndGoingIsNoted(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	c := rh.conns[0]
	me := room.Member{ID: rh.m.me(), Name: "me"}
	maya := room.Member{ID: "bbbbbbbbbbbbbbbb", Name: "maya"}
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Members: []room.Member{me}}})
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Members: []room.Member{maya, me}}})
	if !strings.Contains(rh.screen(), "maya sat down by the fire") {
		t.Fatalf("expected a join notice:\n%s", rh.screen())
	}
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Members: []room.Member{me}}})
	if !strings.Contains(rh.screen(), "maya headed off") {
		t.Fatalf("expected a leave notice:\n%s", rh.screen())
	}
}

func TestYourNameStaysPrivateUntilYouSetOne(t *testing.T) {
	t.Setenv("USER", "realloginname")
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/room")
	if got := rh.conns[0].last().Name; got != "someone" {
		t.Errorf("shared name %q, want someone", got)
	}
	if !strings.Contains(rh.screen(), "/name") {
		t.Errorf("joining without a name should suggest /name:\n%s", rh.screen())
	}
}

func TestAFullRoomIsLeft(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	c := rh.conns[0]
	if cmd := rh.send(roomMsg{conn: c, u: room.Update{Status: room.Offline, Err: room.ErrFull}, ok: true}); cmd != nil {
		t.Error("should stop listening to a full room")
	}
	if rh.m.conn != nil || rh.m.st.Room != "" || !strings.Contains(rh.screen(), "that room is full") {
		t.Fatalf("a full room should be left with a note:\n%s", rh.screen())
	}
}

func TestASleepingServerIsExplained(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/room")
	c := rh.conns[0]
	rh.deliver(c, room.Update{Status: room.Waking})
	if s := rh.screen(); !strings.Contains(s, c.code+" · waking up") || !strings.Contains(s, "waking up the server · can take a minute") {
		t.Fatalf("expected word that the server is waking:\n%s", s)
	}
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Code: c.code}})
	if s := rh.screen(); strings.Contains(s, c.code+" · waking up") {
		t.Fatalf("the room should look live once the server answers:\n%s", s)
	}
}

func TestBusyRoomsMakeOneNote(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	c := rh.conns[0]
	me := room.Member{ID: rh.m.me(), Name: "me"}
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Members: []room.Member{me}}})
	crowd := []room.Member{me}
	for i := 0; i < 5; i++ {
		crowd = append(crowd, room.Member{ID: strings.Repeat(string("abcde"[i]), 16), Name: "x"})
	}
	rh.deliver(c, room.Update{Status: room.Live, Snapshot: &room.Snapshot{Members: crowd}})
	if !strings.Contains(rh.screen(), "5 people came and went") {
		t.Fatalf("expected one note for the crowd:\n%s", rh.screen())
	}
}

func TestSaveErrorsBeatNotices(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.m.save = func(*study.State) error { return errors.New("disk full") }
	rh.command("/join k7q2xm4p")
	if !strings.Contains(rh.screen(), "can't save: disk full") {
		t.Fatalf("a save error should show over notices:\n%s", rh.screen())
	}
}

func TestJunkSavedRoomsAreIgnored(t *testing.T) {
	rh := newRoomHarness(t, &study.State{Room: "\x1b]0;pwned\x07"}, "http://rooms.test")
	if len(rh.conns) != 0 || rh.m.st.Room != "" {
		t.Fatal("a saved room that isn't a code must not be used")
	}
}

func TestEachRoomGetsItsOwnKey(t *testing.T) {
	st := &study.State{Key: room.NewKey()}
	rh := newRoomHarness(t, st, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	first := rh.conns[0].last().Key
	rh.m.lastJoin = time.Time{}
	rh.command("/join abcdefgh")
	second := rh.conns[1].last().Key
	if first == st.Key || second == st.Key || first == second || !room.ValidKey(first) {
		t.Fatal("rooms should get their own keys, never the master key")
	}
}

func TestHelpListsCommandsAndKeys(t *testing.T) {
	for _, cmd := range []string{"/help", "/commands"} {
		rh := newRoomHarness(t, nil, "http://rooms.test")
		rh.command(cmd)
		screen := rh.screen()
		for _, want := range []string{"/room", "/join <code>", "join a friend's room", "/leave", "/name <name>", "ctrl+c", "any key to close"} {
			if !strings.Contains(screen, want) {
				t.Errorf("%s: missing %q:\n%s", cmd, want, screen)
			}
		}
		// Any key closes it, and does nothing else.
		rh.keys(tea.KeyEnter)
		if rh.m.help || rh.m.st.Lit() || strings.Contains(rh.screen(), "any key to close") {
			t.Fatalf("%s: a key should only close the help", cmd)
		}
	}
}

func TestJoiningIsSpacedOut(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	rh.command("/join abcdefgh")
	if len(rh.conns) != 1 || !strings.Contains(rh.screen(), "give it a second") {
		t.Fatalf("a second join right away should wait:\n%s", rh.screen())
	}
}

func TestDemoModeKeepsRoomsOff(t *testing.T) {
	rh := &roomHarness{harness: &harness{now: t0}}
	rh.m = New(Options{State: &study.State{Room: "k7q2xm4p"}, Theme: theme.Dark, Server: "http://rooms.test", Demo: true,
		Dial: func(string, string, room.Presence) RoomConn { t.Fatal("demo mode must not dial"); return nil }})
	rh.send(tea.WindowSizeMsg{Width: 100, Height: 34})
	rh.command("/room")
	if !strings.Contains(rh.screen(), "rooms are off in demo mode") {
		t.Fatalf("expected the demo notice:\n%s", rh.screen())
	}
}

func TestNewsFromAnOldRoomIsIgnored(t *testing.T) {
	rh := newRoomHarness(t, nil, "http://rooms.test")
	rh.command("/join k7q2xm4p")
	old := rh.conns[0]
	rh.m.lastJoin = time.Time{} // wait out the cooldown
	rh.command("/join abcdefgh")
	if cmd := rh.send(roomMsg{conn: old, u: room.Update{Status: room.Live, Snapshot: &room.Snapshot{Code: "k7q2xm4p"}}, ok: true}); cmd != nil {
		t.Error("should stop listening to a room we've left")
	}
	if rh.m.snap != nil {
		t.Error("an old room's snapshot must not show")
	}
}
