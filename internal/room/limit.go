package room

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// Each host may make requestBurst requests at once, refilling at
	// requestRate a second. A client sends one heartbeat every 15 seconds,
	// so this only slows down floods, even for a dorm full of friends
	// sharing one public address.
	requestRate  = 8.0
	requestBurst = 40.0
	// streamsPerHost caps how many streams one host can hold open, and
	// maxStreams how many the server holds open in all.
	streamsPerHost = 64
	maxStreams     = 4000
	// blockFactor sets the limits for a whole IPv6 /48 as a multiple of a
	// single host's. Anyone can get a /48 with 65,536 /64s in it, so
	// limits per /64 alone are cheap to get around.
	blockFactor = 4
)

// addr is where a request came from, at two sizes. host is one IPv4
// address or one IPv6 /64, which is what a single home or phone usually
// gets. block is the IPv6 /48 around it, about the most one person can
// easily get; for IPv4 it's the same as host.
type addr struct{ host, block string }

// keys lists the buckets an address counts against: its host, and its
// block when that's different.
func (a addr) keys() []string {
	if a.block == a.host {
		return []string{"h:" + a.host}
	}
	return []string{"h:" + a.host, "b:" + a.block}
}

// scale is how much more a key's limits allow than a single host's.
func scale(key string) float64 {
	if strings.HasPrefix(key, "b:") {
		return blockFactor
	}
	return 1
}

// limiter keeps one host or block from hogging the server: it rate-limits
// requests and caps open streams.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	streams int
}

type bucket struct {
	tokens  float64
	last    time.Time
	streams int
}

func newLimiter() *limiter { return &limiter{buckets: map[string]*bucket{}} }

func (l *limiter) get(key string, now time.Time) *bucket {
	burst := requestBurst * scale(key)
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(burst, b.tokens+now.Sub(b.last).Seconds()*requestRate*scale(key))
	b.last = now
	return b
}

// allow takes one request token for a, from its host and its block.
func (l *limiter) allow(a addr, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	keys := a.keys()
	for _, k := range keys {
		if l.get(k, now).tokens < 1 {
			return false
		}
	}
	for _, k := range keys {
		l.buckets[k].tokens--
	}
	return true
}

// open reserves a stream for a, if there's room.
func (l *limiter) open(a addr, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.streams >= maxStreams {
		return false
	}
	keys := a.keys()
	for _, k := range keys {
		if float64(l.get(k, now).streams) >= streamsPerHost*scale(k) {
			return false
		}
	}
	for _, k := range keys {
		l.buckets[k].streams++
	}
	l.streams++
	return true
}

// close releases a stream that open reserved.
func (l *limiter) close(a addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range a.keys() {
		if b := l.buckets[k]; b != nil && b.streams > 0 {
			b.streams--
		}
	}
	l.streams--
}

// sweep forgets hosts and blocks that have been quiet long enough to have
// full buckets again and hold no streams.
func (l *limiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, b := range l.buckets {
		if b.streams == 0 && now.Sub(b.last) > time.Minute {
			delete(l.buckets, k)
		}
	}
}

// clientAddr is where a request came from.
//
// hops is how many reverse proxies sit in front of the server. Each one
// appends the address it got the request from to X-Forwarded-For, so with
// hops proxies the client is that many entries from the end. Entries
// before that were written by the client and can't be trusted. With no
// proxies, or a chain that's too short or holds something that isn't an
// IP address, the connection's own address is used.
func clientAddr(r *http.Request, hops int) addr {
	if hops > 0 {
		var chain []string
		for _, line := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(line, ",") {
				if part = strings.TrimSpace(part); part != "" {
					chain = append(chain, part)
				}
			}
		}
		if len(chain) >= hops {
			if a, ok := parseAddr(chain[len(chain)-hops]); ok {
				return a
			}
		}
	}
	if a, ok := parseAddr(r.RemoteAddr); ok {
		return a
	}
	return addr{r.RemoteAddr, r.RemoteAddr}
}

// parseAddr reads an IP address, with or without a port, into an addr.
func parseAddr(s string) (addr, bool) {
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	ip, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return addr{}, false
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return addr{ip.String(), ip.String()}, true
	}
	return addr{
		host:  netip.PrefixFrom(ip, 64).Masked().String(),
		block: netip.PrefixFrom(ip, 48).Masked().String(),
	}, true
}
