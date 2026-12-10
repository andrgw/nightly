// Package ui is nightly's terminal interface: a campfire in the bottom-right
// corner with a study clock and this fire's tasks underneath.
package ui

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

// Options configure a Model.
type Options struct {
	State *study.State
	// Save is called after every change. Nil means nothing is saved.
	Save func(*study.State) error
	// Now is the study clock; demo mode speeds it up. Defaults to the
	// wall clock.
	Now   func() time.Time
	Theme theme.Theme
	// Seed gives the fire its own flicker.
	Seed uint32

	// Server relays rooms; empty means rooms can't be used. Dial connects
	// to one and defaults to room.Join. Demo turns rooms off, since a
	// sped-up clock would mislead everyone else.
	Server string
	Dial   Dialer
	Demo   bool
}

type confirmKind int

const (
	confirmNone confirmKind = iota
	confirmDone
	confirmUndo
	confirmRemove
	confirmPutOut
)

const (
	// fireRow is the cursor position of the clock under the fire. The
	// tasks follow at 0..n-1, and the new-task line sits at n.
	fireRow = -1

	frameInterval = 80 * time.Millisecond
	// blurInterval is the frame rate while the terminal isn't focused:
	// still a living fire in the corner of your eye, for a fraction of the
	// work.
	blurInterval   = 200 * time.Millisecond
	idleInterval   = time.Second
	confirmTimeout = 4 * time.Second
	// repeatGap is the pause that tells a fresh key press from a held key
	// repeating or a nervous extra tap. Presses of the key that just
	// confirmed something are ignored until there's been one.
	repeatGap = 300 * time.Millisecond
	burstLife = 3.0 // seconds a burst lasts: the spark shower, then the flare settling
	smokeLife = 25.0
	glowLife  = 45.0
)

// Model is the Bubble Tea model.
type Model struct {
	st   *study.State
	save func(*study.State) error
	now  func() time.Time
	sty  styles
	seed uint32

	width, height int
	blurred       bool // the terminal said it lost focus

	cursor     int
	input      []rune
	confirm    confirmKind
	confirmRow int
	confirmAt  time.Time
	err        error // the last save error, if any

	lastKey   tea.KeyType
	lastKeyAt time.Time
	holding   bool        // swallowing a held or doubled key after a confirm
	hold      tea.KeyType // which key

	// Animation runs on real time, apart from the study clock.
	started  time.Time
	lastTick time.Time
	tickID   int
	t        float64 // seconds since start
	size     float64 // the fire's drawn size, eased toward its real size
	level    int     // growth level last frame, to notice when it grows
	bursts   []float64
	outAt    float64 // when the fire was last put out, in animation time

	// Studying together.
	server     string
	dial       Dialer
	demo       bool
	conn       RoomConn
	snap       *room.Snapshot
	snapAt     time.Time
	roomStatus room.Status
	roomErr    error
	notice     string
	noticeAt   time.Time
	lastJoin   time.Time // when a room was last started or joined

	// help shows the list of commands and keys until the next key press.
	help bool

	// The questions asked before the fire.
	step step
	pick int // the highlighted choice on the study-with-friends question
}

type tickMsg struct {
	id int
	at time.Time
}

// New builds a model.
func New(o Options) Model {
	if o.Now == nil {
		o.Now = wallClock
	}
	if o.State == nil {
		o.State = &study.State{}
	}
	if o.Dial == nil {
		o.Dial = dialRoom
	}
	start := time.Now()
	m := Model{
		st:       o.State,
		save:     o.Save,
		now:      o.Now,
		sty:      newStyles(o.Theme),
		seed:     o.Seed,
		started:  start,
		lastTick: start,
		outAt:    math.Inf(-1),
		server:   o.Server,
		dial:     o.Dial,
		demo:     o.Demo,
	}
	m.cursor = m.inputRow()
	if m.st.Lit() {
		m.level = study.Level(m.st.Today(m.now()))
	}
	if !room.ValidKey(m.st.Key) {
		m.st.Key = room.NewKey()
	}
	// Only rejoin a saved room on the server it belongs to: telling a
	// different server the code would let it into the room.
	if code, ok := room.NormalizeCode(m.st.Room); ok && m.st.RoomServer == room.BaseURL(m.server) {
		m.st.Room = code
	} else {
		m.st.Room, m.st.RoomServer = "", ""
	}
	// Rejoin the room you were in last time.
	if code := m.st.Room; code != "" && m.server != "" && !m.demo {
		m.connect(code)
	}
	m.step = m.firstStep()
	return m
}

