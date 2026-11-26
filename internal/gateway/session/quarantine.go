package session

import (
	"context"
	"sort"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// UnknownAttempt is one identification attempt with an unregistered
// identifier, persisted to unknown_devices by the gateway module.
type UnknownAttempt struct {
	UniqueID         string
	Protocol         string
	Remote           string
	At               time.Time
	QuarantinedUntil *time.Time
}

// UnknownStore persists unknown-device attempts (upsert with count).
type UnknownStore interface {
	RecordUnknown(ctx context.Context, a UnknownAttempt) error
}

// QuarantineConfig tunes the tracker.
type QuarantineConfig struct {
	// After is the number of failed attempts per identifier (or per IP)
	// within Duration after which the key is quarantined (<= 0 disables).
	After int
	// Duration is the quarantine (and attempt window) length.
	Duration time.Duration
	// Rate bounds unknown attempts per remote IP per second that may reach
	// persistence/registration (<= 0 = unlimited); excess attempts are
	// rejected without database work.
	Rate float64
	// MaxEntries bounds tracked keys (oldest evicted first).
	MaxEntries int
}

type qEntry struct {
	count  int
	first  time.Time
	last   time.Time
	until  time.Time
	limitr *rate.Limiter
}

// Quarantine tracks unknown identifiers and abusive IPs.
type Quarantine struct {
	cfg QuarantineConfig
	now func() time.Time
	mu  sync.Mutex
	ids map[string]*qEntry // protocol|uniqueId
	ips map[string]*qEntry // ip
}

// NewQuarantine creates a tracker.
func NewQuarantine(cfg QuarantineConfig, now func() time.Time) *Quarantine {
	if cfg.Duration <= 0 {
		cfg.Duration = 15 * time.Minute
	}
	if cfg.MaxEntries <= 0 {
		cfg.MaxEntries = 100000
	}
	if now == nil {
		now = time.Now
	}
	return &Quarantine{cfg: cfg, now: now, ids: map[string]*qEntry{}, ips: map[string]*qEntry{}}
}

func idKey(protocol, uniqueID string) string { return protocol + "|" + uniqueID }

// Blocked reports whether the identifier or IP is currently quarantined.
func (q *Quarantine) Blocked(protocol, uniqueID, ip string) (bool, time.Time) {
	if q == nil {
		return false, time.Time{}
	}
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	if ip != "" {
		if e := q.ips[ip]; e != nil && now.Before(e.until) {
			return true, e.until
		}
	}
	if uniqueID != "" {
		if e := q.ids[idKey(protocol, uniqueID)]; e != nil && now.Before(e.until) {
			return true, e.until
		}
	}
	return false, time.Time{}
}

// IPBlocked reports whether an IP is quarantined (checked at accept).
func (q *Quarantine) IPBlocked(ip string) bool {
	b, _ := q.Blocked("", "", ip)
	return b
}

// Verdict is the outcome of recording a failed attempt.
type Verdict struct {
	Count       int
	Quarantined bool
	Until       time.Time
	// Allowed is false when the IP exceeded the unknown-attempt rate; the
	// caller must skip persistence and registration.
	Allowed bool
}

// Fail records an unknown-identifier attempt.
func (q *Quarantine) Fail(protocol, uniqueID, ip string) Verdict {
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	v := Verdict{Allowed: true}
	ie := q.touch(q.ips, ip, now)
	if ie != nil && q.cfg.Rate > 0 {
		if ie.limitr == nil {
			burst := int(q.cfg.Rate)
			if burst < 1 {
				burst = 1
			}
			ie.limitr = rate.NewLimiter(rate.Limit(q.cfg.Rate), burst)
		}
		v.Allowed = ie.limitr.AllowN(now, 1)
	}
	de := q.touch(q.ids, idKey(protocol, uniqueID), now)
	if de != nil {
		v.Count = de.count
		if q.cfg.After > 0 && de.count >= q.cfg.After {
			de.until = now.Add(q.cfg.Duration)
			v.Quarantined, v.Until = true, de.until
		}
	}
	// An IP failing with many identifiers is quarantined too (scanners).
	if ie != nil && q.cfg.After > 0 && ie.count >= q.cfg.After*4 {
		ie.until = now.Add(q.cfg.Duration)
	}
	return v
}

func (q *Quarantine) touch(m map[string]*qEntry, key string, now time.Time) *qEntry {
	if key == "" || key == "|" {
		return nil
	}
	e := m[key]
	if e == nil || (now.Sub(e.last) > q.cfg.Duration && !now.Before(e.until)) {
		if e == nil && len(m) >= q.cfg.MaxEntries {
			q.evict(m, now)
		}
		lim := (*rate.Limiter)(nil)
		if e != nil {
			lim = e.limitr
		}
		e = &qEntry{first: now, limitr: lim}
		m[key] = e
	}
	e.count++
	e.last = now
	return e
}

func (q *Quarantine) evict(m map[string]*qEntry, now time.Time) {
	// drop expired entries first, then the oldest tenth
	for k, e := range m {
		if now.Sub(e.last) > q.cfg.Duration && !now.Before(e.until) {
			delete(m, k)
		}
	}
	if len(m) < q.cfg.MaxEntries {
		return
	}
	type kv struct {
		k string
		t time.Time
	}
	all := make([]kv, 0, len(m))
	for k, e := range m {
		all = append(all, kv{k, e.last})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t.Before(all[j].t) })
	n := len(all)/10 + 1
	for i := 0; i < n && i < len(all); i++ {
		delete(m, all[i].k)
	}
}

// Clear removes an identifier from quarantine (all protocols).
func (q *Quarantine) Clear(uniqueID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for k := range q.ids {
		if len(k) > len(uniqueID) && k[len(k)-len(uniqueID)-1:] == "|"+uniqueID {
			delete(q.ids, k)
		}
	}
}

// Succeed resets the failure counter of an identifier that resolved.
func (q *Quarantine) Succeed(protocol, uniqueID string) {
	q.mu.Lock()
	delete(q.ids, idKey(protocol, uniqueID))
	q.mu.Unlock()
}

// Entry is the admin view of a tracked key.
type Entry struct {
	Key         string    `json:"key"`
	Kind        string    `json:"kind"` // id|ip
	Count       int       `json:"count"`
	FirstSeen   time.Time `json:"firstSeen"`
	LastSeen    time.Time `json:"lastSeen"`
	Quarantined bool      `json:"quarantined"`
	Until       time.Time `json:"until,omitempty"`
}

// Entries lists tracked keys (bounded by MaxEntries).
func (q *Quarantine) Entries() []Entry {
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Entry, 0, len(q.ids)+len(q.ips))
	add := func(kind string, m map[string]*qEntry) {
		for k, e := range m {
			en := Entry{Key: k, Kind: kind, Count: e.count, FirstSeen: e.first, LastSeen: e.last, Quarantined: now.Before(e.until)}
			if en.Quarantined {
				en.Until = e.until
			}
			out = append(out, en)
		}
	}
	add("id", q.ids)
	add("ip", q.ips)
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// QuarantinedCount returns the number of currently quarantined keys.
func (q *Quarantine) QuarantinedCount() int {
	n := 0
	for _, e := range q.Entries() {
		if e.Quarantined {
			n++
		}
	}
	return n
}
