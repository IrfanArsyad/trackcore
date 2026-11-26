// Package http is the gateway HTTP device-ingestion listener (TC-03-003):
// one net/http server per HTTP protocol port (e.g. OsmAnd 5055) with
// optional TLS, bounded bodies and headers, read/write timeouts, per-IP
// concurrency limits and graceful shutdown. Requests are decoded by the
// protocol.HTTPAdapter, processed by the shared session.Pipeline and
// answered by the adapter's RespondHTTP: identification failures wrap
// protocol.ErrNotIdentified (4xx), ingest failures do not (5xx, the client
// retries). Devices are tracked as sessions keyed by identifier with an
// inactivity TTL so status/online semantics match stream transports.
package http

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	"sync"
	"sync/atomic"
	"time"

	"trackcore/internal/gateway/session"
	"trackcore/internal/gateway/tcp"
	"trackcore/internal/protocol"
)

// Config configures one HTTP ingestion listener.
type Config struct {
	Protocol     string
	Address      string
	Adapter      protocol.HTTPAdapter
	MaxBody      int64 // bound per request body (min of maxFrameBytes and adapter MaxFrame)
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTTL      time.Duration // device session expiry (gateway.udpPeerTtl)
	MaxSessions  int           // tracked device sessions (gateway.udpMaxPeers)
	CaptureBytes int           // body bytes kept for capture
	Options      map[string]string
	// TLS enables HTTPS when non-nil.
	TLS *tls.Config
}

// Server is a running HTTP ingestion listener.
type Server struct {
	cfg      Config
	manifest protocol.Manifest
	p        *session.Pipeline
	srv      *stdhttp.Server
	ln       net.Listener

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	sessions map[string]*entry
	stop     chan struct{}
	wg       sync.WaitGroup
	served   sync.WaitGroup

	rejected atomic.Uint64
}

type entry struct {
	sess *session.Session
	last atomic.Int64
}

// Listen binds and serves.
func Listen(cfg Config, p *session.Pipeline) (*Server, error) {
	if cfg.Adapter == nil {
		return nil, errors.New("http: adapter required")
	}
	m := cfg.Adapter.Manifest()
	if cfg.MaxBody <= 0 || (m.MaxFrame > 0 && int64(m.MaxFrame) < cfg.MaxBody) {
		cfg.MaxBody = int64(m.MaxFrame)
	}
	if cfg.MaxBody <= 0 {
		cfg.MaxBody = 64 << 10
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = 30 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 30 * time.Second
	}
	if cfg.IdleTTL <= 0 {
		cfg.IdleTTL = 5 * time.Minute
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = 50000
	}
	if cfg.CaptureBytes <= 0 {
		cfg.CaptureBytes = 1024
	}
	ln, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, &tcp.BindError{Protocol: cfg.Protocol, Transport: "http", Address: cfg.Address, Err: err}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, manifest: m, p: p, ln: ln, ctx: ctx, cancel: cancel, sessions: map[string]*entry{},
		stop: make(chan struct{})}
	s.srv = &stdhttp.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		TLSConfig:         cfg.TLS,
		ErrorLog:          nil,
	}
	serveLn := ln
	if cfg.TLS != nil {
		serveLn = tls.NewListener(ln, cfg.TLS)
	}
	s.served.Add(1)
	go func() {
		defer s.served.Done()
		if err := s.srv.Serve(serveLn); err != nil && !errors.Is(err, stdhttp.ErrServerClosed) {
			p.Log.Warn("gateway http listener stopped", "protocol", cfg.Protocol, "err", err)
		}
	}()
	s.wg.Add(1)
	go s.janitor()
	return s, nil
}

// Addr returns the bound address.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Sessions returns the number of tracked device sessions.
func (s *Server) Sessions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

type limitedTee struct {
	r   io.Reader
	buf *bytes.Buffer
	max int
}

