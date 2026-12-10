package room

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c := NewCode()
		if _, ok := NormalizeCode(c); !ok {
			t.Fatalf("NewCode made an invalid code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 195 {
		t.Errorf("codes repeat too often: %d unique of 200", len(seen))
	}
	if c, ok := NormalizeCode(" K7Q-2XM "); !ok || c != "k7q2xm" {
		t.Errorf("NormalizeCode = %q, %v", c, ok)
	}
	for _, bad := range []string{"", "abc", "k7q2xm9", "k7q2x0", "o00000"} {
		if _, ok := NormalizeCode(bad); ok {
			t.Errorf("NormalizeCode(%q) accepted a bad code", bad)
		}
	}
}

func TestCleanName(t *testing.T) {
	if got := CleanName("  maya\n\t r  "); got != "maya r" {
		t.Errorf("CleanName = %q", got)
	}
	if got := CleanName(strings.Repeat("x", 50)); len([]rune(got)) != MaxName {
		t.Errorf("long name not cut: %q", got)
	}
}

func TestBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"nightly.example.com":   "https://nightly.example.com",
		"localhost:8080":        "http://localhost:8080",
		"http://10.0.0.2:8080/": "http://10.0.0.2:8080",
		" https://x.dev ":       "https://x.dev",
		"":                      "",
	} {
		if got := BaseURL(in); got != want {
			t.Errorf("BaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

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
	srv := NewServer()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	maya := Join(ts.URL, "k7q2xm", Presence{ID: NewID(), Name: "maya", Lit: true, ElapsedMS: 60_000, Level: 2, Done: 1, Total: 3})
	defer maya.Leave()
	leo := Join(ts.URL, "k7q2xm", Presence{ID: NewID(), Name: "leo"})

	snap := next(t, maya, func(s Snapshot) bool { return len(s.Members) == 2 })
	if names(snap) != "leo,maya" {
		t.Fatalf("members = %s", names(snap))
	}
	m := snap.Members[1]
	if !m.Lit || m.ElapsedMS < 60_000 || m.Done != 1 || m.Total != 3 || m.Level != 2 {
		t.Errorf("maya's presence came back as %+v", m)
	}

	// Changes reach the other side.
	leo.Send(Presence{ID: leo.me.ID, Name: "leo", Lit: true, Level: 1})
	next(t, maya, func(s Snapshot) bool { return len(s.Members) == 2 && s.Members[0].Lit })

	// Leaving shows up straight away.
	leo.Leave()
	next(t, maya, func(s Snapshot) bool { return names(s) == "maya" })
}

func TestQuietMembersExpire(t *testing.T) {
	srv := NewServer()
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	h := srv.Handler()

	post := func(p Presence) int {
		body, _ := json.Marshal(p)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rooms/k7q2xm/presence", bytes.NewReader(body)))
		return rec.Code
	}
	if code := post(Presence{ID: "aaaaaaaaaaaaaaaa", Name: "sam", Lit: true, ElapsedMS: 1000}); code != http.StatusNoContent {
		t.Fatalf("presence = %d", code)
	}

	// Snapshots count a burning fire's clock on by server time.
	now = now.Add(10 * time.Second)
	srv.mu.Lock()
	snap := srv.snapshotLocked("k7q2xm", srv.rooms["k7q2xm"])
	srv.mu.Unlock()
	if got := snap.Members[0].ElapsedMS; got != 11_000 {
		t.Errorf("elapsed = %d, want 11000", got)
	}

	now = now.Add(memberTTL)
	srv.Sweep()
	if len(srv.rooms) != 0 {
		t.Errorf("an empty, unwatched room should be dropped")
	}
}

func TestHeartbeatsOnlyBroadcastChanges(t *testing.T) {
	srv := NewServer()
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }
	h := srv.Handler()
	post := func(p Presence) {
		body, _ := json.Marshal(p)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/rooms/k7q2xm/presence", bytes.NewReader(body)))
	}
	me := Presence{ID: "aaaaaaaaaaaaaaaa", Name: "sam", Lit: true, ElapsedMS: 60_000, Level: 1, Total: 2}
	post(me)
	ch := make(chan Snapshot, 1)
	srv.mu.Lock()
	srv.rooms["k7q2xm"].subs[ch] = struct{}{}
	srv.mu.Unlock()

	now = now.Add(15 * time.Second)
	me.ElapsedMS += 15_000
	post(me) // a plain heartbeat
	select {
	case <-ch:
		t.Fatal("a heartbeat that changes nothing shouldn't be broadcast")
	default:
	}

	me.Done = 1
	post(me)
	select {
	case snap := <-ch:
		if snap.Members[0].Done != 1 {
			t.Errorf("broadcast %+v", snap.Members[0])
		}
	default:
		t.Fatal("finishing a task should be broadcast")
	}

	now = now.Add(15 * time.Second)
	me.ElapsedMS = 2_000 // put out and relit between heartbeats
	post(me)
	select {
	case <-ch:
	default:
		t.Fatal("a relit fire should be broadcast")
	}
}

func TestRoomsFillUp(t *testing.T) {
	srv := NewServer()
	h := srv.Handler()
	post := func(id string) int {
		body, _ := json.Marshal(Presence{ID: id, Name: "x"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rooms/k7q2xm/presence", bytes.NewReader(body)))
		return rec.Code
	}
	for i := 0; i < MaxMembers; i++ {
		if code := post(strings.Repeat(string("0123456789abcdef"[i%16]), 8) + "0000000" + string("0123456789abcdef"[i/16])); code != http.StatusNoContent {
			t.Fatalf("member %d: %d", i, code)
		}
	}
	if code := post("ffffffffffffffff"); code != http.StatusConflict {
		t.Fatalf("a full room should refuse newcomers, got %d", code)
	}
}

func TestServerRejectsJunk(t *testing.T) {
	h := NewServer().Handler()
	for _, tc := range []struct {
		path, body string
	}{
		{"/rooms/nope!!/presence", `{"id":"aaaaaaaaaaaaaaaa"}`},
		{"/rooms/k7q2xm/presence", `{"id":"not hex"}`},
		{"/rooms/k7q2xm/presence", `{`},
		{"/rooms/k7q2xm/presence", `{"id":"aaaaaaaaaaaaaaaa","name":"` + strings.Repeat("x", 5000) + `"}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %.40s: got %d, want 400", tc.path, tc.body, rec.Code)
		}
	}
}

func TestClientReportsAFullRoom(t *testing.T) {
	srv := NewServer()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	for i := 0; i < MaxMembers; i++ {
		body, _ := json.Marshal(Presence{ID: NewID(), Name: "x"})
		resp, err := http.Post(ts.URL+"/rooms/k7q2xm/presence", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	c := Join(ts.URL, "k7q2xm", Presence{ID: NewID(), Name: "late"})
	defer c.Leave()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u := <-c.Updates():
			if u.Err != nil && strings.Contains(u.Err.Error(), "full") {
				return
			}
		case <-deadline:
			t.Fatal("expected a room-is-full error")
		}
	}
}
