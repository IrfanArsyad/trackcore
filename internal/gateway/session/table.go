package session

import (
	"errors"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
)

// Table tracks every open session and the live sessions of each device.
type Table struct {
	nextID   atomic.Uint64
	mu       sync.RWMutex
	all      map[uint64]*Session
	byDevice map[uuid.UUID][]*Session // ordered by bind time; last = newest
}

// NewTable creates an empty table.
func NewTable() *Table {
	return &Table{all: map[uint64]*Session{}, byDevice: map[uuid.UUID][]*Session{}}
}

// NextID allocates a session id.
func (t *Table) NextID() uint64 { return t.nextID.Add(1) }

// Add registers an open session.
func (t *Table) Add(s *Session) {
	t.mu.Lock()
	t.all[s.ID] = s
	t.mu.Unlock()
}

// Bind associates s with device id; it returns true when this is the
// device's first live session (device became online).
func (t *Table) Bind(s *Session, device uuid.UUID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.byDevice[device]
	for _, x := range list {
		if x == s {
			return false
		}
	}
	t.byDevice[device] = append(list, s)
	return len(list) == 0
}

// Unbind removes s from device's live sessions; it returns true when no
// other live session remains (device becomes offline).
func (t *Table) Unbind(s *Session, device uuid.UUID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.byDevice[device]
	out := list[:0]
	found := false
	for _, x := range list {
		if x == s {
			found = true
			continue
		}
		out = append(out, x)
	}
	if !found {
		return false
	}
	if len(out) == 0 {
		delete(t.byDevice, device)
		return true
	}
	t.byDevice[device] = out
	return false
}

// Remove drops s from the table.
func (t *Table) Remove(s *Session) {
	t.mu.Lock()
	delete(t.all, s.ID)
	t.mu.Unlock()
}

// ForDevice returns the newest live session of a device.
func (t *Table) ForDevice(device uuid.UUID) (*Session, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.byDevice[device]
	for i := len(list) - 1; i >= 0; i-- {
		st := list[i].State()
		if st != Closing && st != Closed {
			return list[i], true
		}
	}
	return nil, false
}

// ForDeviceWritable returns the newest live session that can push data.
func (t *Table) ForDeviceWritable(device uuid.UUID) (*Session, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.byDevice[device]
	for i := len(list) - 1; i >= 0; i-- {
		st := list[i].State()
		if st != Closing && st != Closed && list[i].CanWrite() {
			return list[i], true
		}
	}
	return nil, false
}

// ForDeviceQueueable returns the newest live session that accepts queued
// (pull-delivered) commands.
func (t *Table) ForDeviceQueueable(device uuid.UUID) (*Session, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.byDevice[device]
	for i := len(list) - 1; i >= 0; i-- {
		st := list[i].State()
		if st != Closing && st != Closed && list[i].CanQueue() {
			return list[i], true
		}
	}
	return nil, false
}

// Live reports how many sessions device has.
func (t *Table) Live(device uuid.UUID) int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.byDevice[device])
}

// Count returns the number of open sessions.
func (t *Table) Count() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.all)
}

// Devices returns the number of devices with a live session.
func (t *Table) Devices() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.byDevice)
}

// Filter selects snapshots.
type Filter struct {
	Protocol string
	UniqueID string
	DeviceID uuid.UUID
	Limit    int
}

// Snapshots returns sessions (newest first) matching f.
func (t *Table) Snapshots(f Filter) []Snapshot {
	t.mu.RLock()
	list := make([]*Session, 0, len(t.all))
	for _, s := range t.all {
		list = append(list, s)
	}
	t.mu.RUnlock()
	out := make([]Snapshot, 0, len(list))
	for _, s := range list {
		sn := s.Snapshot()
		if f.Protocol != "" && sn.Protocol != f.Protocol {
			continue
		}
		if f.UniqueID != "" && sn.UniqueID != f.UniqueID {
			continue
		}
		if f.DeviceID != uuid.Nil && sn.DeviceID != f.DeviceID {
			continue
		}
		out = append(out, sn)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConnectedAt.After(out[j].ConnectedAt) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out
}

// Sessions returns all open sessions (for drain/close).
func (t *Table) Sessions(protocolID string) []*Session {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]*Session, 0, len(t.all))
	for _, s := range t.all {
		if protocolID == "" || s.Protocol == protocolID {
			out = append(out, s)
		}
	}
	return out
}

// CountBy groups open sessions by protocol and transport.
func (t *Table) CountBy() map[string]map[string]int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := map[string]map[string]int{}
	for _, s := range t.all {
		m := out[s.Protocol]
		if m == nil {
			m = map[string]int{}
			out[s.Protocol] = m
		}
		m[string(s.Transport)]++
	}
	return out
}

// ---------------------------------------------------------------- limits

// Connection limit errors.
var (
	ErrTooManyConnections = errors.New("gateway: global connection limit reached")
	ErrTooManyPerIP       = errors.New("gateway: per-IP connection limit reached")
)

// Limiter enforces global and per-IP connection limits.
type Limiter struct {
	maxTotal int
	maxPerIP int
	mu       sync.Mutex
	total    int
	perIP    map[string]int
}

// NewLimiter creates a limiter; values <= 0 disable a limit.
func NewLimiter(maxTotal, maxPerIP int) *Limiter {
	return &Limiter{maxTotal: maxTotal, maxPerIP: maxPerIP, perIP: map[string]int{}}
}

// Acquire reserves a slot for ip. The returned release func must be called
// exactly once (it is idempotent).
func (l *Limiter) Acquire(ip string) (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxTotal > 0 && l.total >= l.maxTotal {
		return nil, ErrTooManyConnections
	}
	if l.maxPerIP > 0 && l.perIP[ip] >= l.maxPerIP {
		return nil, ErrTooManyPerIP
	}
	l.total++
	l.perIP[ip]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.total--
			if n := l.perIP[ip] - 1; n <= 0 {
				delete(l.perIP, ip)
			} else {
				l.perIP[ip] = n
			}
			l.mu.Unlock()
		})
	}, nil
}

// Stats returns (total, distinct IPs).
func (l *Limiter) Stats() (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.total, len(l.perIP)
}

// Limits returns the configured limits.
func (l *Limiter) Limits() (int, int) { return l.maxTotal, l.maxPerIP }
