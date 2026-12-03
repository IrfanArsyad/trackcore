// Package tcp is the gateway TCP listener (TC-03-001, -004..-007, -011):
// one goroutine per connection with a bounded read buffer, read/write
// deadlines, identify and idle timeouts, adapter-driven framing of
// fragmented and coalesced data, serialized writes, connection limits and
// graceful drain. Frames are processed sequentially per connection through
// the shared session.Pipeline; while the ingest pool is saturated the
// connection stops reading (backpressure) instead of dropping data.
package tcp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"trackcore/internal/gateway/session"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// Config configures one protocol TCP listener.
type Config struct {
	Protocol string
	Address  string // host:port
	Adapter  protocol.Adapter
	// MaxFrame bounds a frame (min of gateway.maxFrameBytes and the adapter).
	MaxFrame int
	// ReadBuffer bounds buffered unframed bytes per connection.
	ReadBuffer      int
	IdleTimeout     time.Duration
	IdentifyTimeout time.Duration
	// FrameTimeout closes a connection whose frame stays incomplete over
	// several transmissions (see stallDetector); 0 disables the check.
	FrameTimeout time.Duration
	WriteTimeout time.Duration
	// MaxDecodeErrors closes a connection after this many consecutive
	// undecodable frames (default 16).
	MaxDecodeErrors int
	// Options are protocol options passed to protocol.Session.
	Options map[string]string
	// TLS enables device TLS when non-nil.
	TLS *tls.Config
}

// Server is a running TCP listener.
type Server struct {
	cfg      Config
	manifest protocol.Manifest
	p        *session.Pipeline
	ln       net.Listener

	ctx      context.Context // canceled on forced shutdown
	cancel   context.CancelFunc
	draining atomic.Bool

	mu    sync.Mutex
	conns map[*conn]struct{}
	wg    sync.WaitGroup
	acc   sync.WaitGroup
}

type conn struct {
	nc   net.Conn
	sess *session.Session
}

// BindError reports a listener that could not bind.
type BindError struct {
	Protocol  string
	Transport string
	Address   string
	Err       error
}

func (e *BindError) Error() string {
	return fmt.Sprintf("gateway: %s %s listener cannot bind %s: %v", e.Protocol, e.Transport, e.Address, e.Err)
}
func (e *BindError) Unwrap() error { return e.Err }

// Listen binds the address and starts accepting connections.
func Listen(cfg Config, p *session.Pipeline) (*Server, error) {
	if cfg.Adapter == nil {
		return nil, errors.New("tcp: adapter required")
	}
	m := cfg.Adapter.Manifest()
	if cfg.MaxFrame <= 0 || (m.MaxFrame > 0 && m.MaxFrame < cfg.MaxFrame) {
		cfg.MaxFrame = m.MaxFrame
	}
	if cfg.MaxFrame <= 0 {
		cfg.MaxFrame = 64 << 10
	}
	if cfg.ReadBuffer < cfg.MaxFrame {
		cfg.ReadBuffer = cfg.MaxFrame
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 10 * time.Minute
	}
	if cfg.IdentifyTimeout <= 0 {
		cfg.IdentifyTimeout = 2 * time.Minute
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.MaxDecodeErrors <= 0 {
		cfg.MaxDecodeErrors = 16
	}
	ln, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, &BindError{Protocol: cfg.Protocol, Transport: "tcp", Address: cfg.Address, Err: err}
	}
	if cfg.TLS != nil {
		ln = tls.NewListener(ln, cfg.TLS)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, manifest: m, p: p, ln: ln, ctx: ctx, cancel: cancel, conns: map[*conn]struct{}{}}
	s.acc.Add(1)
	go s.accept()
	return s, nil
}

// Addr returns the bound address.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Connections returns the number of open connections.
func (s *Server) Connections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

