// Package room lets people study together. Everyone in a room sees each
// other's fires and clocks; tasks stay private, and only their counts are
// shared. A room is just a short code, and a small server relays each
// person's presence to everyone else who knows it.
//
// The protocol is plain HTTP. Members POST their presence to
// /rooms/{code}/presence (and /leave when they go), and watch
// /rooms/{code}/events, a stream of server-sent events carrying the whole
// room each time anything changes.
//
// Each member proves who they are with a secret key that only they and the
// server know. Rooms only ever see a one-way hash of it, so nobody can post
// as someone else or make them leave.
package room

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/andrgw/nightly/internal/text"
)

const (
	// CodeLen is how many characters a room code has: about 2^40 codes,
	// too many to stumble on someone's room by guessing.
	CodeLen = 8
	// MaxMembers is how many people fit in one room.
	MaxMembers = 12
	// MaxName is the longest a display name can be, in characters.
	MaxName = 20

	// alphabet leaves out characters that are easy to mix up: 0 and o,
	// 1, i and l.
	alphabet = "23456789abcdefghjkmnpqrstuvwxyz"

	keyLen = 32 // hex characters in a member key: 128 random bits
	idLen  = 16 // hex characters in a public member id
	week   = int64(7 * 24 * time.Hour / time.Millisecond)
)

// Presence is what one person sends about themselves.
type Presence struct {
	// Key is the member's secret. It is never shared with the room.
	Key  string `json:"key"`
	Name string `json:"name"`
	// Lit says whether their fire is burning.
	Lit bool `json:"lit"`
	// ElapsedMS is how long the current fire has burned, in milliseconds,
	// as of sending.
	ElapsedMS int64 `json:"elapsed_ms"`
	// Done and Total count this fire's tasks.
	Done  int `json:"done"`
	Total int `json:"total"`
	// Level is how big their fire is, 1 to 6, or 0 when it's out.
	Level int `json:"level"`
}

// Member is one person as their room sees them.
type Member struct {
	// ID is public: a hash of the member's key.
	ID        string `json:"id"`
	Name      string `json:"name"`
	Lit       bool   `json:"lit"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	Level     int    `json:"level"`
}

// Elapsed is ElapsedMS as a Duration.
func (m Member) Elapsed() time.Duration { return time.Duration(m.ElapsedMS) * time.Millisecond }

// Snapshot is a whole room at one moment. Clocks are as of the moment it
// was sent.
type Snapshot struct {
	Code    string   `json:"code"`
	Members []Member `json:"members"`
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

// NewKey makes a random member key.
func NewKey() string {
	b := make([]byte, keyLen/2)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidKey reports whether key looks like one NewKey made.
func ValidKey(key string) bool { return len(key) == keyLen && isHex(key) }

// RoomKey derives the key to use in one room on one server from a master
// key that never leaves the machine. A server only ever sees keys for
// itself, so pointing nightly at a different server can't hand that server
// a key that works on the real one, and the same person has unrelated ids
// in different rooms.
func RoomKey(master, server, code string) string {
	mac := hmac.New(sha256.New, []byte(master))
	mac.Write([]byte(BaseURL(server) + "\n" + code))
	return hex.EncodeToString(mac.Sum(nil))[:keyLen]
}

// PublicID is the id a room knows a member by: a one-way hash of their key.
func PublicID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:idLen]
}

func isHex(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// CleanName makes a display name safe to show: no terminal escape codes,
// invisible or blank characters, or right-to-left tricks, and at most
// MaxName characters and MaxName columns wide. A name with nothing visible
// in it comes back empty.
func CleanName(s string) string { return text.Fit(text.Clean(s, MaxName), MaxName) }

// member turns a presence into how the room sees it, with every field
// tidied.
func (p Presence) member() Member {
	m := Member{
		ID:        PublicID(p.Key),
		Name:      p.Name,
		Lit:       p.Lit,
		ElapsedMS: p.ElapsedMS,
		Done:      p.Done,
		Total:     p.Total,
		Level:     p.Level,
	}
	m.tidy()
	return m
}

// tidy keeps every field in range and the name safe to show. Clients call
// it on what a server sends too, since a server can't be trusted to.
func (m *Member) tidy() {
	m.Name = CleanName(m.Name)
	if m.Name == "" {
		m.Name = "someone"
	}
	m.ElapsedMS = max(0, min(m.ElapsedMS, week))
	m.Total = max(0, min(m.Total, 999))
	m.Done = max(0, min(m.Done, m.Total))
	m.Level = max(0, min(m.Level, 9))
	if !m.Lit {
		m.ElapsedMS = 0
		m.Level = 0
	}
}

// tidy makes a snapshot from a server safe to use: at most MaxMembers
// members, each with a well-formed id and tidy fields.
func (s *Snapshot) tidy() {
	var ok []Member
	for _, m := range s.Members {
		if len(ok) == MaxMembers {
			break
		}
		if len(m.ID) == idLen && isHex(m.ID) {
			m.tidy()
			ok = append(ok, m)
		}
	}
	s.Members = ok
}
