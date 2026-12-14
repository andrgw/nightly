package room

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/andrgw/nightly/internal/text"
)

// Status is how a client's connection to its room is doing.
type Status int

const (
	Connecting Status = iota
	Live
	Offline
	// Waking means the server is slow to let the client in, most likely
	// because it was asleep: free hosting plans stop idle servers and start
	// them again on the next request, which can take a minute.
	Waking
)

// Update is news from the room.
type Update struct {
	Status Status
	// Snapshot is the room as of At, or nil if only the status changed.
	// It has been tidied, so it's safe to show whatever the server sent.
	Snapshot *Snapshot
	// At is when the update arrived, by the wall clock, which keeps
	// running while a computer sleeps. Burning fires' clocks count on from
	// here.
	At time.Time
	// Err says why the connection is down, or why the server turned the
	// client away (a full room, say).
	Err error
}

const (
	// heartbeat is how often a client re-sends its presence so the
	// server knows it's still here.
	heartbeat = 15 * time.Second
	// stallAfter is how long a stream may go silent before the client
	// gives up on it and reconnects. The server resyncs more often.
	stallAfter = 50 * time.Second
	// maxEvent caps one streamed update. A whole room is a few kilobytes;
	// anything bigger is a broken or hostile server.
	maxEvent = 64 << 10
	// settle is how long a change waits for others to join it before
	// it's sent, so adding a handful of tasks makes one request, not one
	// each.
	settle = 250 * time.Millisecond
)

// Timings, as variables so tests can shorten them.
var (
	// postTimeout limits each presence update and goodbye.
	postTimeout = 10 * time.Second
	// wakeAfter is how long joining may take before the client reports the
	// server as Waking, and wakeTimeout how long it may take in all.
	wakeAfter   = 3 * time.Second
	wakeTimeout = 90 * time.Second
)

// ErrFull means the room already has MaxMembers people in it.
var ErrFull = errors.New("that room is full")

// Client keeps one person in a room: it watches the room's stream and sends
// their presence whenever it changes, plus a heartbeat. It reconnects on its
// own after network trouble. Updates arrive on Updates until Leave.
type Client struct {
	base, code string
	posts      *http.Client
	stream     *http.Client
	updates    chan Update
	poke       chan struct{}
	shared     chan struct{} // closed once the first presence has been sent
	shareDone  chan struct{} // closed when share has stopped
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup

	mu   sync.Mutex
	me   Presence
	meAt time.Time // when me was measured, to keep its clocks current
}

// Join connects to the room code on server, sharing me.
func Join(server, code string, me Presence) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	// Streams stay open for as long as the room does, so they get no
	// overall timeout, only limits on connecting and on the first reply.
	streaming := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	// Never follow redirects: one could carry the key to another host.
	noRedirects := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &Client{
		base:      BaseURL(server),
		code:      code,
		posts:     &http.Client{CheckRedirect: noRedirects}, // each post sets its own deadline
		stream:    &http.Client{Transport: streaming, CheckRedirect: noRedirects},
		updates:   make(chan Update, 8),
		poke:      make(chan struct{}, 1),
		shared:    make(chan struct{}),
		shareDone: make(chan struct{}),
		ctx:       ctx,
		cancel:    cancel,
		me:        me,
		meAt:      time.Now(),
	}
	c.wg.Add(2)
	go c.watch()
	go c.share()
	go func() {
		c.wg.Wait()
		close(c.updates)
	}()
	return c
}

// CheckServer reports whether server can be used as a room server: an http
// or https URL with a host, or a bare host name.
func CheckServer(server string) error {
	s := strings.TrimSpace(server)
	if !strings.Contains(s, "://") {
		s = BaseURL(s)
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%q isn't a server address; try something like rooms.example.com", server)
	}
	return nil
}

// BaseURL turns what someone typed for a server into a URL: a bare host
// gets https, or plain http only when it's this machine.
func BaseURL(server string) string {
	s := strings.TrimRight(strings.TrimSpace(server), "/")
	if s == "" || strings.Contains(s, "://") {
		return s
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return "http://" + s
	}
	return "https://" + s
}

// Code is the room's code.
func (c *Client) Code() string { return c.code }

// Updates delivers news from the room. It is closed after Leave.
func (c *Client) Updates() <-chan Update { return c.updates }

