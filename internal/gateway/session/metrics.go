package session

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"trackcore/internal/core/metrics"
)

// Error kinds (low-cardinality metric labels).
const (
	KindFrame        = "frame"
	KindDecode       = "decode"
	KindNotIdent     = "not_identified"
	KindUnknown      = "unknown_device"
	KindQuarantined  = "quarantined"
	KindDisabled     = "device_disabled"
	KindIngest       = "ingest"
	KindWrite        = "write"
	KindLimit        = "connection_limit"
	KindIdentTimeout = "identify_timeout"
	KindIdle         = "idle_timeout"
	KindFrameTimeout = "frame_timeout"
	KindInvalidID    = "invalid_identifier"
	KindTooLarge     = "frame_too_large"
	KindDropped      = "dropped"
	KindRateLimited  = "rate_limited"
)

// Counters are per-protocol runtime statistics (admin /connections).
type Counters struct {
	Accepted      atomic.Uint64
	Rejected      atomic.Uint64
	Closed        atomic.Uint64
	FramesOK      atomic.Uint64
	FramesFailed  atomic.Uint64
	BytesIn       atomic.Uint64
	BytesOut      atomic.Uint64
	Positions     atomic.Uint64
	IngestOK      atomic.Uint64
	IngestFailed  atomic.Uint64
	AcksSent      atomic.Uint64
	AcksWithheld  atomic.Uint64
	Unknown       atomic.Uint64
	Quarantined   atomic.Uint64
	Dropped       atomic.Uint64
	IdentTimeouts atomic.Uint64
	IdleTimeouts  atomic.Uint64
	FrameTimeouts atomic.Uint64
}

// CounterSnapshot is the JSON view of Counters.
type CounterSnapshot struct {
	Accepted      uint64 `json:"accepted"`
	Rejected      uint64 `json:"rejected"`
	Closed        uint64 `json:"closed"`
	FramesOK      uint64 `json:"framesOk"`
	FramesFailed  uint64 `json:"framesFailed"`
	BytesIn       uint64 `json:"bytesIn"`
	BytesOut      uint64 `json:"bytesOut"`
	Positions     uint64 `json:"positions"`
	IngestOK      uint64 `json:"ingestOk"`
	IngestFailed  uint64 `json:"ingestFailed"`
	AcksSent      uint64 `json:"acksSent"`
	AcksWithheld  uint64 `json:"acksWithheld"`
	Unknown       uint64 `json:"unknownAttempts"`
	Quarantined   uint64 `json:"quarantineRejects"`
	Dropped       uint64 `json:"dropped"`
	IdentTimeouts uint64 `json:"identifyTimeouts"`
	IdleTimeouts  uint64 `json:"idleTimeouts"`
	FrameTimeouts uint64 `json:"frameTimeouts"`
}

func (c *Counters) snapshot() CounterSnapshot {
	return CounterSnapshot{Accepted: c.Accepted.Load(), Rejected: c.Rejected.Load(), Closed: c.Closed.Load(),
		FramesOK: c.FramesOK.Load(), FramesFailed: c.FramesFailed.Load(), BytesIn: c.BytesIn.Load(),
		BytesOut: c.BytesOut.Load(), Positions: c.Positions.Load(), IngestOK: c.IngestOK.Load(),
		IngestFailed: c.IngestFailed.Load(), AcksSent: c.AcksSent.Load(), AcksWithheld: c.AcksWithheld.Load(),
		Unknown: c.Unknown.Load(), Quarantined: c.Quarantined.Load(), Dropped: c.Dropped.Load(),
		IdentTimeouts: c.IdentTimeouts.Load(), IdleTimeouts: c.IdleTimeouts.Load(),
		FrameTimeouts: c.FrameTimeouts.Load()}
}

// Metrics adapts the shared Prometheus collectors (optional) and keeps
// per-protocol counters. All methods are nil-safe.
type Metrics struct {
	prom *metrics.Metrics
	mu   sync.RWMutex
	per  map[string]*Counters
}

// NewMetrics wraps prom (may be nil).
func NewMetrics(prom *metrics.Metrics) *Metrics {
	return &Metrics{prom: prom, per: map[string]*Counters{}}
}

// For returns the counters of a protocol.
func (m *Metrics) For(protocolID string) *Counters {
	if m == nil {
		return &Counters{}
	}
	m.mu.RLock()
	c := m.per[protocolID]
	m.mu.RUnlock()
	if c != nil {
		return c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c = m.per[protocolID]; c == nil {
		c = &Counters{}
		m.per[protocolID] = c
	}
	return c
}

// Snapshot returns per-protocol counters.
func (m *Metrics) Snapshot() map[string]CounterSnapshot {
	out := map[string]CounterSnapshot{}
	if m == nil {
		return out
	}
	m.mu.RLock()
	keys := make([]string, 0, len(m.per))
	for k := range m.per {
		keys = append(keys, k)
	}
	m.mu.RUnlock()
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = m.For(k).snapshot()
	}
	return out
}

// Conn adjusts the open-connection gauge.
func (m *Metrics) Conn(protocolID, transport string, delta float64) {
	if m == nil || m.prom == nil {
		return
	}
	m.prom.GatewayConns.WithLabelValues(protocolID, transport).Add(delta)
}

// Frame counts a decoded frame (result ok|error).
func (m *Metrics) Frame(protocolID, result string) {
	if m == nil {
		return
	}
	c := m.For(protocolID)
	if result == "ok" {
		c.FramesOK.Add(1)
	} else {
		c.FramesFailed.Add(1)
	}
	if m.prom != nil {
		m.prom.GatewayFrames.WithLabelValues(protocolID, result).Inc()
	}
}

// Error counts an error kind.
func (m *Metrics) Error(protocolID, kind string) {
	if m == nil || m.prom == nil {
		return
	}
	m.prom.GatewayErrors.WithLabelValues(protocolID, kind).Inc()
}

// Bytes counts traffic (direction in|out).
func (m *Metrics) Bytes(protocolID, direction string, n int) {
	if m == nil || n <= 0 {
		return
	}
	c := m.For(protocolID)
	if direction == In {
		c.BytesIn.Add(uint64(n))
	} else {
		c.BytesOut.Add(uint64(n))
	}
	if m.prom != nil {
		m.prom.GatewayBytes.WithLabelValues(protocolID, direction).Add(float64(n))
	}
}

// Ingest observes ingest latency and outcome.
func (m *Metrics) Ingest(protocolID string, d time.Duration, err error, positions int) {
	if m == nil {
		return
	}
	c := m.For(protocolID)
	if err != nil {
		c.IngestFailed.Add(1)
		m.Error(protocolID, KindIngest)
		return
	}
	c.IngestOK.Add(1)
	c.Positions.Add(uint64(positions))
	if m.prom != nil {
		m.prom.IngestLatency.Observe(d.Seconds())
	}
}
