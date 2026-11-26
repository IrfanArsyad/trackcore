package httpx

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
)

// RoutePattern returns the matched chi route pattern (low-cardinality label).
func RoutePattern(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil {
		if p := rc.RoutePattern(); p != "" {
			return p
		}
	}
	return "unmatched"
}

// KeyedLimiter is a bounded map of token buckets keyed by an arbitrary
// string (client IP, token hash, device identifier). Idle entries expire.
type KeyedLimiter struct {
	mu      sync.Mutex
	rps     rate.Limit
	burst   int
	ttl     time.Duration
	max     int
	entries map[string]*limEntry
	lastGC  time.Time
}

type limEntry struct {
	l    *rate.Limiter
	seen time.Time
}

// NewKeyedLimiter allows rps events per second with the given burst. At most
// max keys are tracked; beyond that the oldest idle keys are evicted.
func NewKeyedLimiter(rps float64, burst, max int, ttl time.Duration) *KeyedLimiter {
	if burst < 1 {
		burst = 1
	}
	if max <= 0 {
		max = 100000
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &KeyedLimiter{rps: rate.Limit(rps), burst: burst, ttl: ttl, max: max, entries: map[string]*limEntry{}}
}

// Allow consumes one token for key.
func (k *KeyedLimiter) Allow(key string) bool {
	now := time.Now()
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.lastGC) > k.ttl/2 || len(k.entries) >= k.max {
		k.gc(now)
	}
	e, ok := k.entries[key]
	if !ok {
		if len(k.entries) >= k.max {
			return false // fail closed under key exhaustion
		}
		e = &limEntry{l: rate.NewLimiter(k.rps, k.burst)}
		k.entries[key] = e
	}
	e.seen = now
	return e.l.AllowN(now, 1)
}

func (k *KeyedLimiter) gc(now time.Time) {
	k.lastGC = now
	for key, e := range k.entries {
		if now.Sub(e.seen) > k.ttl {
			delete(k.entries, key)
		}
	}
}

// Len returns tracked keys.
func (k *KeyedLimiter) Len() int { k.mu.Lock(); defer k.mu.Unlock(); return len(k.entries) }

// LimitByIP is middleware rate limiting per client IP.
func LimitByIP(l *KeyedLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := ClientIP(r.Context())
			if key == "" {
				key = r.RemoteAddr
			}
			if !l.Allow(key) {
				w.Header().Set("Retry-After", strconv.Itoa(1))
				WriteError(w, r, ErrRateLimited)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
