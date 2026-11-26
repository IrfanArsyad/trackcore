package eventbus

import (
	"strings"
	"sync"
	"sync/atomic"
)

// Bus is a bounded, non-blocking in-process dispatcher. Publishing never
// blocks: when a subscriber buffer is full the event is dropped for that
// subscriber and counted, so slow consumers cannot stall ingestion.
type Bus struct {
	mu      sync.RWMutex
	subs    map[uint64]*Subscription
	next    uint64
	dropped atomic.Uint64
	sent    atomic.Uint64
	closed  bool
}

// New creates a bus.
func NewBus() *Bus { return &Bus{subs: map[uint64]*Subscription{}} }

// Subscription receives envelopes matching its topic patterns.
type Subscription struct {
	id       uint64
	bus      *Bus
	patterns []string
	C        chan Envelope
	dropped  atomic.Uint64
	once     sync.Once
}

// Subscribe registers a subscriber. Patterns match exact topics or prefixes
// ending with "*" (e.g. "position.*"). A single "*" matches everything.
func (b *Bus) Subscribe(buffer int, patterns ...string) *Subscription {
	if buffer <= 0 {
		buffer = 256
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	s := &Subscription{id: b.next, bus: b, patterns: patterns, C: make(chan Envelope, buffer)}
	if b.closed {
		close(s.C)
		return s
	}
	b.subs[s.id] = s
	return s
}

// Close unsubscribes and closes the channel.
func (s *Subscription) Close() {
	s.once.Do(func() {
		s.bus.mu.Lock()
		if _, ok := s.bus.subs[s.id]; ok {
			delete(s.bus.subs, s.id)
			close(s.C)
		}
		s.bus.mu.Unlock()
	})
}

// Dropped returns the number of events dropped for this subscriber.
func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

func (s *Subscription) matches(topic string) bool {
	for _, p := range s.patterns {
		if p == "*" || p == topic {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(topic, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

// Publish delivers e to matching subscribers without blocking.
func (b *Bus) Publish(e Envelope) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for _, s := range b.subs {
		if !s.matches(e.Type) {
			continue
		}
		select {
		case s.C <- e:
			b.sent.Add(1)
		default:
			s.dropped.Add(1)
			b.dropped.Add(1)
		}
	}
}

// Stats returns delivered and dropped counters.
func (b *Bus) Stats() (sent, dropped uint64, subscribers int) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.sent.Load(), b.dropped.Load(), len(b.subs)
}

// Close closes all subscriptions.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for id, s := range b.subs {
		close(s.C)
		delete(b.subs, id)
	}
}
