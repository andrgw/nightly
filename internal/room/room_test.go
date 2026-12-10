package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const code = "k7q2xm4p"

func TestCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c := NewCode()
		if _, ok := NormalizeCode(c); !ok {
			t.Fatalf("NewCode made an invalid code %q", c)
		}
		seen[c] = true
	}
	if len(seen) != 200 {
		t.Errorf("codes repeat: %d unique of 200", len(seen))
	}
	if c, ok := NormalizeCode(" K7Q2-XM4P "); !ok || c != code {
		t.Errorf("NormalizeCode = %q, %v", c, ok)
	}
	for _, bad := range []string{"", "k7q2xm", "k7q2xm4p9", "k7q2xm40", "oooooooo", "../../xx"} {
		if _, ok := NormalizeCode(bad); ok {
			t.Errorf("NormalizeCode(%q) accepted a bad code", bad)
		}
	}
}

func TestKeys(t *testing.T) {
	k := NewKey()
	if !ValidKey(k) || ValidKey("abc") || ValidKey(strings.Repeat("g", 32)) {
		t.Fatal("ValidKey is wrong")
	}
	if id := PublicID(k); len(id) != idLen || id == PublicID(NewKey()) || strings.Contains(k, id) {
		t.Fatalf("PublicID(%q) = %q", k, id)
	}
}

func TestNamesAreCleaned(t *testing.T) {
	if got := CleanName("evil\x1b]52;c;cHduZWQ=\x07 name"); strings.ContainsRune(got, 0x1b) || strings.ContainsRune(got, 0x07) {
		t.Errorf("escape codes survived: %q", got)
	}
	if got := CleanName("\u3164\u3164"); got != "" {
		t.Errorf("a blank-looking name should be empty, got %q", got)
	}
	if got := CleanName(strings.Repeat("x", 50)); len([]rune(got)) != MaxName {
		t.Errorf("long name not cut: %q", got)
	}
}

func TestBaseURLAndCheckServer(t *testing.T) {
	for in, want := range map[string]string{
		"nightly.example.com":   "https://nightly.example.com",
		"localhost:8080":        "http://localhost:8080",
		"127.0.0.1:9000":        "http://127.0.0.1:9000",
		"localhost.example.com": "https://localhost.example.com",
		"127.0.0.1.nip.io":      "https://127.0.0.1.nip.io",
		"http://10.0.0.2:8080/": "http://10.0.0.2:8080",
		" https://x.dev ":       "https://x.dev",
		"":                      "",
	} {
		if got := BaseURL(in); got != want {
			t.Errorf("BaseURL(%q) = %q, want %q", in, got, want)
		}
	}
	for _, good := range []string{"rooms.example.com", "http://localhost:8080", "https://a.b"} {
		if err := CheckServer(good); err != nil {
			t.Errorf("CheckServer(%q) = %v", good, err)
		}
	}
	for _, bad := range []string{"", "file:///etc/passwd", "ftp://x", "https://", "javascript:alert(1)"} {
		if CheckServer(bad) == nil {
			t.Errorf("CheckServer(%q) accepted a bad server", bad)
		}
	}
}

