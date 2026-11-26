package simulator

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Histogram is a fixed-memory latency histogram with geometric buckets
// (5% relative resolution from 10 microseconds to 10 minutes). Safe for
// concurrent use.
type Histogram struct {
	mu     sync.Mutex
	counts []uint64
	total  uint64
	sum    float64
	max    time.Duration
}

const (
	histMin    = 10 * time.Microsecond
	histGrowth = 1.05
)

var histBuckets = func() []time.Duration {
	var b []time.Duration
	for v := float64(histMin); v < float64(10*time.Minute); v *= histGrowth {
		b = append(b, time.Duration(v))
	}
	return append(b, 10*time.Minute)
}()

// NewHistogram creates an empty histogram.
func NewHistogram() *Histogram { return &Histogram{counts: make([]uint64, len(histBuckets)+1)} }

// Observe records one latency.
func (h *Histogram) Observe(d time.Duration) {
	if d < 0 {
		d = 0
	}
	i := sort.Search(len(histBuckets), func(i int) bool { return histBuckets[i] >= d })
	h.mu.Lock()
	h.counts[i]++
	h.total++
	h.sum += float64(d)
	if d > h.max {
		h.max = d
	}
	h.mu.Unlock()
}

// Quantile returns the q-quantile (0..1) as the upper bound of the bucket
// containing it (0 when empty).
func (h *Histogram) Quantile(q float64) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total == 0 {
		return 0
	}
	rank := uint64(math.Ceil(q * float64(h.total)))
	if rank < 1 {
		rank = 1
	}
	var seen uint64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			if i >= len(histBuckets) {
				return h.max
			}
			if histBuckets[i] > h.max {
				return h.max
			}
			return histBuckets[i]
		}
	}
	return h.max
}

// LatencySummary is the JSON view of a histogram (milliseconds).
type LatencySummary struct {
	Count  uint64  `json:"count"`
	MeanMs float64 `json:"meanMs"`
	P50Ms  float64 `json:"p50Ms"`
	P95Ms  float64 `json:"p95Ms"`
	P99Ms  float64 `json:"p99Ms"`
	MaxMs  float64 `json:"maxMs"`
}

func ms(d time.Duration) float64 { return math.Round(float64(d)/1e3) / 1e3 }

// Summary returns count/mean/percentiles.
func (h *Histogram) Summary() LatencySummary {
	p50, p95, p99 := h.Quantile(0.50), h.Quantile(0.95), h.Quantile(0.99)
	h.mu.Lock()
	defer h.mu.Unlock()
	s := LatencySummary{Count: h.total, P50Ms: ms(p50), P95Ms: ms(p95), P99Ms: ms(p99), MaxMs: ms(h.max)}
	if h.total > 0 {
		s.MeanMs = ms(time.Duration(h.sum / float64(h.total)))
	}
	return s
}

// ProtocolCounters are per-protocol load counters.
type ProtocolCounters struct {
	Samples atomic.Uint64
	Acked   atomic.Uint64
}

// Metrics aggregates simulator load metrics (TC-27-006). Safe for
// concurrent use by all virtual devices.
type Metrics struct {
	start time.Time

	Connections   atomic.Int64
	peak          atomic.Int64
	Connects      atomic.Uint64
	Reconnects    atomic.Uint64
	ConnectErrors atomic.Uint64
	Messages      atomic.Uint64
	Samples       atomic.Uint64
	Malformed     atomic.Uint64
	Fragmented    atomic.Uint64
	AcksExpected  atomic.Uint64
	Acks          atomic.Uint64
	AckTimeouts   atomic.Uint64
	Unsolicited   atomic.Uint64
	Buffered      atomic.Int64
	BufferDropped atomic.Uint64
	BytesOut      atomic.Uint64
	BytesIn       atomic.Uint64

	Latency *Histogram

	mu     sync.Mutex
	errors map[string]uint64
	proto  map[string]*ProtocolCounters
}

// NewMetrics creates metrics.
func NewMetrics(now time.Time) *Metrics {
	return &Metrics{start: now, Latency: NewHistogram(), errors: map[string]uint64{}, proto: map[string]*ProtocolCounters{}}
}

// Error counts an error kind.
func (m *Metrics) Error(kind string) {
	m.mu.Lock()
	m.errors[kind]++
	m.mu.Unlock()
}

// Protocol returns per-protocol counters.
func (m *Metrics) Protocol(id string) *ProtocolCounters {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.proto[id]
	if c == nil {
		c = &ProtocolCounters{}
		m.proto[id] = c
	}
	return c
}

