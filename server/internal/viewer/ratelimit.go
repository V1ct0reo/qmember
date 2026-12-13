package viewer

import (
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// missLimiter rate-limits slug misses per client address (ADR 0007). A client
// that has used up its misses gets 429 for every slug lookup, hits included,
// until tokens refill, so the limit slows guessing instead of only hiding
// misses. The state is in memory and discardable (ADR 0005).
//
// In M1 the client address is the TCP peer. Behind Caddy (M3) every client
// is 127.0.0.1; the limiter must then key on the proxy's client header.
type missLimiter struct {
	rate  rate.Limit
	burst int

	mu      sync.Mutex
	clients map[string]*clientLimiter
	sweep   time.Time
}

type clientLimiter struct {
	lim  *rate.Limiter
	seen time.Time
}

const maxTrackedClients = 10000

func newMissLimiter(r rate.Limit, burst int) *missLimiter {
	return &missLimiter{rate: r, burst: burst, clients: map[string]*clientLimiter{}}
}

func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (m *missLimiter) get(r *http.Request) *rate.Limiter {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.Sub(m.sweep) > time.Minute || len(m.clients) > maxTrackedClients {
		// Forget clients whose bucket has long been full again.
		full := time.Duration(float64(m.burst)/float64(m.rate)*float64(time.Second)) + time.Minute
		for k, c := range m.clients {
			if now.Sub(c.seen) > full {
				delete(m.clients, k)
			}
		}
		m.sweep = now
	}
	key := clientAddr(r)
	c := m.clients[key]
	if c == nil {
		c = &clientLimiter{lim: rate.NewLimiter(m.rate, m.burst)}
		m.clients[key] = c
	}
	c.seen = now
	return c.lim
}

// over reports whether the client has no misses left, and how long until it
// has one again.
func (m *missLimiter) over(r *http.Request) (time.Duration, bool) {
	lim := m.get(r)
	if tokens := lim.Tokens(); tokens < 1 {
		wait := time.Duration((1 - tokens) / float64(m.rate) * float64(time.Second))
		if wait < time.Second {
			wait = time.Second
		}
		return wait, true
	}
	return 0, false
}

// count records one miss.
func (m *missLimiter) count(r *http.Request) {
	m.get(r).Allow()
}
