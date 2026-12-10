package room

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

const (
	// memberTTL is how long a member stays without a heartbeat. Clients
	// send one every heartbeat interval, well inside this.
	memberTTL = 45 * time.Second
	pingEvery = 20 * time.Second
	maxRooms  = 5000
	maxSubs   = 64 // watchers per room
	maxBody   = 4 << 10
)

// Server relays presence between the members of each room. Rooms live only
// in memory; they appear when someone joins and vanish when everyone has
// gone.
type Server struct {
	mu    sync.Mutex
	rooms map[string]*hub
	now   func() time.Time
}

type hub struct {
	members map[string]*member
	subs    map[chan Snapshot]struct{}
}

type member struct {
	p    Presence
	seen time.Time // when the server last heard from them
}

// NewServer makes an empty server.
func NewServer() *Server {
	return &Server{rooms: map[string]*hub{}, now: time.Now}
}

// Handler serves the room API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST /rooms/{code}/presence", s.presence)
	mux.HandleFunc("POST /rooms/{code}/leave", s.leave)
	mux.HandleFunc("GET /rooms/{code}/events", s.events)
	return mux
}

// Run drops members whose heartbeats have stopped, every few seconds, until
// ctx is done.
func (s *Server) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep()
		}
	}
}

// Sweep drops members who have gone quiet and rooms nobody is in or
// watching.
func (s *Server) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for code, h := range s.rooms {
		changed := false
		for id, m := range h.members {
			if now.Sub(m.seen) > memberTTL {
				delete(h.members, id)
				changed = true
			}
		}
		if changed {
			s.broadcastLocked(code, h)
		}
		if len(h.members) == 0 && len(h.subs) == 0 {
			delete(s.rooms, code)
		}
	}
}

// hubLocked finds or makes the room for code. It returns nil when the
// server is full.
func (s *Server) hubLocked(code string) *hub {
	if h := s.rooms[code]; h != nil {
		return h
	}
	if len(s.rooms) >= maxRooms {
		return nil
	}
	h := &hub{members: map[string]*member{}, subs: map[chan Snapshot]struct{}{}}
	s.rooms[code] = h
	return h
}

func (s *Server) presence(w http.ResponseWriter, r *http.Request) {
	code, ok := NormalizeCode(r.PathValue("code"))
	if !ok {
		http.Error(w, "that isn't a room code", http.StatusBadRequest)
		return
	}
	var p Presence
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&p); err != nil || !validID(p.ID) {
		http.Error(w, "bad presence", http.StatusBadRequest)
		return
	}
	p.tidy()

	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hubLocked(code)
	if h == nil {
		http.Error(w, "the server is full", http.StatusServiceUnavailable)
		return
	}
	old, here := h.members[p.ID]
	if !here && len(h.members) >= MaxMembers {
		http.Error(w, "that room is full", http.StatusConflict)
		return
	}
	now := s.now()
	h.members[p.ID] = &member{p: p, seen: now}
	// Heartbeats that change nothing watchers can see aren't passed on;
	// watchers count clocks on by themselves.
	if !here || old.differs(p, now) {
		s.broadcastLocked(code, h)
	}
	w.WriteHeader(http.StatusNoContent)
}

// differs reports whether p changes what the room sees, beyond clocks
// moving on as expected since the member last reported.
func (m *member) differs(p Presence, now time.Time) bool {
	o := m.p
	if o.Name != p.Name || o.Lit != p.Lit || o.Level != p.Level || o.Done != p.Done || o.Total != p.Total {
		return true
	}
	// A clock that's off from where the old one should be by now: a fire
	// put out and relit between heartbeats, or a correction.
	drift := p.ElapsedMS - (o.ElapsedMS + now.Sub(m.seen).Milliseconds())
	return p.Lit && (drift > 5000 || drift < -5000)
}

func (s *Server) leave(w http.ResponseWriter, r *http.Request) {
	code, ok := NormalizeCode(r.PathValue("code"))
	if !ok {
		http.Error(w, "that isn't a room code", http.StatusBadRequest)
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.rooms[code]; h != nil {
		if _, here := h.members[body.ID]; here {
			delete(h.members, body.ID)
			s.broadcastLocked(code, h)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// events streams the room to one watcher: the whole room straight away,
// then again every time it changes, with a comment line now and then so
// idle connections stay open through proxies.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	code, ok := NormalizeCode(r.PathValue("code"))
	if !ok {
		http.Error(w, "that isn't a room code", http.StatusBadRequest)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	ch := make(chan Snapshot, 1)
	s.mu.Lock()
	h := s.hubLocked(code)
	if h == nil || len(h.subs) >= maxSubs {
		s.mu.Unlock()
		http.Error(w, "too busy", http.StatusServiceUnavailable)
		return
	}
	h.subs[ch] = struct{}{}
	first := s.snapshotLocked(code, h)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(h.subs, ch)
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(snap Snapshot) error {
		data, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	if send(first) != nil {
		return
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case snap := <-ch:
			if send(snap) != nil {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// snapshotLocked is the room as of now. Clocks of burning fires are moved
// on by the time since each member last reported, so watchers can count
// on from here without anyone's clocks needing to agree.
func (s *Server) snapshotLocked(code string, h *hub) Snapshot {
	now := s.now()
	snap := Snapshot{Code: code, Members: make([]Presence, 0, len(h.members))}
	for _, m := range h.members {
		p := m.p
		if p.Lit {
			since := now.Sub(m.seen).Milliseconds()
			p.ElapsedMS += since
			p.TodayMS += since
		}
		snap.Members = append(snap.Members, p)
	}
	sort.Slice(snap.Members, func(i, j int) bool {
		a, b := snap.Members[i], snap.Members[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return snap
}

// broadcastLocked sends the room to every watcher. A watcher that hasn't
// read the last one yet gets this one instead, since only the latest
// matters.
func (s *Server) broadcastLocked(code string, h *hub) {
	snap := s.snapshotLocked(code, h)
	for ch := range h.subs {
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- snap:
		default:
		}
	}
}