func (s *Server) accept() {
	defer s.acc.Done()
	var backoff time.Duration
	for {
		nc, err := s.ln.Accept()
		if err != nil {
			if s.draining.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			// transient accept errors (EMFILE...): back off
			if backoff == 0 {
				backoff = 5 * time.Millisecond
			} else if backoff < time.Second {
				backoff *= 2
			}
			s.p.Log.Warn("gateway accept failed", "protocol", s.cfg.Protocol, "err", err)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		s.admit(nc)
	}
}

func (s *Server) admit(nc net.Conn) {
	ip := session.RemoteIP(nc.RemoteAddr())
	c := s.p.Metrics.For(s.cfg.Protocol)
	if s.p.Quarantine.IPBlocked(ip) {
		c.Rejected.Add(1)
		c.Quarantined.Add(1)
		s.p.Metrics.Error(s.cfg.Protocol, session.KindQuarantined)
		_ = nc.Close()
		return
	}
	release, err := s.p.Limiter.Acquire(ip)
	if err != nil {
		c.Rejected.Add(1)
		s.p.Metrics.Error(s.cfg.Protocol, session.KindLimit)
		_ = nc.Close()
		return
	}
	if s.draining.Load() {
		release()
		_ = nc.Close()
		return
	}
	cn := &conn{nc: nc}
	cn.sess = session.New(session.Options{ID: s.p.Table.NextID(), Protocol: s.cfg.Protocol, Transport: protocol.TCP,
		Remote: nc.RemoteAddr(), Adapter: s.cfg.Adapter, Manifest: s.manifest, Options: s.cfg.Options,
		Writer: &writer{nc: nc, timeout: s.cfg.WriteTimeout}, Now: s.p.Now})
	s.mu.Lock()
	s.conns[cn] = struct{}{}
	s.wg.Add(1)
	s.mu.Unlock()
	s.p.Open(cn.sess)
	go func() {
		defer s.wg.Done()
		defer release()
		reason := s.serve(cn)
		s.p.Release(cn.sess, reason)
		s.mu.Lock()
		delete(s.conns, cn)
		s.mu.Unlock()
	}()
}

// writer is the serialized TCP writer (the session holds the mutex).
type writer struct {
	nc      net.Conn
	timeout time.Duration
}

func (w *writer) Write(ctx context.Context, b []byte) error {
	deadline := time.Now().Add(w.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := w.nc.SetWriteDeadline(deadline); err != nil {
		return err
	}
	for len(b) > 0 {
		n, err := w.nc.Write(b)
		if err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func (w *writer) Close() error { return w.nc.Close() }

const initialBuffer = 2048

// serve runs the connection read loop and returns the close reason.
func (s *Server) serve(c *conn) string {
	sess := c.sess
	counters := s.p.Metrics.For(s.cfg.Protocol)
	idle := s.cfg.IdleTimeout
	if mi := s.manifest.IdleTimeout; mi > 0 {
		idle = mi
	}
	identifyBy := time.Now().Add(s.cfg.IdentifyTimeout)
	bufCap := initialBuffer
	if bufCap > s.cfg.ReadBuffer {
		bufCap = s.cfg.ReadBuffer
	}
	buf := make([]byte, 0, bufCap)
	decodeErrors := 0
	lastActivity := time.Now()
	stall := newStallDetector(s.cfg.FrameTimeout)
	for {
		if s.draining.Load() {
			return "drain"
		}
		_, bound := sess.Device()
		deadline := time.Now().Add(idle)
		if !bound && identifyBy.Before(deadline) {
			deadline = identifyBy
		}
		if err := c.nc.SetReadDeadline(deadline); err != nil {
			return "deadline: " + err.Error()
		}
		if len(buf) == cap(buf) {
			if cap(buf) >= s.cfg.ReadBuffer {
				counters.FramesFailed.Add(1)
				s.p.Metrics.Error(s.cfg.Protocol, session.KindTooLarge)
				return "read buffer exhausted"
			}
			nc := cap(buf) * 2
			if nc > s.cfg.ReadBuffer {
				nc = s.cfg.ReadBuffer
			}
			grown := make([]byte, len(buf), nc)
			copy(grown, buf)
			buf = grown
		}
		n, rerr := c.nc.Read(buf[len(buf):cap(buf)])
		if n > 0 {
			buf = buf[:len(buf)+n]
			lastActivity = time.Now()
			sess.Touch(s.p.Now())
			var reason string
			received := len(buf)
			buf, decodeErrors, reason = s.process(c, buf, decodeErrors)
			if reason != "" {
				return reason
			}
			// process may block on ingest backpressure: use the arrival time
			if stall.observe(lastActivity, len(buf), len(buf) < received) {
				counters.FrameTimeouts.Add(1)
				s.p.Metrics.Frame(s.cfg.Protocol, "error")
				s.p.Metrics.Error(s.cfg.Protocol, session.KindFrameTimeout)
				s.p.RecordIn(sess, buf, "frame timeout: incomplete frame")
				sess.CountError()
				return "frame timeout"
			}
		}
		if rerr != nil {
			var ne net.Error
			switch {
			case errors.As(rerr, &ne) && ne.Timeout():
				if s.draining.Load() {
					return "drain"
				}
				if _, bound := sess.Device(); !bound && !time.Now().Before(identifyBy) {
					counters.IdentTimeouts.Add(1)
					s.p.Metrics.Error(s.cfg.Protocol, session.KindIdentTimeout)
					return "identify timeout"
				}
				if time.Since(lastActivity) >= idle {
					counters.IdleTimeouts.Add(1)
					s.p.Metrics.Error(s.cfg.Protocol, session.KindIdle)
					return "idle timeout"
				}
				continue
			case errors.Is(rerr, io.EOF):
				return "eof"
			default:
				return "read: " + rerr.Error()
			}
		}
	}
}

// process frames and handles every complete frame in buf, returning the
// remaining bytes (compacted to the buffer start) and a close reason.
func (s *Server) process(c *conn, buf []byte, decodeErrors int) ([]byte, int, string) {
	sess := c.sess
	consumed := 0
	for consumed < len(buf) {
		var (
			n, skip int
			ferr    error
			res     *protocol.Result
			derr    error
		)
		chunk := buf[consumed:]
		_ = sess.WithProto(func(ps *protocol.Session) error {
			n, skip, ferr = framing.Next(s.cfg.Adapter, chunk, ps, s.cfg.MaxFrame)
			if ferr == nil && skip == 0 {
				res, derr = decodeSafe(s.cfg.Adapter, chunk[:n], ps)
			}
			return nil
		})
		if errors.Is(ferr, protocol.ErrNeedMore) {
			break
		}
		if ferr != nil {
			s.p.Metrics.Frame(s.cfg.Protocol, "error")
			kind := session.KindFrame
			if errors.Is(ferr, protocol.ErrFrameTooLarge) {
				kind = session.KindTooLarge
			}
			s.p.Metrics.Error(s.cfg.Protocol, kind)
			s.p.RecordIn(sess, chunk, "frame error: "+ferr.Error())
			sess.CountError()
			return compact(buf, consumed), decodeErrors, "frame: " + ferr.Error()
		}
		if skip > 0 {
			consumed += skip
			continue
		}
		frame := chunk[:n]
		consumed += n
		sess.CountIn(n, 1)
		if derr != nil {
			if errors.Is(derr, protocol.ErrNotIdentified) {
				s.p.Metrics.Frame(s.cfg.Protocol, "not_identified")
				s.p.Metrics.Error(s.cfg.Protocol, session.KindNotIdent)
				s.p.RecordIn(sess, frame, "not identified")
				continue
			}
			decodeErrors++
			sess.CountError()
			s.p.Metrics.Frame(s.cfg.Protocol, "error")
			s.p.Metrics.Error(s.cfg.Protocol, session.KindDecode)
			s.p.RecordIn(sess, frame, "decode error: "+derr.Error())
			if decodeErrors >= s.cfg.MaxDecodeErrors {
				return compact(buf, consumed), decodeErrors, "too many decode errors"
			}
			continue
		}
		decodeErrors = 0
		s.p.Metrics.Frame(s.cfg.Protocol, "ok")
		s.p.RecordIn(sess, frame, "")
		out := s.p.Handle(s.ctx, sess, res)
		if out.Close {
			reason := "closed by pipeline"
			if out.Err != nil {
				reason = out.Err.Error()
			}
			return compact(buf, consumed), decodeErrors, reason
		}
	}
	return compact(buf, consumed), decodeErrors, ""
}

func compact(buf []byte, consumed int) []byte {
	if consumed == 0 {
		return buf
	}
	n := copy(buf, buf[consumed:])
	return buf[:n]
}

func decodeSafe(a protocol.Adapter, frame []byte, ps *protocol.Session) (res *protocol.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, fmt.Errorf("%w: decoder panic: %v", protocol.ErrInvalidFrame, r)
		}
	}()
	return a.Decode(frame, ps)
}

// Shutdown stops accepting, lets connections finish the frame being
// processed (in-flight ingest and ACK) until ctx ends, then closes them.
func (s *Server) Shutdown(ctx context.Context) error {
	s.draining.Store(true)
	_ = s.ln.Close()
	s.acc.Wait()
	s.mu.Lock()
	for c := range s.conns {
		_ = c.nc.SetReadDeadline(time.Now()) // wake blocked readers
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
		s.cancel() // abort in-flight ingest
		s.mu.Lock()
		for c := range s.conns {
			_ = c.nc.Close()
		}
		s.mu.Unlock()
		<-done
	}
	s.cancel()
	return err
}
