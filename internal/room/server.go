package room

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// memberTTL is how long a member stays without a heartbeat. Clients
	// send one every heartbeat interval, well inside this.
	memberTTL = 45 * time.Second
	pingEvery = 20 * time.Second
	maxRooms  = 20000
	maxBody   = 4 << 10
	// membersPerIP caps how many rooms one address can be in at once,
	// counting every key it uses, so a few machines can't fill the server.
	membersPerIP = 64

	// keyHeader carries a member's key when they watch their room.
	keyHeader = "X-Nightly-Key"
)

// ServerOptions configure a Server.
type ServerOptions struct {
	// ProxyHops is how many reverse proxies sit in front of the server,
	// each adding to X-Forwarded-For. Leave it 0 when clients connect
	// directly; set it right behind proxies, or the rate limits see the
	// proxy's address instead of each client's. GET /whoami shows the
	// address the server would use for you.
	ProxyHops int
}

// Server relays presence between the members of each room. Rooms live only
// in memory: they appear when someone joins and vanish when everyone has
// gone.
type Server struct {
	opts  ServerOptions
	limit *limiter
	now   func() time.Time

	mu        sync.Mutex
	rooms     map[string]*hub
	ipMembers map[string]int // memberships per address, across all rooms
}

type hub struct {
	members map[string]*member // by public id
}

type member struct {
	m    Member
	seen time.Time // when the server last heard from them
	ip   string
	// watch is the member's open stream, if any.
	watch *watcher
}

// watcher is one open stream. done closes when the stream must end:
// its member left or went quiet, or opened a newer stream.
type watcher struct {
	ch   chan Snapshot
	done chan struct{}
}

func (w *watcher) stop() {
	select {
	case <-w.done:
	default:
		close(w.done)
	}
}

// NewServer makes an empty server.
func NewServer(opts ServerOptions) *Server {
	return &Server{
		opts:      opts,
		limit:     newLimiter(),
		now:       time.Now,
		rooms:     map[string]*hub{},
		ipMembers: map[string]int{},
	}
}

