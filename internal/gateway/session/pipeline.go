package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// Pipeline errors. Identification failures wrap protocol.ErrNotIdentified so
// HTTP adapters answer 400; ingest failures do not (503, device retries).
var (
	ErrUnknown     = fmt.Errorf("%w: %w", protocol.ErrNotIdentified, contracts.ErrUnknownDevice)
	ErrQuarantined = fmt.Errorf("%w: identifier or address quarantined", protocol.ErrNotIdentified)
	ErrDisabled    = fmt.Errorf("%w: %w", protocol.ErrNotIdentified, contracts.ErrDeviceDisabled)
	ErrRateLimited = fmt.Errorf("%w: unknown-device attempts rate limited", protocol.ErrNotIdentified)
	ErrInvalidID   = fmt.Errorf("%w: malformed identifier", protocol.ErrNotIdentified)
	ErrIngest      = errors.New("gateway: ingest failed")
	ErrResolve     = errors.New("gateway: device lookup failed")
)

// Config tunes the pipeline.
type Config struct {
	// RegisterUnknown auto-creates devices for unknown identifiers in
	// DefaultTenant (tracking.registerUnknown / tracking.defaultTenant).
	RegisterUnknown bool
	// RegisterFilter, when set, must match an identifier before it is
	// auto-registered (tracking.registerUnknownRegex, anchored).
	RegisterFilter *regexp.Regexp
	DefaultTenant  uuid.UUID
	WriteTimeout   time.Duration // per response write (gateway.writeTimeout)
	IngestTimeout  time.Duration // per Ingest call (default 30s)
	StatusTimeout  time.Duration // SetStatus/Get calls (default 5s)
}

// Pipeline is the shared gateway runtime: session table, limits, pool,
// quarantine, capture and the identify -> ingest -> ACK processing.
type Pipeline struct {
	Cfg        Config
	Ingestor   contracts.Ingestor        // may be nil (replay/tests)
	Devices    contracts.DeviceDirectory // may be nil (all identifiers accepted as-is)
	Unknowns   UnknownStore              // may be nil
	Table      *Table
	Limiter    *Limiter
	Pool       *Pool
	Quarantine *Quarantine
	Capture    *Capture
	Metrics    *Metrics
	Log        *slog.Logger
	Now        func() time.Time

	cbMu      sync.RWMutex
	onConnect []func(context.Context, contracts.DeviceRef)
	cbWG      sync.WaitGroup
}

// NewPipeline fills defaults for nil components.
func NewPipeline(p *Pipeline) *Pipeline {
	if p.Table == nil {
		p.Table = NewTable()
	}
	if p.Limiter == nil {
		p.Limiter = NewLimiter(0, 0)
	}
	if p.Pool == nil {
		p.Pool = NewPool(4, 64)
	}
	if p.Now == nil {
		p.Now = func() time.Time { return time.Now().UTC() }
	}
	if p.Quarantine == nil {
		p.Quarantine = NewQuarantine(QuarantineConfig{}, p.Now)
	}
	if p.Capture == nil {
		p.Capture = NewCapture(CaptureConfig{}, nil, p.Log)
	}
	if p.Metrics == nil {
		p.Metrics = NewMetrics(nil)
	}
	if p.Log == nil {
		p.Log = slog.Default()
	}
	if p.Cfg.WriteTimeout <= 0 {
		p.Cfg.WriteTimeout = 10 * time.Second
	}
	if p.Cfg.IngestTimeout <= 0 {
		p.Cfg.IngestTimeout = 30 * time.Second
	}
	if p.Cfg.StatusTimeout <= 0 {
		p.Cfg.StatusTimeout = 5 * time.Second
	}
	return p
}

// OnConnect registers a callback run (asynchronously, bounded) when a device
// session authenticates.
func (p *Pipeline) OnConnect(cb func(context.Context, contracts.DeviceRef)) {
	if cb == nil {
		return
	}
	p.cbMu.Lock()
	p.onConnect = append(p.onConnect, cb)
	p.cbMu.Unlock()
}

