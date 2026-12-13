package admin

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// keyedLimiter is a token bucket per client address, for pairing and
// logins. The state is in memory and discardable (ADR 0005).
//
// The client address is the TCP peer: the admin plane is never behind a
// proxy (ADR 0007), so no forwarding header is trusted.
type keyedLimiter struct {
	rate  rate.Limit
	burst int

	mu      sync.Mutex
	clients map[string]*keyedEntry
	sweep   time.Time
}

type keyedEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

const maxLimitedClients = 10000

func newKeyedLimiter(r rate.Limit, burst int) *keyedLimiter {
	return &keyedLimiter{rate: r, burst: burst, clients: map[string]*keyedEntry{}}
}

func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// allow takes one token for the client at now. When none is left it returns
// false and how long until one is.
func (k *keyedLimiter) allow(key string, now time.Time) (time.Duration, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.sweep) > time.Minute || len(k.clients) > maxLimitedClients {
		// Forget clients whose bucket has long been full again.
		full := time.Duration(float64(k.burst)/float64(k.rate)*float64(time.Second)) + time.Minute
		for key, e := range k.clients {
			if now.Sub(e.seen) > full {
				delete(k.clients, key)
			}
		}
		k.sweep = now
	}
	e := k.clients[key]
	if e == nil {
		e = &keyedEntry{lim: rate.NewLimiter(k.rate, k.burst)}
		k.clients[key] = e
	}
	e.seen = now
	if e.lim.AllowN(now, 1) {
		return 0, true
	}
	wait := time.Duration((1 - e.lim.TokensAt(now)) / float64(k.rate) * float64(time.Second))
	return wait, false
}

// retryAfter renders a wait as whole seconds for Retry-After, at least 1.
func retryAfter(d time.Duration) string {
	s := int64(math.Ceil(d.Seconds()))
	if s < 1 {
		s = 1
	}
	return strconv.FormatInt(s, 10)
}
