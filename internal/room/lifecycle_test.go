package room

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientAddr(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.9:5555"
	r.Header.Add("X-Forwarded-For", "6.6.6.6, 1.2.3.4")
	r.Header.Add("X-Forwarded-For", "172.16.0.5")
	for hops, want := range map[int]string{0: "10.0.0.9", 1: "172.16.0.5", 2: "1.2.3.4", 9: "10.0.0.9"} {
		if got := clientAddr(r, hops).host; got != want {
			t.Errorf("hops %d: got %s, want %s", hops, got, want)
		}
	}

	// Something that isn't an address can't become anyone's identity.
	junk := httptest.NewRequest(http.MethodGet, "/", nil)
	junk.RemoteAddr = "10.0.0.9:5555"
	junk.Header.Set("X-Forwarded-For", "not-an-ip, 172.16.0.5")
	if got := clientAddr(junk, 2).host; got != "10.0.0.9" {
		t.Errorf("a junk entry should fall back to the connection's address, got %s", got)
	}

	at := func(remote string) addr {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remote
		return clientAddr(r, 0)
	}
	a, b, c := at("[2001:db8:1:2:aaaa::1]:443"), at("[2001:db8:1:2:bbbb::9]:443"), at("[2001:db8:1:ff::1]:443")
	if a.host != b.host {
		t.Error("addresses in one IPv6 /64 should be one host")
	}
	if a.host == c.host || a.block != c.block {
		t.Error("different /64s in one /48 should be different hosts in the same block")
	}
}

func TestStreamsPerHostAreCapped(t *testing.T) {
	l := newLimiter()
	now := time.Now()
	host := addr{"1.2.3.4", "1.2.3.4"}
	for i := 0; i < streamsPerHost; i++ {
		if !l.open(host, now) {
			t.Fatalf("stream %d refused", i)
		}
	}
	if l.open(host, now) {
		t.Fatal("one host shouldn't hold more than streamsPerHost streams")
	}
	if !l.open(addr{"5.6.7.8", "5.6.7.8"}, now) {
		t.Fatal("another host should still get a stream")
	}
	l.close(host)
	if !l.open(host, now) {
		t.Fatal("closing a stream should free its slot")
	}
}

func TestIPv6BlocksShareALimit(t *testing.T) {
	l := newLimiter()
	now := time.Now()
	opened := 0
	for i := 0; i < 63; i++ { // 63 /64s from one /48, each taking its full share
		a := addr{fmt.Sprintf("2001:db8:1:%x::/64", i), "2001:db8:1::/48"}
		for j := 0; j < streamsPerHost; j++ {
			if l.open(a, now) {
				opened++
			}
		}
	}
	if opened != streamsPerHost*blockFactor {
		t.Fatalf("one /48 opened %d streams, want %d", opened, streamsPerHost*blockFactor)
	}
}

func TestMovingMembersDoesntDodgeLimits(t *testing.T) {
	srv := NewServer(ServerOptions{})
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	h := srv.Handler()
	join := func(from string, i int) int {
		now = now.Add(time.Second)
		return do(h, http.MethodPost, "/rooms/"+roomName(i)+"/presence", from, Presence{Key: key(i), Name: "x"}, nil).Code
	}
	for i := 0; i < membersPerHost; i++ {
		join("198.51.100.1:1", i)
	}
	for i := 0; i < membersPerHost; i++ { // the same members, heartbeating from elsewhere
		join("198.51.100.2:1", i)
	}
	if c := join("198.51.100.1:1", 1000); c != http.StatusTooManyRequests {
		t.Fatalf("the first address should still be at its limit, got %d", c)
	}
}

func TestRoomKeysDifferPerServerAndRoom(t *testing.T) {
	master := NewKey()
	a := RoomKey(master, "https://rooms.example.com", code)
	if !ValidKey(a) || a != RoomKey(master, "rooms.example.com", code) {
		t.Fatal("a room key should be valid and stable for one server and room")
	}
	if a == RoomKey(master, "https://evil.example", code) ||
		a == RoomKey(master, "https://rooms.example.com", "zzzzzzzz") || a == master {
		t.Fatal("keys must differ between servers and rooms, and from the master key")
	}
}