// WaitCallbacks waits for running OnConnect callbacks (bounded by ctx).
func (p *Pipeline) WaitCallbacks(ctx context.Context) {
	done := make(chan struct{})
	go func() { p.cbWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Outcome is the result of processing one decoded frame.
type Outcome struct {
	Identified bool // this frame authenticated the session
	Ingested   int  // positions accepted by the ingest call (len of batch)
	Acked      int  // responses written
	Close      bool // the connection must be closed
	Err        error
}

// Open registers a new session in the table.
func (p *Pipeline) Open(s *Session) {
	p.Table.Add(s)
	p.Metrics.For(s.Protocol).Accepted.Add(1)
	p.Metrics.Conn(s.Protocol, string(s.Transport), 1)
}

// Release closes the session, removes it from the table and marks the
// device offline when no other live session remains.
func (p *Pipeline) Release(s *Session, reason string) {
	s.Close(reason)
	if n := s.PendingReplies(); n > 0 {
		p.Metrics.For(s.Protocol).Dropped.Add(uint64(n))
		p.Metrics.Error(s.Protocol, KindDropped)
		p.Log.Warn("gateway session closed with undelivered queued commands", "protocol", s.Protocol, "commands", n, "reason", reason)
	}
	p.Table.Remove(s)
	p.Metrics.For(s.Protocol).Closed.Add(1)
	p.Metrics.Conn(s.Protocol, string(s.Transport), -1)
	if ref, ok := s.Device(); ok {
		if p.Table.Unbind(s, ref.DeviceID) {
			p.setStatus(ref, contracts.StatusOffline)
		}
	}
}

// Handle processes one decoded result for s: identification (resolve,
// quarantine, registration, status), ingestion through the bounded pool and
// protocol responses per AckPolicy.
func (p *Pipeline) Handle(ctx context.Context, s *Session, res *protocol.Result) (out Outcome) {
	if res == nil {
		return out
	}
	// OnConnect callbacks (offline command queue flush) run after this
	// frame's responses were written, like upstream onMessageEvent, so a
	// device never receives commands before its login ACK.
	defer func() {
		if out.Identified && !out.Close {
			if ref, ok := s.Device(); ok {
				p.fireConnect(ref)
			}
		}
	}()
	c := p.Metrics.For(s.Protocol)
	ident := res.Identify
	if ident == "" {
		if _, bound := s.Device(); !bound {
			for _, pos := range res.Positions {
				if pos.UniqueID != "" {
					ident = pos.UniqueID
					break
				}
			}
		}
	}
	if ident != "" {
		if _, bound := s.Device(); !bound || ident != s.Identity() {
			if err := p.identify(ctx, s, ident); err != nil {
				out.Err = err
				switch {
				case errors.Is(err, ErrResolve):
					// transient: keep the connection, withhold ACKs
				default:
					out.Close = true
				}
				if len(res.Responses) > 0 {
					c.AcksWithheld.Add(uint64(len(res.Responses)))
				}
				return out
			}
			out.Identified = true
		}
	}
	_, bound := s.Device()
	hasData := len(res.Positions)+len(res.CommandResults)+len(res.Media) > 0
	if !bound {
		if hasData {
			p.Metrics.Error(s.Protocol, KindNotIdent)
			out.Err = protocol.ErrNotIdentified
		}
		return out // no device session: upstream sends nothing either
	}
	write := func() {
		for _, r := range res.Responses {
			if err := p.write(ctx, s, r); err != nil {
				p.Metrics.Error(s.Protocol, KindWrite)
				out.Close = true
				out.Err = fmt.Errorf("gateway: write response: %w", err)
				return
			}
			out.Acked++
		}
	}
	if hasData {
		if res.AckPolicy == protocol.AckImmediate {
			write()
			if out.Close {
				return out
			}
		}
		err := p.ingest(ctx, s, res)
		if err != nil {
			if res.AckPolicy == protocol.AckAfterCommit {
				c.AcksWithheld.Add(uint64(len(res.Responses)))
			}
			switch {
			case errors.Is(err, contracts.ErrUnknownDevice):
				out.Err = ErrUnknown
				out.Close = true
			case errors.Is(err, contracts.ErrDeviceDisabled):
				out.Err = ErrDisabled
				out.Close = true
			default:
				out.Err = fmt.Errorf("%w: %w", ErrIngest, err)
			}
			return out
		}
		out.Ingested = len(res.Positions)
		if res.AckPolicy == protocol.AckAfterCommit {
			write()
		}
	} else if res.AckPolicy != protocol.AckNone {
		write()
	}
	if res.Close {
		out.Close = true
	}
	return out
}

func (p *Pipeline) write(ctx context.Context, s *Session, b []byte) error {
	if !s.CanWrite() {
		return nil // HTTP: the adapter writes the response
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.Cfg.WriteTimeout)
	defer cancel()
	if err := s.Write(wctx, b); err != nil {
		return err
	}
	c := p.Metrics.For(s.Protocol)
	c.AcksSent.Add(1)
	p.Metrics.Bytes(s.Protocol, Out, len(b))
	p.Capture.Record(Packet{Time: p.Now(), Protocol: s.Protocol, Transport: string(s.Transport), Direction: Out,
		Remote: addrString(s), UniqueID: s.Identity()}, b)
	return nil
}

func addrString(s *Session) string {
	if s.Remote == nil {
		return ""
	}
	return s.Remote.String()
}

func (p *Pipeline) ingest(ctx context.Context, s *Session, res *protocol.Result) error {
	if p.Ingestor == nil {
		return nil
	}
	batch := contracts.IngestBatch{Protocol: s.Protocol, UniqueID: s.Identity(), Remote: addrString(s),
		ReceivedAt: p.Now(), Result: res}
	start := time.Now()
	err := p.Pool.Do(ctx, func(jctx context.Context) error {
		ictx, cancel := context.WithTimeout(jctx, p.Cfg.IngestTimeout)
		defer cancel()
		_, err := p.Ingestor.Ingest(ictx, batch)
		return err
	})
	p.Metrics.Ingest(s.Protocol, time.Since(start), err, len(res.Positions))
	if err != nil && !errors.Is(err, context.Canceled) {
		p.Log.Warn("gateway ingest failed", "protocol", s.Protocol, "session", s.ID, "err", err)
	}
	return err
}

// validIdentifier rejects identifiers decoded from corrupt frames. They can
// never match a device, and PostgreSQL refuses NUL bytes and invalid UTF-8
// with an error that would otherwise look like a transient lookup failure.
func validIdentifier(uid string) bool {
	if !utf8.ValidString(uid) {
		return false
	}
	for _, r := range uid {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (p *Pipeline) identify(ctx context.Context, s *Session, uid string) error {
	c := p.Metrics.For(s.Protocol)
	if !validIdentifier(uid) {
		// not a quarantine strike: corruption must not block a shared IP
		p.Metrics.Error(s.Protocol, KindInvalidID)
		return ErrInvalidID
	}
	ip := RemoteIP(s.Remote)
	if blocked, _ := p.Quarantine.Blocked(s.Protocol, uid, ip); blocked {
		c.Quarantined.Add(1)
		p.Metrics.Error(s.Protocol, KindQuarantined)
		return ErrQuarantined
	}
	if s.State() == Accepted {
		_ = s.Transition(Identifying)
	}
	if p.Devices == nil {
		return p.authenticate(ctx, s, contracts.DeviceRef{UniqueID: uid, DeviceID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(uid))}, uid)
	}
	rctx, cancel := context.WithTimeout(ctx, p.Cfg.StatusTimeout)
	ref, err := p.Devices.ResolveUniqueID(rctx, uid)
	cancel()
	switch {
	case errors.Is(err, contracts.ErrUnknownDevice):
		return p.unknown(ctx, s, uid, ip)
	case errors.Is(err, contracts.ErrDeviceDisabled):
		p.Metrics.Error(s.Protocol, KindDisabled)
		return ErrDisabled
	case err != nil:
		p.Log.Warn("gateway device lookup failed", "protocol", s.Protocol, "err", err)
		return fmt.Errorf("%w: %w", ErrResolve, err)
	}
	if ref.Disabled || ref.Expired {
		p.Metrics.Error(s.Protocol, KindDisabled)
		return ErrDisabled
	}
	p.Quarantine.Succeed(s.Protocol, uid)
	return p.authenticate(ctx, s, ref, uid)
}

func (p *Pipeline) unknown(ctx context.Context, s *Session, uid, ip string) error {
	c := p.Metrics.For(s.Protocol)
	c.Unknown.Add(1)
	p.Metrics.Error(s.Protocol, KindUnknown)
	v := p.Quarantine.Fail(s.Protocol, uid, ip)
	if !v.Allowed {
		p.Metrics.Error(s.Protocol, KindRateLimited)
		return ErrRateLimited
	}
	if p.Unknowns != nil {
		a := UnknownAttempt{UniqueID: uid, Protocol: s.Protocol, Remote: addrString(s), At: p.Now()}
		if v.Quarantined {
			until := v.Until
			a.QuarantinedUntil = &until
		}
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.Cfg.StatusTimeout)
		if err := p.Unknowns.RecordUnknown(uctx, a); err != nil {
			p.Log.Warn("gateway unknown-device record failed", "protocol", s.Protocol, "err", err)
		}
		cancel()
	}
	if p.Cfg.RegisterUnknown && p.Cfg.DefaultTenant != uuid.Nil && p.Devices != nil && !v.Quarantined &&
		(p.Cfg.RegisterFilter == nil || p.Cfg.RegisterFilter.MatchString(uid)) {
		rctx, cancel := context.WithTimeout(ctx, p.Cfg.StatusTimeout)
		ref, err := p.Devices.RegisterUnknown(rctx, p.Cfg.DefaultTenant, uid, s.Protocol, "")
		cancel()
		if err == nil {
			p.Quarantine.Succeed(s.Protocol, uid)
			p.Log.Info("gateway registered unknown device", "protocol", s.Protocol, "deviceId", ref.DeviceID)
			return p.authenticate(ctx, s, ref, uid)
		}
		p.Log.Warn("gateway register unknown failed", "protocol", s.Protocol, "err", err)
	}
	if v.Quarantined {
		c.Quarantined.Add(1)
	}
	return ErrUnknown
}

func (p *Pipeline) authenticate(ctx context.Context, s *Session, ref contracts.DeviceRef, uid string) error {
	prev, had := s.bind(ref, uid)
	if had && prev.DeviceID != ref.DeviceID {
		if p.Table.Unbind(s, prev.DeviceID) {
			p.setStatus(prev, contracts.StatusOffline)
		}
	}
	if err := s.Transition(Authenticated); err != nil {
		return err
	}
	model := ""
	if p.Devices != nil && ref.TenantID != uuid.Nil {
		gctx, cancel := context.WithTimeout(ctx, p.Cfg.StatusTimeout)
		if info, err := p.Devices.Get(gctx, ref.TenantID, ref.DeviceID); err == nil {
			model = info.Model
		}
		cancel()
	}
	_ = s.WithProto(func(ps *protocol.Session) error {
		ps.UniqueID = uid
		if ps.Model == "" && model != "" {
			ps.Model = model
		}
		return nil
	})
	p.Table.Bind(s, ref.DeviceID)
	p.setStatus(ref, contracts.StatusOnline)
	return s.Transition(Active)
}

func (p *Pipeline) setStatus(ref contracts.DeviceRef, status string) {
	if p.Devices == nil || ref.TenantID == uuid.Nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.Cfg.StatusTimeout)
	defer cancel()
	if err := p.Devices.SetStatus(ctx, ref.TenantID, ref.DeviceID, status, p.Now()); err != nil {
		p.Log.Warn("gateway set device status failed", "status", status, "err", err)
	}
}

func (p *Pipeline) fireConnect(ref contracts.DeviceRef) {
	p.cbMu.RLock()
	cbs := append([]func(context.Context, contracts.DeviceRef){}, p.onConnect...)
	p.cbMu.RUnlock()
	for _, cb := range cbs {
		p.cbWG.Add(1)
		go func(cb func(context.Context, contracts.DeviceRef)) {
			defer p.cbWG.Done()
			defer func() {
				if r := recover(); r != nil {
					p.Log.Error("gateway OnConnect callback panic", "panic", fmt.Sprint(r))
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cb(ctx, ref)
		}(cb)
	}
}

// RecordIn captures an inbound frame.
func (p *Pipeline) RecordIn(s *Session, frame []byte, note string) {
	p.Metrics.Bytes(s.Protocol, In, len(frame))
	p.Capture.Record(Packet{Time: p.Now(), Protocol: s.Protocol, Transport: string(s.Transport), Direction: In,
		Remote: addrString(s), UniqueID: s.Identity(), Note: note}, frame)
}
