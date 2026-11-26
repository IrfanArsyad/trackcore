package session

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Directions.
const (
	In  = "in"
	Out = "out"
)

// Packet is one captured frame (already truncated/redacted).
type Packet struct {
	ID        int64     `json:"id,omitempty"`
	Time      time.Time `json:"time"`
	Protocol  string    `json:"protocol"`
	Transport string    `json:"transport"`
	Direction string    `json:"direction"`
	Remote    string    `json:"remote"`
	UniqueID  string    `json:"uniqueId,omitempty"`
	Length    int       `json:"length"`
	Data      []byte    `json:"-"`
	Truncated bool      `json:"truncated"`
	Note      string    `json:"note,omitempty"`
}

// CaptureStore persists packets.
type CaptureStore interface {
	SaveCaptures(ctx context.Context, ps []Packet) error
}

// CaptureConfig tunes capture.
type CaptureConfig struct {
	Enabled  bool
	MaxBytes int // per packet payload bound (gateway.captureMaxBytes)
	Ring     int // in-memory packets kept (default 2000)
	Queue    int // persistence queue (default 4096); overflow is counted
	// Mask reports whether identifiers must be masked for a protocol.
	Mask func(protocol string) bool
	// Skip reports whether capture is disabled for a protocol.
	Skip func(protocol string) bool
}

// Capture is a bounded ring buffer of recent packets plus asynchronous,
// batched persistence. Payloads are truncated to MaxBytes and, when masking
// is enabled, device identifiers are redacted from payload and metadata.
type Capture struct {
	cfg   CaptureConfig
	store CaptureStore
	log   *slog.Logger

	enabled atomic.Bool

	mu   sync.Mutex
	ring []Packet
	next int
	full bool

	queue   chan Packet
	dropped atomic.Uint64
	saved   atomic.Uint64
	stop    chan struct{}
	stopped sync.Once
	wg      sync.WaitGroup
}

// NewCapture creates a capture (store may be nil: memory only).
func NewCapture(cfg CaptureConfig, store CaptureStore, log *slog.Logger) *Capture {
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = 1024
	}
	if cfg.Ring <= 0 {
		cfg.Ring = 2000
	}
	if cfg.Queue <= 0 {
		cfg.Queue = 4096
	}
	if log == nil {
		log = slog.Default()
	}
	c := &Capture{cfg: cfg, store: store, log: log, ring: make([]Packet, cfg.Ring),
		queue: make(chan Packet, cfg.Queue), stop: make(chan struct{})}
	c.enabled.Store(cfg.Enabled)
	return c
}

// SetEnabled toggles capture at runtime.
func (c *Capture) SetEnabled(v bool) { c.enabled.Store(v) }

// Enabled reports whether capture is on.
func (c *Capture) Enabled() bool { return c != nil && c.enabled.Load() }

// Start launches the persistence loop (no-op without a store).
func (c *Capture) Start() {
	if c.store == nil {
		return
	}
	c.wg.Add(1)
	go c.loop()
}