func TestRefusalsAreCleaned(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no\x1b]0;pwned\x07 thanks", http.StatusForbidden)
	}))
	defer ts.Close()
	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "me"})
	defer c.Leave()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u := <-c.Updates():
			var r *Refusal
			if errors.As(u.Err, &r) {
				if strings.ContainsAny(r.Msg, "\x1b\x07") {
					t.Fatalf("a refusal carried escape codes: %q", r.Msg)
				}
				return
			}
		case <-deadline:
			t.Fatal("expected a refusal")
		}
	}
}

func TestRoomsComeAndGo(t *testing.T) {
	srv := NewServer(ServerOptions{})
	h := srv.Handler()
	path := "/rooms/" + code
	members := func() int {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		if r := srv.rooms[code]; r != nil {
			return len(r.members)
		}
		return -1 // no room
	}
	post(h, path+"/presence", Presence{Key: key(0), Name: "a"})
	post(h, path+"/presence", Presence{Key: key(1), Name: "b"})
	post(h, path+"/presence", Presence{Key: key(1), Name: "b"}) // a heartbeat isn't a second member
	if n := members(); n != 2 {
		t.Fatalf("members = %d, want 2", n)
	}
	post(h, path+"/leave", map[string]string{"key": key(0)})
	post(h, path+"/leave", map[string]string{"key": key(0)}) // leaving twice is harmless
	if n := members(); n != 1 {
		t.Fatalf("after one left, members = %d, want 1", n)
	}
	post(h, path+"/leave", map[string]string{"key": key(1)})
	if n := members(); n != -1 {
		t.Fatalf("an empty room should be gone, members = %d", n)
	}
	// The code works again later, for a brand-new room.
	post(h, path+"/presence", Presence{Key: key(2), Name: "c"})
	srv.mu.Lock()
	snap := srv.snapshotLocked(code, srv.rooms[code])
	srv.mu.Unlock()
	if names(snap) != "c" {
		t.Fatalf("a reused code should start empty, got %s", names(snap))
	}
}

func TestRoomsRecoverAfterTheServerRestarts(t *testing.T) {
	var current atomic.Pointer[http.Handler]
	set := func(s *Server) { h := s.Handler(); current.Store(&h) }
	set(NewServer(ServerOptions{}))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(*current.Load()).ServeHTTP(w, r)
	}))
	defer ts.Close()

	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "sam"})
	defer c.Leave()
	next(t, c, func(s Snapshot) bool { return names(s) == "sam" })

	// A restart (or a free host spinning down) forgets every room.
	set(NewServer(ServerOptions{}))
	ts.CloseClientConnections()
	next(t, c, func(s Snapshot) bool { return names(s) == "sam" })
}

