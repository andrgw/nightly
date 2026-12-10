package room

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Status is how a client's connection to its room is doing.
type Status int

const (
	Connecting Status = iota
	Live
	Offline
)

// Update is news from the room.
type Update struct {
	Status Status
	// Snapshot is the room as of At, or nil if only the status changed.
	Snapshot *Snapshot
	// At is when the update arrived, by the local clock. Burning fires'
	// clocks count on from here.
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
	// gives up on it and reconnects. The server pings more often.
	stallAfter = 50 * time.Second
)

// Client keeps one person in a room: it watches the room's stream and sends
// their presence whenever it changes, plus a heartbeat. It reconnects on its
// own after network trouble. Updates arrive on Updates until Leave.
type Client struct {
	base, code string
	posts      *http.Client
	stream     *http.Client
	updates    chan Update
	poke       chan struct{}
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
	c := &Client{
		base:    BaseURL(server),
		code:    code,
		posts:   &http.Client{Timeout: 10 * time.Second},
		stream:  &http.Client{},
		updates: make(chan Update, 8),
		poke:    make(chan struct{}, 1),
		ctx:     ctx,
		cancel:  cancel,
		me:      me,
		meAt:    time.Now(),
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

// BaseURL turns what someone typed for a server into a URL: a bare host
// gets https, or http when it's this machine.
func BaseURL(server string) string {
	s := strings.TrimRight(strings.TrimSpace(server), "/")
	if s == "" || strings.Contains(s, "://") {
		return s
	}
	if strings.HasPrefix(s, "localhost") || strings.HasPrefix(s, "127.0.0.1") || strings.HasPrefix(s, "[::1]") {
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
	c.mu.Lock()
	id := c.me.ID
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"id": id})
	c.post(ctx, "leave", body)
}

func (c *Client) emit(u Update) {
	u.At = time.Now()
	select {
	case c.updates <- u:
	case <-c.ctx.Done():
	}
}

// share sends the presence now, whenever it changes, and on every
// heartbeat.
func (c *Client) share() {
	defer c.wg.Done()
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	for {
		c.mu.Lock()
		p, at := c.me, c.meAt
		c.mu.Unlock()
		if p.Lit {
			since := time.Since(at).Milliseconds()
			p.ElapsedMS += since
			p.TodayMS += since
		}
		body, _ := json.Marshal(p)
		if err := c.post(c.ctx, "presence", body); err != nil && c.ctx.Err() == nil {
			var refused refusal
			if errors.As(err, &refused) {
				c.emit(Update{Status: Offline, Err: err})
			}
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.poke:
		case <-t.C:
		}
	}
}

// refusal is the server turning a request away, as opposed to the network
// failing.
type refusal struct{ msg string }

func (r refusal) Error() string { return r.msg }

func (c *Client) post(ctx context.Context, what string, body []byte) error {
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
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return refusal{strings.TrimSpace(string(msg))}
	}
	return nil
}

// watch follows the room's stream, reconnecting with a growing pause when
// it drops.
func (c *Client) watch() {
	defer c.wg.Done()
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
	resp, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the server said %s", resp.Status)
	}

	// Give up on a stream that goes quiet for too long.
	stall := time.AfterFunc(stallAfter, cancel)
	defer stall.Stop()

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var data strings.Builder
	for sc.Scan() {
		stall.Reset(stallAfter)
		line := sc.Text()
		switch {
		case line == "" && data.Len() > 0:
			var snap Snapshot
			if err := json.Unmarshal([]byte(data.String()), &snap); err == nil {
				c.emit(Update{Status: Live, Snapshot: &snap})
			}
			data.Reset()
		case strings.HasPrefix(line, "data:"):
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("the connection closed")
}