// Stop flushes pending packets (bounded by ctx).
func (c *Capture) Stop(ctx context.Context) {
	c.stopped.Do(func() { close(c.stop) })
	done := make(chan struct{})
	go func() { c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (c *Capture) loop() {
	defer c.wg.Done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	batch := make([]Packet, 0, 128)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := c.store.SaveCaptures(ctx, batch); err != nil {
			c.dropped.Add(uint64(len(batch)))
			c.log.Warn("packet capture persistence failed", "packets", len(batch), "err", err)
		} else {
			c.saved.Add(uint64(len(batch)))
		}
		cancel()
		batch = batch[:0]
	}
	for {
		select {
		case p := <-c.queue:
			batch = append(batch, p)
			if len(batch) >= cap(batch) {
				flush()
			}
		case <-t.C:
			flush()
		case <-c.stop:
			for {
				select {
				case p := <-c.queue:
					batch = append(batch, p)
					if len(batch) >= cap(batch) {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// Record captures a packet. data is copied (bounded); it never blocks.
func (c *Capture) Record(p Packet, data []byte) {
	if !c.Enabled() {
		return
	}
	if c.cfg.Skip != nil && c.cfg.Skip(p.Protocol) {
		return
	}
	if p.Time.IsZero() {
		p.Time = time.Now().UTC()
	}
	p.Length = len(data)
	mask := c.cfg.Mask != nil && c.cfg.Mask(p.Protocol)
	p.Data, p.Truncated = Redact(data, p.UniqueID, c.cfg.MaxBytes, mask)
	if mask && p.UniqueID != "" {
		p.UniqueID = MaskID(p.UniqueID)
	}
	if len(p.Note) > 200 {
		p.Note = p.Note[:200]
	}
	c.mu.Lock()
	c.ring[c.next] = p
	c.next = (c.next + 1) % len(c.ring)
	if c.next == 0 {
		c.full = true
	}
	c.mu.Unlock()
	if c.store != nil {
		select {
		case c.queue <- p:
		default:
			c.dropped.Add(1)
		}
	}
}

// RecentFilter selects packets from the ring.
type RecentFilter struct {
	Protocol string
	UniqueID string
	Limit    int
}

// Recent returns ring packets newest first.
func (c *Capture) Recent(f RecentFilter) []Packet {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.next
	if c.full {
		n = len(c.ring)
	}
	limit := f.Limit
	if limit <= 0 || limit > len(c.ring) {
		limit = len(c.ring)
	}
	out := make([]Packet, 0, minInt(limit, n))
	for i := 0; i < n && len(out) < limit; i++ {
		idx := (c.next - 1 - i + len(c.ring)) % len(c.ring)
		p := c.ring[idx]
		if f.Protocol != "" && p.Protocol != f.Protocol {
			continue
		}
		if f.UniqueID != "" && p.UniqueID != f.UniqueID && p.UniqueID != MaskID(f.UniqueID) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// Stats returns (saved, dropped).
func (c *Capture) Stats() (uint64, uint64) { return c.saved.Load(), c.dropped.Load() }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// MaskID keeps the last four characters of an identifier.
func MaskID(id string) string {
	if len(id) <= 4 {
		return strings.Repeat("*", len(id))
	}
	return strings.Repeat("*", len(id)-4) + id[len(id)-4:]
}

// Redact truncates data to max bytes and, when mask is set, replaces
// occurrences of the identifier in ASCII and packed-BCD form (as used by
// GT06/JT808-style logins) with filler bytes. The result is a fresh copy.
func Redact(data []byte, uniqueID string, max int, mask bool) ([]byte, bool) {
	truncated := false
	n := len(data)
	if max > 0 && n > max {
		n, truncated = max, true
	}
	if !mask || len(uniqueID) < 4 {
		return append([]byte(nil), data[:n]...), truncated
	}
	// mask the whole frame before truncating so an identifier crossing the
	// truncation boundary cannot leak partially
	full := append([]byte(nil), data...)
	maskSeq(full, []byte(uniqueID), '*')
	if bcd, ok := packBCD(uniqueID); ok {
		maskSeq(full, bcd, 0xff)
	}
	return full[:n], truncated
}

func maskSeq(buf, needle []byte, fill byte) {
	if len(needle) == 0 {
		return
	}
	for {
		i := bytes.Index(buf, needle)
		if i < 0 {
			return
		}
		for j := 0; j < len(needle); j++ {
			buf[i+j] = fill
		}
		buf = buf[i+len(needle):]
	}
}

func packBCD(digits string) ([]byte, bool) {
	for _, c := range digits {
		if c < '0' || c > '9' {
			return nil, false
		}
	}
	if len(digits)%2 == 1 {
		digits = "0" + digits
	}
	out := make([]byte, len(digits)/2)
	for i := range out {
		out[i] = (digits[2*i]-'0')<<4 | (digits[2*i+1] - '0')
	}
	return out, true
}
