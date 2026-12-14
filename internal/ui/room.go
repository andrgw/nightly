package ui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
)

// RoomConn is a live connection to a room. *room.Client is the real one;
// tests use a fake.
type RoomConn interface {
	Code() string
	Updates() <-chan room.Update
	Send(room.Presence)
	Leave()
}

// Dialer connects to the room code on server.
type Dialer func(server, code string, me room.Presence) RoomConn

func dialRoom(server, code string, me room.Presence) RoomConn { return room.Join(server, code, me) }

type roomMsg struct {
	conn RoomConn
	u    room.Update
	ok   bool // false once the connection's updates have closed
}

// listen waits for the next update from conn.
func listen(conn RoomConn) tea.Cmd {
	return func() tea.Msg {
		u, ok := <-conn.Updates()
		return roomMsg{conn: conn, u: u, ok: ok}
	}
}

const (
	noticeLife = 5 * time.Second
	// roomCooldown spaces out commands that start or join rooms, so a
	// stuck key or a burst of commands doesn't hammer the server.
	roomCooldown = 2 * time.Second
	panelWidth   = 32 // the room list beside the fire
	panelGap     = 2
	maxListed    = 8
	nameWidth    = 9
	clockWidth   = 10
	commandHelp  = "unknown command · try /help"
)

// say shows a short message in place of the hint for a few seconds.
func (m *Model) say(format string, args ...any) {
	m.notice, m.noticeAt = fmt.Sprintf(format, args...), time.Now()
}

// command runs a line typed into the task box that starts with a slash.
func (m *Model) command(line string) tea.Cmd {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
	switch strings.ToLower(fields[0]) {
	case "/room", "/share":
		if m.conn != nil {
			m.say("room %s · share the code to study together", m.conn.Code())
			return nil
		}
		return m.join(room.NewCode())
	case "/join":
		code, ok := room.NormalizeCode(arg)
		if !ok {
			m.say("that doesn't look like a room code")
			return nil
		}
		return m.join(code)
	case "/leave":
		if m.conn == nil {
			m.say("you're not in a room")
			return nil
		}
		m.leave()
		m.say("left the room")
		return nil
	case "/help", "/commands":
		m.help = true
		return nil
	case "/name":
		name := room.CleanName(arg)
		if name == "" {
			m.say("you're %s · /name <new name> to change it", m.name())
			return nil
		}
		m.st.Name = name
		m.persist()
		m.say("you're %s now", name)
		return nil
	}
	m.say(commandHelp)
	return nil
}

func (m *Model) join(code string) tea.Cmd {
	switch {
	case m.demo:
		m.say("rooms are off in demo mode")
		return nil
	case m.server == "":
		m.say("rooms need a server · see the readme")
		return nil
	case m.conn != nil && m.conn.Code() == code:
		m.say("you're already in room %s", code)
		return nil
	case time.Since(m.lastJoin) < roomCooldown:
		m.say("give it a second")
		return nil
	}
	m.lastJoin = time.Now()
	m.leave()
	m.connect(code)
	m.st.Room, m.st.RoomServer = code, room.BaseURL(m.server)
	m.persist()
	if m.st.Name == "" {
		m.say("joined room %s · /name <your name> so friends know it's you", code)
	} else {
		m.say("joined room %s · share the code to study together", code)
	}
	return listen(m.conn)
}

func (m *Model) connect(code string) {
	m.conn = m.dial(m.server, code, m.presence(code))
	m.snap, m.roomStatus, m.roomErr = nil, room.Connecting, nil
}

// leave drops the room without holding up the interface on the network.
func (m *Model) leave() {
	if m.conn == nil {
		return
	}
	go m.conn.Leave()
	m.conn, m.snap = nil, nil
	m.st.Room, m.st.RoomServer = "", ""
	m.persist()
}

// Close says goodbye to the room, if there is one. Call it after the
// program ends.
func (m Model) Close() {
	if m.conn != nil {
		m.conn.Leave()
	}
}

// name is how you appear to your room: the name you set with /name, or
// "someone". Nothing about you is shared unless you choose to.
func (m *Model) name() string {
	if n := room.CleanName(m.st.Name); n != "" {
		return n
	}
	return "someone"
}

// roomKey is your key for one room on the current server.
func (m *Model) roomKey(code string) string { return room.RoomKey(m.st.Key, m.server, code) }

// me is your public id in the current room.
func (m *Model) me() string {
	if m.conn == nil {
		return ""
	}
	return room.PublicID(m.roomKey(m.conn.Code()))
}

// presence is what you share with the room code: never your tasks, only
// how many there are.
func (m *Model) presence(code string) room.Presence {
	now := m.now()
	done := 0
	for _, t := range m.st.Tasks {
		if t.Done {
			done++
		}
	}
	p := room.Presence{
		Key:   m.roomKey(code),
		Name:  m.name(),
		Lit:   m.st.Lit(),
		Done:  done,
		Total: len(m.st.Tasks),
	}
	if p.Lit {
		p.ElapsedMS = m.st.Elapsed(now).Milliseconds()
		p.Level = study.Level(m.st.Today(now))
	}
	return p
}