func TestSleepingServersGetTimeToWake(t *testing.T) {
	oldPost, oldAfter, oldLimit := postTimeout, wakeAfter, wakeTimeout
	postTimeout, wakeAfter, wakeTimeout = 100*time.Millisecond, 50*time.Millisecond, 5*time.Second
	defer func() { postTimeout, wakeAfter, wakeTimeout = oldPost, oldAfter, oldLimit }()

	// Like a free host that was asleep, the first request waits while the
	// server starts, for longer than an ordinary update may take.
	h := NewServer(ServerOptions{}).Handler()
	var asleep atomic.Bool
	var abandoned atomic.Int32
	asleep.Store(true)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asleep.Swap(false) {
			// Reading the body first lets the server notice a client that
			// hangs up while it waits.
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			select {
			case <-time.After(400 * time.Millisecond):
			case <-r.Context().Done():
				abandoned.Add(1)
				return
			}
		}
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()

	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "sam"})
	defer c.Leave()
	select {
	case u := <-c.Updates():
		if u.Status != Waking {
			t.Fatalf("first update is %+v, want word that the server is waking", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no word that the server is waking")
	}
	next(t, c, func(s Snapshot) bool { return names(s) == "sam" })
	if abandoned.Load() > 0 {
		t.Error("the client gave up on the server before it woke")
	}

	// Once it's up, joining is quick and says nothing about waking.
	ana := Join(ts.URL, code, Presence{Key: NewKey(), Name: "ana"})
	defer ana.Leave()
	select {
	case u := <-ana.Updates():
		if u.Status == Waking {
			t.Error("a quick join shouldn't say the server is waking")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no news from the room")
	}
}

func TestTaskChangesReachTheRoomQuickly(t *testing.T) {
	ts := httptest.NewServer(NewServer(ServerOptions{}).Handler())
	defer ts.Close()
	anaKey := NewKey()
	ana := Join(ts.URL, code, Presence{Key: anaKey, Name: "ana", Lit: true, Level: 1, Total: 3})
	defer ana.Leave()
	ben := Join(ts.URL, code, Presence{Key: NewKey(), Name: "ben"})
	defer ben.Leave()
	next(t, ben, func(s Snapshot) bool { return len(s.Members) == 2 })

	// Ana ticks off two tasks in quick succession and adds one: ben sees
	// the result well before the next heartbeat.
	start := time.Now()
	for _, done := range []int{1, 2} {
		ana.Send(Presence{Key: anaKey, Name: "ana", Lit: true, Level: 1, Done: done, Total: 3})
	}
	ana.Send(Presence{Key: anaKey, Name: "ana", Lit: true, Level: 1, Done: 2, Total: 4})
	next(t, ben, func(s Snapshot) bool {
		for _, m := range s.Members {
			if m.Name == "ana" && m.Done == 2 && m.Total == 4 {
				return true
			}
		}
		return false
	})
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the change took %v to arrive", took)
	}
}

func TestBurstsOfChangesAreBatched(t *testing.T) {
	var posts atomic.Int32
	srv := NewServer(ServerOptions{})
	inner := srv.Handler()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/presence") {
			posts.Add(1)
		}
		inner.ServeHTTP(w, r)
	}))
	defer ts.Close()
	k := NewKey()
	c := Join(ts.URL, code, Presence{Key: k, Name: "ana"})
	defer c.Leave()
	time.Sleep(300 * time.Millisecond) // the first presence goes out
	before := posts.Load()
	for i := 0; i < 20; i++ { // twenty quick changes
		c.Send(Presence{Key: k, Name: "ana", Total: i + 1})
	}
	time.Sleep(time.Second)
	if sent := posts.Load() - before; sent > 2 {
		t.Fatalf("twenty quick changes made %d requests, want 1 or 2", sent)
	}
}

func TestClocksStayInSync(t *testing.T) {
	old := resyncEvery
	resyncEvery = 150 * time.Millisecond
	defer func() { resyncEvery = old }()
	ts := httptest.NewServer(NewServer(ServerOptions{}).Handler())
	defer ts.Close()

	burning := Join(ts.URL, code, Presence{Key: NewKey(), Name: "ana", Lit: true, ElapsedMS: 60_000, Level: 1})
	defer burning.Leave()
	watcher := Join(ts.URL, code, Presence{Key: NewKey(), Name: "ben"})
	defer watcher.Leave()

	ana := func(s Snapshot) (Member, bool) {
		for _, m := range s.Members {
			if m.Name == "ana" {
				return m, true
			}
		}
		return Member{}, false
	}
	start := time.Now()
	first := next(t, watcher, func(s Snapshot) bool { _, ok := ana(s); return ok })
	m, _ := ana(first)
	// Resyncs keep arriving with nothing changed, each with the clock
	// moved on by about the time that passed.
	later := next(t, watcher, func(s Snapshot) bool {
		m2, ok := ana(s)
		return ok && m2.ElapsedMS > m.ElapsedMS+300
	})
	m2, _ := ana(later)
	gained := time.Duration(m2.ElapsedMS-m.ElapsedMS) * time.Millisecond
	if passed := time.Since(start); gained > passed+200*time.Millisecond {
		t.Errorf("ana's clock gained %v in %v", gained, passed)
	}
	if m2.ElapsedMS < 60_000 {
		t.Errorf("ana's clock went backwards: %d", m2.ElapsedMS)
	}
}
