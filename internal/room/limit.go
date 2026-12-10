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
	// Each address may make requestBurst requests at once, refilling at
	// requestRate a second. A client sends one heartbeat every 15 seconds,
	// so this only slows down floods, even for a dorm full of friends
	// sharing one public address.
	requestRate  = 8.0
	requestBurst = 40.0
	// streamsPerIP caps how many streams one address can hold open at a
	// time, and maxStreams how many the server holds open in all.
	streamsPerIP = 64
	maxStreams   = 4000
)

// limiter keeps one address from hogging the server: it rate-limits
// requests and caps open streams, per address and overall.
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

func (l *limiter) get(ip string, now time.Time) *bucket {
	b := l.buckets[ip]
	if b == nil {
		b = &bucket{tokens: requestBurst, last: now}
		l.buckets[ip] = b
	}
	b.tokens = min(requestBurst, b.tokens+now.Sub(b.last).Seconds()*requestRate)
	b.last = now
	return b
}

// allow takes one request token for ip.
func (l *limiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.get(ip, now)
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// open reserves a stream for ip, if there's room.
func (l *limiter) open(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.get(ip, now)
	if b.streams >= streamsPerIP || l.streams >= maxStreams {
		return false
	}
	b.streams++
	l.streams++
	return true
}

// close releases a stream that open reserved.
func (l *limiter) close(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.buckets[ip]; b != nil && b.streams > 0 {
		b.streams--
		l.streams--
	}
}

// sweep forgets addresses that have been quiet long enough to have a full
// bucket again and hold no streams.
func (l *limiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ip, b := range l.buckets {
		if b.streams == 0 && now.Sub(b.last) > time.Minute {
			delete(l.buckets, ip)
		}
	}
}

// clientIP is the address a request came from, normalized so each IPv4
// address and each IPv6 /64 network counts once.
//
// hops is how many reverse proxies sit in front of the server. Each one
// appends the address it got the request from to X-Forwarded-For, so with
// hops proxies the client is that many entries from the end. Entries
// before that were written by the client and can't be trusted. With no
// proxies, X-Forwarded-For is ignored altogether.
func clientIP(r *http.Request, hops int) string {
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
			return normalizeIP(chain[len(chain)-hops])
		}
	}
	return normalizeIP(r.RemoteAddr)
}

// normalizeIP drops any port and folds an IPv6 address into its /64, the
// block one home or phone usually gets.
func normalizeIP(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	ip, err := netip.ParseAddr(strings.Trim(addr, "[]"))
	if err != nil {
		return addr
	}
	ip = ip.Unmap()
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}