func (t *limitedTee) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 && t.buf.Len() < t.max {
		room := t.max - t.buf.Len()
		if room > n {
			room = n
		}
		t.buf.Write(p[:room])
	}
	return n, err
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	counters := s.p.Metrics.For(s.cfg.Protocol)
	remote := remoteAddr(r)
	ip := session.RemoteIP(remote)
	if s.p.Quarantine.IPBlocked(ip) {
		counters.Rejected.Add(1)
		counters.Quarantined.Add(1)
		s.p.Metrics.Error(s.cfg.Protocol, session.KindQuarantined)
		s.cfg.Adapter.RespondHTTP(w, nil, session.ErrQuarantined)
		return
	}
	release, err := s.p.Limiter.Acquire(ip)
	if err != nil {
		counters.Rejected.Add(1)
		s.rejected.Add(1)
		s.p.Metrics.Error(s.cfg.Protocol, session.KindLimit)
		w.Header().Set("Retry-After", "5")
		stdhttp.Error(w, "too many connections", stdhttp.StatusTooManyRequests)
		return
	}
	defer release()
	var captured bytes.Buffer
	r.Body = stdhttp.MaxBytesReader(w, r.Body, s.cfg.MaxBody)
	r.Body = struct {
		io.Reader
		io.Closer
	}{&limitedTee{r: r.Body, buf: &captured, max: s.cfg.CaptureBytes}, r.Body}

	ps := protocol.NewSession(s.cfg.Protocol, protocol.HTTP, remote)
	ps.Now = s.p.Now
	if len(s.cfg.Options) > 0 {
		ps.Options = make(map[string]string, len(s.cfg.Options))
		for k, v := range s.cfg.Options {
			ps.Options[k] = v
		}
	}
	res, derr := decodeSafe(s.cfg.Adapter, r, ps)
	raw := []byte(r.Method + " " + r.URL.RequestURI() + "\n")
	raw = append(raw, captured.Bytes()...)
	var mbe *stdhttp.MaxBytesError
	if errors.As(derr, &mbe) {
		derr = fmt.Errorf("%w: body exceeds %d bytes", protocol.ErrFrameTooLarge, s.cfg.MaxBody)
	}
	if derr != nil {
		pseudo := s.pseudo(remote)
		if errors.Is(derr, protocol.ErrNotIdentified) {
			s.p.Metrics.Frame(s.cfg.Protocol, "not_identified")
		} else {
			s.p.Metrics.Frame(s.cfg.Protocol, "error")
			s.p.Metrics.Error(s.cfg.Protocol, session.KindDecode)
		}
		s.p.RecordIn(pseudo, raw, "decode error: "+derr.Error())
		s.cfg.Adapter.RespondHTTP(w, nil, derr)
		return
	}
	uid := ""
	if res != nil {
		uid = res.Identify
		if uid == "" {
			for _, p := range res.Positions {
				if p.UniqueID != "" {
					uid = p.UniqueID
					break
				}
			}
		}
	}
	if uid == "" {
		s.p.Metrics.Frame(s.cfg.Protocol, "not_identified")
		s.p.RecordIn(s.pseudo(remote), raw, "not identified")
		s.cfg.Adapter.RespondHTTP(w, res, protocol.ErrNotIdentified)
		return
	}
	sess, ok := s.session(uid, remote)
	if !ok {
		counters.Rejected.Add(1)
		counters.Dropped.Add(1)
		s.p.Metrics.Error(s.cfg.Protocol, session.KindLimit)
		w.Header().Set("Retry-After", "5")
		stdhttp.Error(w, "too many devices", stdhttp.StatusServiceUnavailable)
		return
	}
	sess.Touch(s.p.Now())
	sess.CountIn(len(raw), 1)
	s.p.Metrics.Frame(s.cfg.Protocol, "ok")
	s.p.RecordIn(sess, raw, "")
	out := s.p.Handle(s.ctx, sess, res)
	if out.Close {
		s.drop(uid, sess, "closed by pipeline")
	} else if out.Err == nil && res != nil {
		// deliver at most one queued command per accepted request
		if reply := sess.TakeReply(); reply != nil {
			res.Reply = reply
			s.p.Metrics.Bytes(s.cfg.Protocol, session.Out, len(reply))
			s.p.Capture.Record(session.Packet{Time: s.p.Now(), Protocol: s.cfg.Protocol, Transport: string(protocol.HTTP),
				Direction: session.Out, Remote: remote.String(), UniqueID: sess.Identity(), Note: "queued command"}, reply)
		}
	}
	s.cfg.Adapter.RespondHTTP(w, res, out.Err)
}