// share sends your presence to the room after a change.
func (m *Model) share() {
	if m.conn != nil {
		m.conn.Send(m.presence(m.conn.Code()))
	}
}

func (m *Model) onRoom(msg roomMsg) tea.Cmd {
	if m.conn == nil || msg.conn != m.conn || !msg.ok {
		return nil // news from a room we've left
	}
	if errors.Is(msg.u.Err, room.ErrFull) {
		m.leave()
		m.say("that room is full")
		return nil
	}
	// Say why the server turned us away, once rather than on every retry.
	var refused *room.Refusal
	if errors.As(msg.u.Err, &refused) && (m.roomErr == nil || m.roomErr.Error() != refused.Error()) {
		m.say("room: %s", refused.Msg)
	}
	if msg.u.Status == room.Waking && m.roomStatus != room.Waking {
		m.say("waking up the server · can take a minute")
	}
	m.roomStatus, m.roomErr = msg.u.Status, msg.u.Err
	if msg.u.Snapshot != nil {
		if m.snap != nil {
			m.greet(m.snap, msg.u.Snapshot)
		}
		m.snap, m.snapAt = msg.u.Snapshot, msg.u.At
	}
	return listen(m.conn)
}

// greet notes who came and went between two snapshots of the room. A
// burst of comings and goings becomes one note, so a busy room can't
// flood the hint line.
func (m *Model) greet(before, after *room.Snapshot) {
	me := m.me()
	was := map[string]string{}
	for _, p := range before.Members {
		was[p.ID] = p.Name
	}
	var came []string
	for _, p := range after.Members {
		if _, ok := was[p.ID]; !ok && p.ID != me {
			came = append(came, p.Name)
		}
		delete(was, p.ID)
	}
	var went []string
	for id, name := range was {
		if id != me {
			went = append(went, name)
		}
	}
	switch {
	case len(came)+len(went) > 1:
		m.say("%d people came and went", len(came)+len(went))
	case len(came) == 1:
		m.say("%s sat down by the fire", came[0])
	case len(went) == 1:
		m.say("%s headed off", went[0])
	}
}

// others are the people in the room besides you.
func (m Model) others() []room.Member {
	if m.snap == nil {
		return nil
	}
	me := m.me()
	var out []room.Member
	for _, p := range m.snap.Members {
		if p.ID != me {
			out = append(out, p)
		}
	}
	return out
}

// roomLines lists the room: its code and how the connection is doing, then
// everyone else with their fire and clock.
func (m Model) roomLines() []string {
	if m.conn == nil {
		return nil
	}
	head := "room " + m.conn.Code()
	switch {
	case m.roomStatus == room.Live && m.snap != nil:
		head += fmt.Sprintf(" · %d here", len(m.snap.Members))
	case m.roomStatus == room.Offline:
		head += " · offline"
	case m.roomStatus == room.Waking:
		head += " · waking up"
	default:
		head += " · connecting"
	}
	lines := []string{m.sty.dim.Render(ansi.Truncate(head, panelWidth, "…"))}
	others := m.others()
	for i, p := range others {
		if i == maxListed {
			lines = append(lines, m.sty.faint.Render(fmt.Sprintf("+ %d more", len(others)-maxListed)))
			break
		}
		lines = append(lines, m.memberLine(p))
	}
	if len(others) == 0 && m.roomStatus == room.Live {
		lines = append(lines, m.sty.faint.Render("no one else here yet"))
	}
	return lines
}

// miniFires are the little fires in the room list, by growth level.
var miniFires = [...]string{"   .", "   ,", "   (", "  ()", " (()", "(())", "(())"}

func (m Model) memberLine(p room.Member) string {
	fire := m.sty.faint.Render(miniFires[0])
	clock := m.sty.dim.Render(padRight("out", clockWidth))
	if p.Lit {
		lvl := max(1, min(p.Level, len(miniFires)-1))
		fire = m.color(lvl + 2).Render(miniFires[lvl])
		elapsed := p.Elapsed() + time.Since(m.snapAt)
		clock = m.sty.prompt.Render(padRight(study.Format(elapsed), clockWidth))
	}
	name := padRight(ansi.Truncate(p.Name, nameWidth, "…"), nameWidth)
	line := fire + " " + m.sty.text.Render(name) + " " + clock
	if p.Total > 0 {
		line += m.sty.dim.Render(fmt.Sprintf(" %d/%d", p.Done, p.Total))
	}
	return line
}

// color is the style for a flame heat level.
func (m Model) color(heat int) lipgloss.Style {
	c := m.sty.th.Flame[max(1, min(heat, len(m.sty.th.Flame)-1))]
	st, ok := m.sty.cells[c]
	if !ok {
		st = lipgloss.NewStyle().Foreground(c)
		m.sty.cells[c] = st
	}
	return st
}