// Handler serves the room API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	// whoami shows the address the server counts a request as coming
	// from, and how it got there, to help set ProxyHops.
	mux.HandleFunc("GET /whoami", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "you: %s\nhops: %d\nx-forwarded-for: %s\nremote: %s\n",
			clientIP(r, s.opts.ProxyHops), s.opts.ProxyHops,
			strings.Join(r.Header.Values("X-Forwarded-For"), " | "), normalizeIP(r.RemoteAddr))
	})
	mux.HandleFunc("POST /rooms/{code}/presence", s.presence)
	mux.HandleFunc("POST /rooms/{code}/leave", s.leave)
	mux.HandleFunc("GET /rooms/{code}/events", s.events)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != "/healthz" && !s.limit.allow(clientIP(r, s.opts.ProxyHops), s.now()) {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Run sweeps out quiet members and idle rate-limit state every few seconds
// until ctx is done.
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

// Sweep drops members who have gone quiet, rooms nobody is in, and
// rate-limit state for addresses that have gone quiet.
func (s *Server) Sweep() {
	now := s.now()
	s.limit.sweep(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for code, h := range s.rooms {
		changed := false
		for id, mem := range h.members {
			if now.Sub(mem.seen) > memberTTL {
				s.removeLocked(h, id)
				changed = true
			}
		}
		if len(h.members) == 0 {
			delete(s.rooms, code)
		} else if changed {
			s.broadcastLocked(code, h)
		}
	}
}

// removeLocked takes a member out of a room and ends their stream.
func (s *Server) removeLocked(h *hub, id string) {
	mem := h.members[id]
	if mem == nil {
		return
	}
	if mem.watch != nil {
		mem.watch.stop()
	}
	s.uncountLocked(mem.ip)
	delete(h.members, id)
}

func (s *Server) uncountLocked(ip string) {
	if s.ipMembers[ip]--; s.ipMembers[ip] <= 0 {
		delete(s.ipMembers, ip)
	}
}

func roomCode(w http.ResponseWriter, r *http.Request) (string, bool) {
	code, ok := NormalizeCode(r.PathValue("code"))
	if !ok {
		http.Error(w, "that isn't a room code", http.StatusBadRequest)
	}
	return code, ok
}

// decode reads a small JSON body. Requests must say they're JSON, which
// web pages can't do across sites without the server's permission, so a
// page can't quietly use its visitors to flood the server.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		http.Error(w, "send JSON", http.StatusUnsupportedMediaType)
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) presence(w http.ResponseWriter, r *http.Request) {
	code, ok := roomCode(w, r)
	if !ok {
		return
	}
	var p Presence
	if !decode(w, r, &p) {
		return
	}
	if !ValidKey(p.Key) {
		http.Error(w, "bad key", http.StatusBadRequest)
		return
	}
	m := p.member()
	ip := clientIP(r, s.opts.ProxyHops)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.rooms[code]
	old := (*member)(nil)
	if h != nil {
		old = h.members[m.ID]
	}
	if old == nil {
		switch {
		case s.ipMembers[ip] >= membersPerIP:
			http.Error(w, "too many rooms from your address", http.StatusTooManyRequests)
			return
		case h == nil && len(s.rooms) >= maxRooms:
			http.Error(w, "the server is full", http.StatusServiceUnavailable)
			return
		case h != nil && len(h.members) >= MaxMembers:
			http.Error(w, "that room is full", http.StatusConflict)
			return
		}
		if h == nil {
			h = &hub{members: map[string]*member{}}
			s.rooms[code] = h
		}
		s.ipMembers[ip]++
		h.members[m.ID] = &member{m: m, seen: now, ip: ip}
		s.broadcastLocked(code, h)
	} else {
		if old.ip != ip { // the member moved networks
			s.uncountLocked(old.ip)
			s.ipMembers[ip]++
			old.ip = ip
		}
		changed := old.differs(m, now)
		old.m, old.seen = m, now
		// Heartbeats that change nothing watchers can see aren't passed
		// on; watchers count clocks on by themselves.
		if changed {
			s.broadcastLocked(code, h)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// differs reports whether m changes what the room sees, beyond clocks
// moving on as expected since the member last reported.
func (old *member) differs(m Member, now time.Time) bool {
	o := old.m
	if o.Name != m.Name || o.Lit != m.Lit || o.Level != m.Level || o.Done != m.Done || o.Total != m.Total {
		return true
	}
	// A clock that's off from where the old one should be by now: a fire
	// put out and relit between heartbeats, or a correction.
	drift := m.ElapsedMS - (o.ElapsedMS + now.Sub(old.seen).Milliseconds())
	return m.Lit && (drift > 5000 || drift < -5000)
}

func (s *Server) leave(w http.ResponseWriter, r *http.Request) {
	code, ok := roomCode(w, r)
	if !ok {
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !ValidKey(body.Key) {
		http.Error(w, "bad key", http.StatusBadRequest)
		return
	}
	id := PublicID(body.Key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.rooms[code]; h != nil && h.members[id] != nil {
		s.removeLocked(h, id)
		if len(h.members) == 0 {
			delete(s.rooms, code)
		} else {
			s.broadcastLocked(code, h)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// events streams a room to one of its members: the whole room straight
// away, then again every time it changes, with a comment line now and then
// so idle connections stay open through proxies. Only members can watch,
// one stream each, and the stream ends when they leave or go quiet.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	code, ok := roomCode(w, r)
	if !ok {
		return
	}
	key := r.Header.Get(keyHeader)
	if !ValidKey(key) {
		http.Error(w, "send your key", http.StatusUnauthorized)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ip := clientIP(r, s.opts.ProxyHops)
	if !s.limit.open(ip, s.now()) {
		http.Error(w, "too many open streams", http.StatusTooManyRequests)
		return
	}
	defer s.limit.close(ip)

	id := PublicID(key)
	wt := &watcher{ch: make(chan Snapshot, 1), done: make(chan struct{})}
	s.mu.Lock()
	h := s.rooms[code]
	var mem *member
	if h != nil {
		mem = h.members[id]
	}
	if mem == nil {
		s.mu.Unlock()
		http.Error(w, "join the room first", http.StatusForbidden)
		return
	}
	if mem.watch != nil {
		mem.watch.stop() // a newer stream replaces the old one
	}
	mem.watch = wt
	first := s.snapshotLocked(code, h)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if mem.watch == wt {
			mem.watch = nil
		}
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
		case <-wt.done:
			return
		case snap := <-wt.ch:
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
// on by the time since each member last reported, so watchers can count on
// from here without anyone's clocks needing to agree.
func (s *Server) snapshotLocked(code string, h *hub) Snapshot {
	now := s.now()
	snap := Snapshot{Code: code, Members: make([]Member, 0, len(h.members))}
	for _, mem := range h.members {
		m := mem.m
		if m.Lit {
			m.ElapsedMS += now.Sub(mem.seen).Milliseconds()
		}
		snap.Members = append(snap.Members, m)
	}
	sort.Slice(snap.Members, func(i, j int) bool {
		a, b := snap.Members[i], snap.Members[j]
		if a.Name != b.Name {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.ID < b.ID
	})
	return snap
}

// broadcastLocked sends the room to every member watching it. A watcher
// that hasn't read the last one yet gets this one instead, since only the
// latest matters.
func (s *Server) broadcastLocked(code string, h *hub) {
	snap := s.snapshotLocked(code, h)
	for _, mem := range h.members {
		if mem.watch == nil {
			continue
		}
		select {
		case <-mem.watch.ch:
		default:
		}
		select {
		case mem.watch.ch <- snap:
		default:
		}
	}
}