// do sends a request straight to the handler, from addr.
func do(h http.Handler, method, path, addr string, body any, header map[string]string) *httptest.ResponseRecorder {
	var r *http.Request
	if body != nil {
		data, _ := json.Marshal(body)
		r = httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if addr != "" {
		r.RemoteAddr = addr
	}
	for k, v := range header {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func post(h http.Handler, path string, body any) int {
	return do(h, http.MethodPost, path, "", body, nil).Code
}

func key(i int) string { return fmt.Sprintf("%032x", i+1) }

// next waits for an update with a snapshot matching ok.
func next(t *testing.T, c *Client, ok func(Snapshot) bool) Snapshot {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u, open := <-c.Updates():
			if !open {
				t.Fatal("updates closed")
			}
			if u.Snapshot != nil && ok(*u.Snapshot) {
				return *u.Snapshot
			}
		case <-deadline:
			t.Fatal("timed out waiting for the room")
		}
	}
}

func names(s Snapshot) string {
	var n []string
	for _, m := range s.Members {
		n = append(n, m.Name)
	}
	return strings.Join(n, ",")
}

func TestTwoPeopleSeeEachOther(t *testing.T) {
	ts := httptest.NewServer(NewServer(ServerOptions{}).Handler())
	defer ts.Close()

	mayaKey := NewKey()
	maya := Join(ts.URL, code, Presence{Key: mayaKey, Name: "maya", Lit: true, ElapsedMS: 60_000, Level: 2, Done: 1, Total: 3})
	defer maya.Leave()
	leoKey := NewKey()
	leo := Join(ts.URL, code, Presence{Key: leoKey, Name: "leo"})

	snap := next(t, maya, func(s Snapshot) bool { return len(s.Members) == 2 })
	if names(snap) != "leo,maya" {
		t.Fatalf("members = %s", names(snap))
	}
	m := snap.Members[1]
	if !m.Lit || m.ElapsedMS < 60_000 || m.Done != 1 || m.Total != 3 || m.Level != 2 || m.ID != PublicID(mayaKey) {
		t.Errorf("maya came back as %+v", m)
	}

	leo.Send(Presence{Key: leoKey, Name: "leo", Lit: true, Level: 1})
	next(t, maya, func(s Snapshot) bool { return len(s.Members) == 2 && s.Members[0].Lit })

	leo.Leave()
	next(t, maya, func(s Snapshot) bool { return names(s) == "maya" })
}

func TestSnapshotsNeverCarryKeys(t *testing.T) {
	srv := NewServer(ServerOptions{})
	k := key(0)
	post(srv.Handler(), "/rooms/"+code+"/presence", Presence{Key: k, Name: "sam"})
	srv.mu.Lock()
	data, _ := json.Marshal(srv.snapshotLocked(code, srv.rooms[code]))
	srv.mu.Unlock()
	if strings.Contains(string(data), k) || strings.Contains(string(data), `"key"`) {
		t.Fatalf("a snapshot leaked a key: %s", data)
	}
}

func TestNobodyCanActForSomeoneElse(t *testing.T) {
	srv := NewServer(ServerOptions{})
	h := srv.Handler()
	victim := key(0)
	post(h, "/rooms/"+code+"/presence", Presence{Key: victim, Name: "maya"})

	// Everyone in the room sees maya's public id. It isn't her key, so it
	// can't make her leave, post as her, or watch as her.
	id := PublicID(victim)
	if c := post(h, "/rooms/"+code+"/leave", map[string]string{"key": id}); c != http.StatusBadRequest {
		t.Errorf("leaving with a public id: %d", c)
	}
	if c := do(h, http.MethodGet, "/rooms/"+code+"/events", "", nil, map[string]string{keyHeader: id + id}).Code; c != http.StatusForbidden {
		t.Errorf("watching with a made-up key: %d", c)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if m := srv.rooms[code].members[id]; m == nil || m.m.Name != "maya" {
		t.Fatalf("maya was impersonated or removed: %+v", m)
	}
}

func TestOnlyMembersCanWatch(t *testing.T) {
	srv := NewServer(ServerOptions{})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	get := func(k string) int {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/rooms/"+code+"/events", nil)
		if k != "" {
			req.Header.Set(keyHeader, k)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := get(""); c != http.StatusUnauthorized {
		t.Errorf("no key: %d", c)
	}
	if c := get(key(0)); c != http.StatusForbidden || len(srv.rooms) != 0 {
		t.Errorf("a stranger watching an empty room: %d, %d rooms", c, len(srv.rooms))
	}
}

func TestStreamsEndWhenTheMemberLeaves(t *testing.T) {
	srv := NewServer(ServerOptions{})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	k := key(0)
	data, _ := json.Marshal(Presence{Key: k, Name: "sam"})
	resp, err := http.Post(ts.URL+"/rooms/"+code+"/presence", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/rooms/"+code+"/events", nil)
	req.Header.Set(keyHeader, k)
	stream, err := http.DefaultClient.Do(req)
	if err != nil || stream.StatusCode != http.StatusOK {
		t.Fatalf("watch: %v %v", err, stream.Status)
	}
	ended := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := stream.Body.Read(buf); err != nil {
				close(ended)
				return
			}
		}
	}()
	leave, _ := json.Marshal(map[string]string{"key": k})
	resp, err = http.Post(ts.URL+"/rooms/"+code+"/leave", "application/json", bytes.NewReader(leave))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream should end when its member leaves")
	}
	if len(srv.rooms) != 0 {
		t.Error("an empty room should be dropped")
	}
}

func TestQuietMembersExpire(t *testing.T) {
	srv := NewServer(ServerOptions{})
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	if c := post(srv.Handler(), "/rooms/"+code+"/presence", Presence{Key: key(0), Name: "sam", Lit: true, ElapsedMS: 1000}); c != http.StatusNoContent {
		t.Fatalf("presence = %d", c)
	}
	now = now.Add(10 * time.Second)
	srv.mu.Lock()
	snap := srv.snapshotLocked(code, srv.rooms[code])
	srv.mu.Unlock()
	if got := snap.Members[0].ElapsedMS; got != 11_000 {
		t.Errorf("elapsed = %d, want 11000", got)
	}
	now = now.Add(memberTTL)
	srv.Sweep()
	if len(srv.rooms) != 0 || len(srv.ipMembers) != 0 {
		t.Errorf("rooms %d, counted addresses %d after everyone went quiet", len(srv.rooms), len(srv.ipMembers))
	}
}

func TestHeartbeatsOnlyBroadcastChanges(t *testing.T) {
	srv := NewServer(ServerOptions{})
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	h := srv.Handler()
	me := Presence{Key: key(0), Name: "sam", Lit: true, ElapsedMS: 60_000, Level: 1, Total: 2}
	post(h, "/rooms/"+code+"/presence", me)
	wt := &watcher{ch: make(chan Snapshot, 1), done: make(chan struct{})}
	srv.mu.Lock()
	srv.rooms[code].members[PublicID(me.Key)].watch = wt
	srv.mu.Unlock()
	broadcast := func() bool {
		select {
		case <-wt.ch:
			return true
		default:
			return false
		}
	}

	now = now.Add(15 * time.Second)
	me.ElapsedMS += 15_000
	post(h, "/rooms/"+code+"/presence", me)
	if broadcast() {
		t.Error("a heartbeat that changes nothing shouldn't be broadcast")
	}
	me.Done = 1
	post(h, "/rooms/"+code+"/presence", me)
	if !broadcast() {
		t.Error("finishing a task should be broadcast")
	}
	now = now.Add(15 * time.Second)
	me.ElapsedMS = 2_000
	post(h, "/rooms/"+code+"/presence", me)
	if !broadcast() {
		t.Error("a relit fire should be broadcast")
	}
}

func TestRoomsFillUp(t *testing.T) {
	h := NewServer(ServerOptions{}).Handler()
	for i := 0; i < MaxMembers; i++ {
		if c := post(h, "/rooms/"+code+"/presence", Presence{Key: key(i), Name: "x"}); c != http.StatusNoContent {
			t.Fatalf("member %d: %d", i, c)
		}
	}
	if c := post(h, "/rooms/"+code+"/presence", Presence{Key: key(99), Name: "x"}); c != http.StatusConflict {
		t.Fatalf("a full room should refuse newcomers, got %d", c)
	}
}

func TestOneAddressCantFillTheServer(t *testing.T) {
	srv := NewServer(ServerOptions{})
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	h := srv.Handler()
	refused := 0
	for i := 0; i < membersPerIP+5; i++ {
		now = now.Add(time.Second) // stay inside the rate limit
		room := []byte("zzzzzzzz")
		for j, n := len(room)-1, i; n > 0; j, n = j-1, n/len(alphabet) {
			room[j] = alphabet[n%len(alphabet)]
		}
		if do(h, http.MethodPost, "/rooms/"+string(room)+"/presence", "198.51.100.7:4000", Presence{Key: key(i), Name: "x"}, nil).Code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused != 5 {
		t.Fatalf("one address joined %d rooms, want at most %d", membersPerIP+5-refused, membersPerIP)
	}
	if c := do(h, http.MethodPost, "/rooms/"+code+"/presence", "203.0.113.9:4000", Presence{Key: key(500), Name: "x"}, nil).Code; c != http.StatusNoContent {
		t.Fatalf("another address should still get in: %d", c)
	}
}

func TestServerRejectsJunk(t *testing.T) {
	h := NewServer(ServerOptions{}).Handler()
	for _, tc := range []struct {
		path, ctype, body string
		want              int
	}{
		{"/rooms/nope!!!!/presence", "application/json", `{"key":"` + key(0) + `"}`, http.StatusBadRequest},
		{"/rooms/" + code + "/presence", "application/json", `{"key":"not hex"}`, http.StatusBadRequest},
		{"/rooms/" + code + "/presence", "application/json", `{`, http.StatusBadRequest},
		{"/rooms/" + code + "/presence", "application/json", `{"key":"` + key(0) + `","name":"` + strings.Repeat("x", 5000) + `"}`, http.StatusBadRequest},
		{"/rooms/" + code + "/presence", "text/plain", `{"key":"` + key(0) + `"}`, http.StatusUnsupportedMediaType},
		{"/rooms/" + code + "/leave", "application/json", `{"key":"short"}`, http.StatusBadRequest},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.ctype)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%s %s %.30s: got %d, want %d", tc.path, tc.ctype, tc.body, rec.Code, tc.want)
		}
	}
}

func TestFloodsAreSlowedDown(t *testing.T) {
	h := NewServer(ServerOptions{}).Handler()
	limited := false
	for i := 0; i < int(requestBurst)+5; i++ {
		if post(h, "/rooms/"+code+"/presence", Presence{Key: key(0), Name: "x"}) == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Fatal("a burst of requests from one address should be rate limited")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.9:5555"
	r.Header.Add("X-Forwarded-For", "6.6.6.6, 1.2.3.4")
	r.Header.Add("X-Forwarded-For", "172.16.0.5")
	for hops, want := range map[int]string{0: "10.0.0.9", 1: "172.16.0.5", 2: "1.2.3.4", 9: "10.0.0.9"} {
		if got := clientIP(r, hops); got != want {
			t.Errorf("hops %d: got %s, want %s", hops, got, want)
		}
	}
	r6 := httptest.NewRequest(http.MethodGet, "/", nil)
	r6.RemoteAddr = "[2001:db8:1:2:aaaa::1]:443"
	other := httptest.NewRequest(http.MethodGet, "/", nil)
	other.RemoteAddr = "[2001:db8:1:2:bbbb::9]:443"
	if clientIP(r6, 0) != clientIP(other, 0) {
		t.Error("addresses in one IPv6 /64 should count as one")
	}
}

func TestStreamsPerAddressAreCapped(t *testing.T) {
	l := newLimiter()
	now := time.Now()
	for i := 0; i < streamsPerIP; i++ {
		if !l.open("1.2.3.4", now) {
			t.Fatalf("stream %d refused", i)
		}
	}
	if l.open("1.2.3.4", now) {
		t.Fatal("one address shouldn't hold more than streamsPerIP streams")
	}
	if !l.open("5.6.7.8", now) {
		t.Fatal("another address should still get a stream")
	}
	l.close("1.2.3.4")
	if !l.open("1.2.3.4", now) {
		t.Fatal("closing a stream should free its slot")
	}
}

// hostile serves a stream with the given body and accepts any post.
func hostile(body func(w http.ResponseWriter)) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		body(w)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
}

func TestClientsDistrustHostileServers(t *testing.T) {
	var members []string
	for i := 0; i < 50; i++ {
		members = append(members, fmt.Sprintf(`{"id":"%016x","name":"x\u001b[31m%d","elapsed_ms":-5,"done":9,"total":3,"level":99,"lit":true}`, i, i))
	}
	members = append(members, `{"id":"not-an-id","name":"bad"}`)
	ts := hostile(func(w http.ResponseWriter) {
		fmt.Fprintf(w, "data: {\"code\":%q,\"members\":[%s]}\n\n", code, strings.Join(members, ","))
	})
	defer ts.Close()

	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "me"})
	defer c.Leave()
	snap := next(t, c, func(Snapshot) bool { return true })
	if len(snap.Members) != MaxMembers {
		t.Errorf("kept %d members, want at most %d", len(snap.Members), MaxMembers)
	}
	for _, m := range snap.Members {
		if strings.ContainsRune(m.Name, 0x1b) || m.ElapsedMS < 0 || m.Done > m.Total || m.Level > 9 {
			t.Errorf("untidy member from a hostile server: %+v", m)
		}
	}
}