// Init starts the animation clock, and listens to the room if there is
// one.
func (m Model) Init() tea.Cmd {
	if m.conn != nil {
		return tea.Batch(m.tick(), listen(m.conn))
	}
	return m.tick()
}

// Update handles a message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BlurMsg:
		m.blurred = true
	case tea.FocusMsg:
		m.blurred = false
		cmd := m.kick() // back to full speed now, not at the next slow tick
		return m, cmd
	case tickMsg:
		if msg.id != m.tickID {
			return m, nil // a newer tick loop has taken over
		}
		m.advance(msg.at)
		return m, m.tick()
	case tea.KeyMsg:
		return m.key(msg)
	case roomMsg:
		cmd := m.onRoom(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) inputRow() int { return len(m.st.Tasks) }

// tick schedules the next frame: quickly while anything moves, slowly when
// the fire is cold and still.
func (m Model) tick() tea.Cmd {
	d := idleInterval
	switch {
	case m.animating() && m.blurred:
		d = blurInterval
	case m.animating():
		d = frameInterval
	}
	id := m.tickID
	return tea.Tick(d, func(at time.Time) tea.Msg { return tickMsg{id: id, at: at} })
}

// kick restarts the tick loop at once, so a change shows without waiting
// out a slow idle tick. The old loop dies when its tick arrives stale.
func (m *Model) kick() tea.Cmd {
	m.tickID++
	m.lastTick = time.Now() // so the next frame doesn't jump ahead
	return m.tick()
}

// clock is the animation time right now. m.t only moves on ticks, which
// come a second apart while the fire is cold.
func (m Model) clock() float64 { return time.Since(m.started).Seconds() }

// wallClock is the study clock: wall time without Go's monotonic reading,
// which stops while a laptop sleeps. A fire keeps burning through sleep,
// and its clock must read the same before and after a restart.
func wallClock() time.Time { return time.Now().Round(0) }

func (m Model) animating() bool {
	return m.st.Lit() || m.size > 0 || len(m.bursts) > 0 || m.smoke() > 0 || m.glow() > 0
}

// advance moves the animation forward to real time at.
func (m *Model) advance(at time.Time) {
	dt := math.Max(0, math.Min(at.Sub(m.lastTick).Seconds(), 0.5))
	m.lastTick = at
	m.t = at.Sub(m.started).Seconds()

	target := 0.0
	if m.st.Lit() {
		lvl := study.Level(m.st.Today(m.now()))
		if m.level > 0 && lvl > m.level {
			m.burst() // the fire just grew
		}
		if lvl != m.level {
			m.level = lvl
			m.share()
		}
		target = study.Size(lvl)
	} else {
		m.level = 0
	}
	rate := 1.6 // growing eases in over a couple of seconds
	if target < m.size {
		rate = 3 // going out is quicker
	}
	m.size += (target - m.size) * (1 - math.Exp(-dt*rate))
	if math.Abs(target-m.size) < 0.003 {
		m.size = target
	}

	live := m.bursts[:0]
	for _, b := range m.bursts {
		if m.t-b < burstLife {
			live = append(live, b)
		}
	}
	m.bursts = live

	if m.confirm != confirmNone && at.Sub(m.confirmAt) > confirmTimeout {
		m.confirm = confirmNone
	}
	if m.notice != "" && at.Sub(m.noticeAt) > noticeLife {
		m.notice = ""
	}
}

func (m *Model) burst() { m.bursts = append(m.bursts, m.clock()) }

// smoke is how much smoke rises from a fire that was just put out.
func (m Model) smoke() float64 {
	if m.st.Lit() {
		return 0
	}
	return math.Max(0, 1-(m.t-m.outAt)/smokeLife) * 0.9
}

// glow is how brightly the coals shine: fully while lit, then fading.
func (m Model) glow() float64 {
	if m.st.Lit() {
		return 1
	}
	return math.Max(0, 1-(m.t-m.outAt)/glowLife) * 0.7
}

// persist saves the state and tells the room about the change.
func (m *Model) persist() {
	if m.save != nil {
		m.err = m.save(m.st)
	}
	m.share()
}
