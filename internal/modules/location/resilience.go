package location

import (
	"container/list"
	"errors"
	"sync"
	"time"
)

// ---------------------------------------------------------------- LRU cache

// lru is a bounded, TTL-aware least-recently-used cache.
type lru struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration
	ll    *list.List
	items map[string]*list.Element
	now   func() time.Time

	hits, misses uint64
}

type lruEntry struct {
	key   string
	value string
	exp   time.Time
}

func newLRU(max int, ttl time.Duration, now func() time.Time) *lru {
	return &lru{max: max, ttl: ttl, ll: list.New(), items: map[string]*list.Element{}, now: now}
}

func (c *lru) get(key string) (string, bool) {
	if c == nil || c.max <= 0 {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		c.misses++
		return "", false
	}
	e := el.Value.(*lruEntry)
	if c.ttl > 0 && c.now().After(e.exp) {
		c.ll.Remove(el)
		delete(c.items, key)
		c.misses++
		return "", false
	}
	c.ll.MoveToFront(el)
	c.hits++
	return e.value, true
}

func (c *lru) put(key, value string) {
	if c == nil || c.max <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	exp := c.now().Add(c.ttl)
	if el, ok := c.items[key]; ok {
		e := el.Value.(*lruEntry)
		e.value, e.exp = value, exp
		c.ll.MoveToFront(el)
		return
	}
	c.items[key] = c.ll.PushFront(&lruEntry{key: key, value: value, exp: exp})
	for c.ll.Len() > c.max {
		old := c.ll.Back()
		c.ll.Remove(old)
		delete(c.items, old.Value.(*lruEntry).key)
	}
}

func (c *lru) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

// ---------------------------------------------------------------- circuit breaker

// ErrCircuitOpen is returned while a provider is considered unavailable.
var ErrCircuitOpen = errors.New("location: provider circuit open")

// breaker opens after `threshold` consecutive failures and rejects calls for
// `cooldown`; afterwards one probe is allowed (half-open). A success closes
// it. Failures therefore cost at most one bounded probe per cooldown, so an
// offline provider never slows down callers (offline operation).
type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	failures  int
	openUntil time.Time
	probing   bool
	now       func() time.Time
}

func newBreaker(threshold int, cooldown time.Duration, now func() time.Time) *breaker {
	if threshold <= 0 {
		threshold = 5
	}
	if cooldown <= 0 {
		cooldown = 30 * time.Second
	}
	if now == nil {
		now = time.Now
	}
	return &breaker{threshold: threshold, cooldown: cooldown, now: now}
}

// allow reports whether a call may proceed.
func (b *breaker) allow() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures < b.threshold {
		return nil
	}
	if b.now().Before(b.openUntil) || b.probing {
		return ErrCircuitOpen
	}
	b.probing = true // half-open: single probe
	return nil
}

func (b *breaker) success() {
	b.mu.Lock()
	b.failures, b.probing = 0, false
	b.mu.Unlock()
}

// release returns an unused half-open probe slot (call aborted before
// reaching the provider).
func (b *breaker) release() {
	b.mu.Lock()
	b.probing = false
	b.mu.Unlock()
}

func (b *breaker) failure() {
	b.mu.Lock()
	b.failures++
	b.probing = false
	if b.failures >= b.threshold {
		b.openUntil = b.now().Add(b.cooldown)
	}
	b.mu.Unlock()
}

// State returns closed|open|half-open for diagnostics.
func (b *breaker) state() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.failures < b.threshold:
		return "closed"
	case b.now().Before(b.openUntil):
		return "open"
	}
	return "half-open"
}