// ConnOpen tracks a new connection.
func (m *Metrics) ConnOpen() {
	m.Connects.Add(1)
	n := m.Connections.Add(1)
	for {
		p := m.peak.Load()
		if n <= p || m.peak.CompareAndSwap(p, n) {
			return
		}
	}
}

// ConnClose tracks a closed connection.
func (m *Metrics) ConnClose() { m.Connections.Add(-1) }

// ProtocolReport is per-protocol output.
type ProtocolReport struct {
	Samples uint64 `json:"samples"`
	Acked   uint64 `json:"acked"`
}

// Report is the load report.
type Report struct {
	ElapsedSec      float64                   `json:"elapsedSec"`
	Devices         int                       `json:"devices"`
	Connections     int64                     `json:"connections"`
	PeakConnections int64                     `json:"peakConnections"`
	Connects        uint64                    `json:"connects"`
	Reconnects      uint64                    `json:"reconnects"`
	ConnectErrors   uint64                    `json:"connectErrors"`
	Messages        uint64                    `json:"messages"`
	Samples         uint64                    `json:"samples"`
	SamplesPerSec   float64                   `json:"samplesPerSec"`
	Malformed       uint64                    `json:"malformed"`
	Fragmented      uint64                    `json:"fragmented"`
	AcksExpected    uint64                    `json:"acksExpected"`
	Acks            uint64                    `json:"acks"`
	AckTimeouts     uint64                    `json:"ackTimeouts"`
	Unsolicited     uint64                    `json:"unsolicited"`
	Buffered        int64                     `json:"buffered"`
	BufferDropped   uint64                    `json:"bufferDropped"`
	BytesOut        uint64                    `json:"bytesOut"`
	BytesIn         uint64                    `json:"bytesIn"`
	Errors          map[string]uint64         `json:"errors"`
	AckLatency      LatencySummary            `json:"ackLatency"`
	Protocols       map[string]ProtocolReport `json:"protocols"`
}

// Snapshot returns the current report.
func (m *Metrics) Snapshot(now time.Time, devices int) Report {
	el := now.Sub(m.start).Seconds()
	r := Report{ElapsedSec: math.Round(el*1000) / 1000, Devices: devices, Connections: m.Connections.Load(),
		PeakConnections: m.peak.Load(), Connects: m.Connects.Load(), Reconnects: m.Reconnects.Load(),
		ConnectErrors: m.ConnectErrors.Load(), Messages: m.Messages.Load(), Samples: m.Samples.Load(),
		Malformed: m.Malformed.Load(), Fragmented: m.Fragmented.Load(), AcksExpected: m.AcksExpected.Load(),
		Acks: m.Acks.Load(), AckTimeouts: m.AckTimeouts.Load(), Unsolicited: m.Unsolicited.Load(),
		Buffered: m.Buffered.Load(), BufferDropped: m.BufferDropped.Load(), BytesOut: m.BytesOut.Load(),
		BytesIn: m.BytesIn.Load(), AckLatency: m.Latency.Summary(), Errors: map[string]uint64{},
		Protocols: map[string]ProtocolReport{}}
	if el > 0 {
		r.SamplesPerSec = math.Round(float64(r.Samples)/el*100) / 100
	}
	m.mu.Lock()
	for k, v := range m.errors {
		r.Errors[k] = v
	}
	for k, c := range m.proto {
		r.Protocols[k] = ProtocolReport{Samples: c.Samples.Load(), Acked: c.Acked.Load()}
	}
	m.mu.Unlock()
	return r
}

// WriteText renders a one-line human summary.
func (r Report) WriteText(w io.Writer) error {
	var errs []string
	for k, v := range r.Errors {
		errs = append(errs, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(errs)
	var protos []string
	for k, v := range r.Protocols {
		protos = append(protos, fmt.Sprintf("%s:%d/%d", k, v.Samples, v.Acked))
	}
	sort.Strings(protos)
	_, err := fmt.Fprintf(w, "t=%.1fs devices=%d conns=%d peak=%d reconnects=%d samples=%d (%.1f/s) acks=%d/%d timeouts=%d "+
		"malformed=%d buffered=%d p50=%.1fms p95=%.1fms p99=%.1fms protocols=[%s] errors=[%s]\n",
		r.ElapsedSec, r.Devices, r.Connections, r.PeakConnections, r.Reconnects, r.Samples, r.SamplesPerSec, r.Acks,
		r.AcksExpected, r.AckTimeouts, r.Malformed, r.Buffered, r.AckLatency.P50Ms, r.AckLatency.P95Ms,
		r.AckLatency.P99Ms, strings.Join(protos, " "), strings.Join(errs, " "))
	return err
}

// WriteJSON renders the report as one JSON line.
func (r Report) WriteJSON(w io.Writer) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}
