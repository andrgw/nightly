// Package room lets people study together. Everyone in a room sees each
// other's fires and clocks; tasks stay private, and only their counts are
// shared. A room is just a short code, and a small server relays each
// person's presence to everyone else who knows it.
//
// The protocol is plain HTTP: members POST their presence to
// /rooms/{code}/presence (and /leave when they go), and watch
// /rooms/{code}/events, a stream of server-sent events carrying the whole
// room each time anything changes.
package room

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
)

const (
	// CodeLen is how many characters a room code has.
	CodeLen = 6
	// MaxMembers is how many people fit in one room.
	MaxMembers = 12
	// MaxName is the longest a display name can be, in characters.
	MaxName = 20

	// alphabet leaves out characters that are easy to mix up: 0 and o,
	// 1, i and l.
	alphabet = "23456789abcdefghjkmnpqrstuvwxyz"
)

// Presence is what one person shares with their room.
type Presence struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Lit says whether their fire is burning.
	Lit bool `json:"lit"`
	// ElapsedMS is how long the current fire has burned and TodayMS how
	// long they've studied today, both in milliseconds as of the moment
	// the presence was sent (or, in a Snapshot, as of the snapshot).
	ElapsedMS int64 `json:"elapsed_ms"`
	TodayMS   int64 `json:"today_ms"`
	// Done and Total count this fire's tasks.
	Done  int `json:"done"`
	Total int `json:"total"`
	// Level is how big their fire is, 1 to 6, or 0 when it's out.
	Level int `json:"level"`
}

// Elapsed is ElapsedMS as a Duration.
func (p Presence) Elapsed() time.Duration { return time.Duration(p.ElapsedMS) * time.Millisecond }

// Today is TodayMS as a Duration.
func (p Presence) Today() time.Duration { return time.Duration(p.TodayMS) * time.Millisecond }

// Snapshot is a whole room at one moment.
type Snapshot struct {
	Code    string     `json:"code"`
	Members []Presence `json:"members"`
}

// NewCode makes a random room code.
func NewCode() string {
	out := make([]byte, 0, CodeLen)
	buf := make([]byte, 16)
	for len(out) < CodeLen {
		rand.Read(buf)
		for _, b := range buf {
			// Skip the top few byte values so every letter is equally
			// likely.
			if int(b) < 256-256%len(alphabet) && len(out) < CodeLen {
				out = append(out, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return string(out)
}

// NormalizeCode tidies a code someone typed, dropping spaces and dashes and
// lowercasing it. ok is false if it isn't a valid code.
func NormalizeCode(s string) (code string, ok bool) {
	s = strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(s))
	if len(s) != CodeLen {
		return "", false
	}
	for _, r := range s {
		if !strings.ContainsRune(alphabet, r) {
			return "", false
		}
	}
	return s, true
}

// NewID makes a random member id.
func NewID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// CleanName tidies a display name: control characters become spaces, runs
// of spaces collapse, and it's cut to MaxName characters.
func CleanName(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if r := []rune(s); len(r) > MaxName {
		s = strings.TrimSpace(string(r[:MaxName]))
	}
	return s
}

// tidy makes a presence safe to keep and pass on.
func (p *Presence) tidy() {
	p.Name = CleanName(p.Name)
	if p.Name == "" {
		p.Name = "someone"
	}
	const week = int64(7 * 24 * time.Hour / time.Millisecond)
	p.ElapsedMS = max(0, min(p.ElapsedMS, week))
	p.TodayMS = max(0, min(p.TodayMS, week))
	p.Total = max(0, min(p.Total, 999))
	p.Done = max(0, min(p.Done, p.Total))
	p.Level = max(0, min(p.Level, 9))
	if !p.Lit {
		p.ElapsedMS = 0
		p.Level = 0
	}
}