func TestClientsDropOversizedEvents(t *testing.T) {
	ts := hostile(func(w http.ResponseWriter) {
		line := "data: " + strings.Repeat("x", 1000) + "\n"
		for i := 0; i < 200; i++ { // 200 KB that never ends the event
			fmt.Fprint(w, line)
		}
	})
	defer ts.Close()
	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "me"})
	defer c.Leave()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u := <-c.Updates():
			if u.Snapshot != nil {
				t.Fatal("an oversized event shouldn't become a snapshot")
			}
			if u.Err != nil && strings.Contains(u.Err.Error(), "too much") {
				return
			}
		case <-deadline:
			t.Fatal("expected the client to drop the oversized stream")
		}
	}
}

func TestClientsDontFollowRedirects(t *testing.T) {
	var leaked atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(true)
	}))
	defer elsewhere.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redirecting.Close()
	c := Join(redirecting.URL, code, Presence{Key: NewKey(), Name: "me"})
	time.Sleep(500 * time.Millisecond)
	c.Leave()
	if leaked.Load() {
		t.Fatal("a redirect carried the presence, and its key, to another host")
	}
}

func TestClientReportsAFullRoom(t *testing.T) {
	ts := httptest.NewServer(NewServer(ServerOptions{}).Handler())
	defer ts.Close()
	for i := 0; i < MaxMembers; i++ {
		data, _ := json.Marshal(Presence{Key: key(i), Name: "x"})
		resp, err := http.Post(ts.URL+"/rooms/"+code+"/presence", "application/json", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	c := Join(ts.URL, code, Presence{Key: NewKey(), Name: "late"})
	defer c.Leave()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u := <-c.Updates():
			if u.Snapshot != nil {
				t.Fatal("someone turned away from a full room shouldn't see it")
			}
			if errors.Is(u.Err, ErrFull) {
				return
			}
		case <-deadline:
			t.Fatal("expected ErrFull")
		}
	}
}