func decodeSafe(a protocol.HTTPAdapter, r *stdhttp.Request, ps *protocol.Session) (res *protocol.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			res, err = nil, fmt.Errorf("%w: decoder panic: %v", protocol.ErrInvalidFrame, p)
		}
	}()
	return a.DecodeHTTP(r, ps)
}

func remoteAddr(r *stdhttp.Request) net.Addr {
	if a, err := net.ResolveTCPAddr("tcp", r.RemoteAddr); err == nil {
		return a
	}
	return &net.TCPAddr{}
}

// pseudo returns a throw-away session for capture of unidentified requests.
func (s *Server) pseudo(remote net.Addr) *session.Session {
	return session.New(session.Options{Protocol: s.cfg.Protocol, Transport: protocol.HTTP, Remote: remote, Manifest: s.manifest, Now: s.p.Now})
}

// session returns the device session for uid (created on first request).
func (s *Server) session(uid string, remote net.Addr) (*session.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.sessions[uid]; e != nil {
		st := e.sess.State()
		if st != session.Closing && st != session.Closed {
			e.last.Store(time.Now().UnixNano())
			return e.sess, true
		}
		delete(s.sessions, uid)
	}
	if len(s.sessions) >= s.cfg.MaxSessions {
		return nil, false
	}
	sess := session.New(session.Options{ID: s.p.Table.NextID(), Protocol: s.cfg.Protocol, Transport: protocol.HTTP,
		Remote: remote, HTTPAdapter: s.cfg.Adapter, Manifest: s.manifest, Options: s.cfg.Options, Now: s.p.Now})
	e := &entry{sess: sess}
	e.last.Store(time.Now().UnixNano())
	s.sessions[uid] = e
	s.p.Open(sess)
	return sess, true
}

func (s *Server) drop(uid string, sess *session.Session, reason string) {
	s.mu.Lock()
	if e := s.sessions[uid]; e != nil && e.sess == sess {
		delete(s.sessions, uid)
	}
	s.mu.Unlock()
	s.p.Release(sess, reason)
}

func (s *Server) janitor() {
	defer s.wg.Done()
	every := s.cfg.IdleTTL / 4
	if every < 50*time.Millisecond {
		every = 50 * time.Millisecond
	}
	if every > 30*time.Second {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case now := <-t.C:
			type exp struct {
				uid  string
				sess *session.Session
			}
			var expired []exp
			s.mu.Lock()
			for uid, e := range s.sessions {
				if now.Sub(time.Unix(0, e.last.Load())) >= s.cfg.IdleTTL {
					expired = append(expired, exp{uid, e.sess})
					delete(s.sessions, uid)
				}
			}
			s.mu.Unlock()
			for _, x := range expired {
				s.p.Release(x.sess, "http session expired")
			}
		}
	}
}

// Shutdown stops accepting requests, waits for in-flight requests (bounded
// by ctx) and releases all device sessions.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.srv.Shutdown(ctx)
	if err != nil {
		s.cancel()
		_ = s.srv.Close()
	}
	s.served.Wait()
	s.cancel()
	close(s.stop)
	s.wg.Wait()
	s.mu.Lock()
	all := make([]*entry, 0, len(s.sessions))
	for uid, e := range s.sessions {
		all = append(all, e)
		delete(s.sessions, uid)
	}
	s.mu.Unlock()
	for _, e := range all {
		s.p.Release(e.sess, "drain")
	}
	return err
}