// Send shares a new presence. Its clocks are taken as of now and kept
// current until the next Send.
func (c *Client) Send(p Presence) {
	c.mu.Lock()
	c.me, c.meAt = p, time.Now()
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// Leave says goodbye to the room, waiting briefly for the server to hear
// it, and stops the client.
func (c *Client) Leave() {
	c.cancel()
	// Let any heartbeat already on its way finish first, so it can't
	// arrive after the goodbye and put us back in the room.
	select {
	case <-c.shareDone:
	case <-time.After(2 * time.Second):
	}
	c.mu.Lock()
	key := c.me.Key
	c.mu.Unlock()
	body, _ := json.Marshal(map[string]string{"key": key})
	c.post(context.Background(), 1500*time.Millisecond, "leave", body)
}

func (c *Client) emit(u Update) {
	u.At = time.Now().Round(0) // wall clock only; see Update.At
	select {
	case c.updates <- u:
	case <-c.ctx.Done():
	}
}

// share sends the presence now, whenever it changes, and on every
// heartbeat.
func (c *Client) share() {
	defer c.wg.Done()
	defer close(c.shareDone)
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	first := true
	for {
		c.mu.Lock()
		p, at := c.me, c.meAt
		c.mu.Unlock()
		if p.Lit {
			p.ElapsedMS += time.Since(at).Milliseconds()
		}
		body, _ := json.Marshal(p)
		var err error
		if first {
			err = c.arrive(body)
		} else {
			err = c.post(c.ctx, postTimeout, "presence", body)
		}
		if err != nil && c.ctx.Err() == nil {
			var refused *Refusal
			if errors.Is(err, ErrFull) || errors.As(err, &refused) {
				c.emit(Update{Status: Offline, Err: err})
			}
		}
		if first {
			first = false
			close(c.shared) // the room exists now, so watching can start
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.poke:
			// Let a burst of changes settle into one update.
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(settle):
			}
			select {
			case <-c.poke:
			default:
			}
		case <-t.C:
		}
	}
}

// arrive sends the first presence, which makes the room if it's new. A
// server that was asleep can take a minute to answer, so this gets longer
// than later updates, and says the server is waking once it's been slow.
func (c *Client) arrive(body []byte) error {
	done := make(chan error, 1)
	go func() { done <- c.post(c.ctx, wakeTimeout, "presence", body) }()
	select {
	case err := <-done:
		return err
	case <-time.After(wakeAfter):
		c.emit(Update{Status: Waking})
		return <-done
	}
}

// Refusal is the server turning a request away, as opposed to the network
// failing. Its message comes from the server, cleaned so it's safe to show.
type Refusal struct{ Msg string }

func (r *Refusal) Error() string { return r.Msg }

// post sends body to the room's what endpoint, giving up after limit.
func (c *Client) post(ctx context.Context, limit time.Duration, what string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/rooms/"+c.code+"/"+what, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.posts.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusConflict:
		return ErrFull
	case resp.StatusCode >= 300:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		if clean := text.Clean(string(msg), 60); clean != "" {
			return &Refusal{clean}
		}
		return &Refusal{fmt.Sprintf("the server said %d", resp.StatusCode)}
	}
	return nil
}

// watch follows the room's stream, reconnecting with a growing pause when
// it drops.
func (c *Client) watch() {
	defer c.wg.Done()
	select {
	case <-c.shared:
	case <-c.ctx.Done():
		return
	}
	wait := time.Second
	for c.ctx.Err() == nil {
		c.emit(Update{Status: Connecting})
		start := time.Now()
		err := c.follow()
		if c.ctx.Err() != nil {
			return
		}
		c.emit(Update{Status: Offline, Err: err})
		if time.Since(start) > time.Minute {
			wait = time.Second // it was fine for a while; retry quickly
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 15*time.Second)
	}
}

// follow reads one connection to the stream until it ends.
func (c *Client) follow() error {
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/rooms/"+c.code+"/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	c.mu.Lock()
	req.Header.Set(keyHeader, c.me.Key)
	c.mu.Unlock()
	resp, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden {
			// We aren't in the room (yet, or any more): send presence now
			// rather than waiting for the next heartbeat.
			select {
			case c.poke <- struct{}{}:
			default:
			}
		}
		return fmt.Errorf("the server said %d", resp.StatusCode)
	}

	// Give up on a stream that goes quiet for too long.
	stall := time.AfterFunc(stallAfter, cancel)
	defer stall.Stop()

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 4<<10), maxEvent+64)
	var data strings.Builder
	for sc.Scan() {
		stall.Reset(stallAfter)
		line := sc.Text()
		switch {
		case line == "" && data.Len() > 0:
			var snap Snapshot
			if err := json.Unmarshal([]byte(data.String()), &snap); err == nil {
				snap.tidy() // never trust what a server sends
				c.emit(Update{Status: Live, Snapshot: &snap})
			}
			data.Reset()
		case strings.HasPrefix(line, "data:"):
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			if data.Len() > maxEvent {
				return errors.New("the server sent too much")
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("the connection closed")
}
