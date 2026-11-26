// Package udp is the gateway UDP listener (TC-03-002). Each remote address
// is a peer with its own session (protocol state, device identity) kept in a
// bounded table (gateway.udpMaxPeers) and expired after gateway.udpPeerTtl
// of inactivity (device -> offline when it was the last session). Datagrams
// are decoded whole and processed in arrival order per peer by an
// on-demand worker; per-peer inboxes are bounded and overflow is counted
// (a datagram that is dropped is never ACKed, so the device retransmits).
package udp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"trackcore/internal/gateway/session"
	"trackcore/internal/gateway/tcp"
	"trackcore/internal/protocol"
)

// Config configures one protocol UDP listener.
type Config struct {
	Protocol     string
	Address      string
	Adapter      protocol.Adapter
	MaxDatagram  int           // bound per datagram (min of maxFrameBytes, adapter, 65507)
	PeerTTL      time.Duration // gateway.udpPeerTtl
	MaxPeers     int           // gateway.udpMaxPeers
	Inbox        int           // per-peer queued datagrams (default 32)
	WriteTimeout time.Duration
	Options      map[string]string
}

// Server is a running UDP listener.
type Server struct {
	cfg      Config
	manifest protocol.Manifest
	p        *session.Pipeline
	pc       net.PacketConn

	ctx      context.Context
	cancel   context.CancelFunc
	draining atomic.Bool

	mu    sync.Mutex
	peers map[string]*peer

	rd      sync.WaitGroup // reader
	wg      sync.WaitGroup // janitor
	workers sync.WaitGroup

	dropped   atomic.Uint64
	rejected  atomic.Uint64
	expired   atomic.Uint64
	oversized atomic.Uint64
}

type peer struct {
	key     string
	addr    net.Addr
	sess    *session.Session
	inbox   chan []byte
	running atomic.Bool
	last    atomic.Int64
	closed  atomic.Bool
}

// Listen binds and starts serving.
func Listen(cfg Config, p *session.Pipeline) (*Server, error) {
	if cfg.Adapter == nil {
		return nil, errors.New("udp: adapter required")
	}
	m := cfg.Adapter.Manifest()
	const maxUDP = 65507
	if cfg.MaxDatagram <= 0 || cfg.MaxDatagram > maxUDP {
		cfg.MaxDatagram = maxUDP
	}
	if m.MaxFrame > 0 && m.MaxFrame < cfg.MaxDatagram {
		cfg.MaxDatagram = m.MaxFrame
	}
	if cfg.PeerTTL <= 0 {
		cfg.PeerTTL = 5 * time.Minute
	}
	if cfg.MaxPeers <= 0 {
		cfg.MaxPeers = 50000
	}
	if cfg.Inbox <= 0 {
		cfg.Inbox = 32
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	pc, err := net.ListenPacket("udp", cfg.Address)
	if err != nil {
		return nil, &tcp.BindError{Protocol: cfg.Protocol, Transport: "udp", Address: cfg.Address, Err: err}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{cfg: cfg, manifest: m, p: p, pc: pc, ctx: ctx, cancel: cancel, peers: map[string]*peer{}}
	s.rd.Add(1)
	s.wg.Add(1)
	go s.read()
	go s.janitor()
	return s, nil
}

// Addr returns the bound address.
func (s *Server) Addr() net.Addr { return s.pc.LocalAddr() }

// Stats is the UDP admin view.
type Stats struct {
	Peers     int    `json:"peers"`
	MaxPeers  int    `json:"maxPeers"`
	Dropped   uint64 `json:"dropped"`
	Rejected  uint64 `json:"rejectedPeers"`
	Expired   uint64 `json:"expiredPeers"`
	Oversized uint64 `json:"oversized"`
}

// Stats returns counters.
func (s *Server) Stats() Stats {
	s.mu.Lock()
	n := len(s.peers)
	s.mu.Unlock()
	return Stats{Peers: n, MaxPeers: s.cfg.MaxPeers, Dropped: s.dropped.Load(), Rejected: s.rejected.Load(),
		Expired: s.expired.Load(), Oversized: s.oversized.Load()}
}

func (s *Server) read() {
	defer s.rd.Done()
	buf := make([]byte, 65536)
	counters := s.p.Metrics.For(s.cfg.Protocol)
	for {
		n, addr, err := s.pc.ReadFrom(buf)
		if err != nil {
			if s.draining.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			s.p.Log.Warn("gateway udp read failed", "protocol", s.cfg.Protocol, "err", err)
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if n == 0 {
			continue
		}
		if n > s.cfg.MaxDatagram {
			s.oversized.Add(1)
			counters.Dropped.Add(1)
			s.p.Metrics.Error(s.cfg.Protocol, session.KindTooLarge)
			continue
		}
		ip := session.RemoteIP(addr)
		if s.p.Quarantine.IPBlocked(ip) {
			counters.Quarantined.Add(1)
			s.p.Metrics.Error(s.cfg.Protocol, session.KindQuarantined)
			continue
		}
		pr := s.peer(addr)
		if pr == nil {
			s.rejected.Add(1)
			counters.Rejected.Add(1)
			counters.Dropped.Add(1)
			s.p.Metrics.Error(s.cfg.Protocol, session.KindLimit)
			continue
		}
		data := append([]byte(nil), buf[:n]...)
		pr.last.Store(time.Now().UnixNano())
		select {
		case pr.inbox <- data:
			s.kick(pr)
		default:
			s.dropped.Add(1)
			counters.Dropped.Add(1)
			s.p.Metrics.Error(s.cfg.Protocol, session.KindDropped)
		}
	}
}

// peer returns or creates the peer for addr (nil when the table is full).
func (s *Server) peer(addr net.Addr) *peer {
	key := addr.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if pr := s.peers[key]; pr != nil && !pr.closed.Load() {
		return pr
	}
	if len(s.peers) >= s.cfg.MaxPeers {
		s.sweepLocked(time.Now())
		if len(s.peers) >= s.cfg.MaxPeers {
			return nil
		}
	}
	if s.draining.Load() {
		return nil
	}
	ua := addr
	pr := &peer{key: key, addr: ua, inbox: make(chan []byte, s.cfg.Inbox)}
	pr.sess = session.New(session.Options{ID: s.p.Table.NextID(), Protocol: s.cfg.Protocol, Transport: protocol.UDP,
		Remote: ua, Adapter: s.cfg.Adapter, Manifest: s.manifest, Options: s.cfg.Options,
		Writer: &writer{pc: s.pc, addr: ua, timeout: s.cfg.WriteTimeout}, Now: s.p.Now})
	pr.last.Store(time.Now().UnixNano())
	s.peers[key] = pr
	s.p.Open(pr.sess)
	return pr
}

// kick starts the peer worker when idle.
func (s *Server) kick(pr *peer) {
	if !pr.running.CompareAndSwap(false, true) {
		return
	}
	s.workers.Add(1)
	go s.work(pr)
}

func (s *Server) work(pr *peer) {
	defer s.workers.Done()
	for {
		select {
		case data := <-pr.inbox:
			if pr.closed.Load() {
				continue
			}
			if reason := s.handle(pr, data); reason != "" {
				s.closePeer(pr, reason)
			}
		default:
			pr.running.Store(false)
			// a datagram may have arrived between the empty check and the flag reset
			if len(pr.inbox) > 0 && pr.running.CompareAndSwap(false, true) {
				continue
			}
			return
		}
	}
}

func (s *Server) handle(pr *peer, data []byte) string {
	sess := pr.sess
	sess.Touch(s.p.Now())
	sess.CountIn(len(data), 1)
	var res *protocol.Result
	var derr error
	_ = sess.WithProto(func(ps *protocol.Session) error {
		res, derr = decodeSafe(s.cfg.Adapter, data, ps)
		return nil
	})
	if derr != nil {
		if errors.Is(derr, protocol.ErrNotIdentified) {
			s.p.Metrics.Frame(s.cfg.Protocol, "not_identified")
			s.p.RecordIn(sess, data, "not identified")
			return ""
		}
		sess.CountError()
		s.p.Metrics.Frame(s.cfg.Protocol, "error")
		s.p.Metrics.Error(s.cfg.Protocol, session.KindDecode)
		s.p.RecordIn(sess, data, "decode error: "+derr.Error())
		return ""
	}
	s.p.Metrics.Frame(s.cfg.Protocol, "ok")
	s.p.RecordIn(sess, data, "")
	out := s.p.Handle(s.ctx, sess, res)
	if out.Close {
		if out.Err != nil {
			return out.Err.Error()
		}
		return "closed by pipeline"
	}
	return ""
}

func decodeSafe(a protocol.Adapter, frame []byte, ps *protocol.Session) (res *protocol.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, fmt.Errorf("%w: decoder panic: %v", protocol.ErrInvalidFrame, r)
		}
	}()
	return a.Decode(frame, ps)
}

func (s *Server) closePeer(pr *peer, reason string) {
	if !pr.closed.CompareAndSwap(false, true) {
		return
	}
	s.mu.Lock()
	if s.peers[pr.key] == pr {
		delete(s.peers, pr.key)
	}
	s.mu.Unlock()
	s.p.Release(pr.sess, reason)
}

func (s *Server) janitor() {
	defer s.wg.Done()
	every := s.cfg.PeerTTL / 4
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
		case <-s.ctx.Done():
			return
		case now := <-t.C:
			s.mu.Lock()
			expired := s.expiredLocked(now)
			s.mu.Unlock()
			for _, pr := range expired {
				s.expired.Add(1)
				s.closePeer(pr, "udp peer expired")
			}
		}
	}
}

func (s *Server) expiredLocked(now time.Time) []*peer {
	var out []*peer
	for _, pr := range s.peers {
		if now.Sub(time.Unix(0, pr.last.Load())) >= s.cfg.PeerTTL && !pr.running.Load() {
			out = append(out, pr)
		}
	}
	return out
}

// sweepLocked expires idle peers synchronously (table full).
func (s *Server) sweepLocked(now time.Time) {
	for _, pr := range s.expiredLocked(now) {
		if pr.closed.CompareAndSwap(false, true) {
			delete(s.peers, pr.key)
			s.expired.Add(1)
			go s.p.Release(pr.sess, "udp peer expired")
		}
	}
}

// writer sends datagrams to one peer.
type writer struct {
	pc      net.PacketConn
	addr    net.Addr
	timeout time.Duration
}

func (w *writer) Write(_ context.Context, b []byte) error {
	_, err := w.pc.WriteTo(b, w.addr)
	return err
}

func (w *writer) Close() error { return nil }

// Shutdown stops reading, lets peer workers finish queued datagrams within
// ctx and releases all peers.
func (s *Server) Shutdown(ctx context.Context) error {
	s.draining.Store(true)
	_ = s.pc.SetReadDeadline(time.Now())
	s.rd.Wait() // no new datagrams (and no new workers) after this point
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
		s.cancel()
		<-done
	}
	s.cancel()
	_ = s.pc.Close()
	s.wg.Wait()
	s.mu.Lock()
	peers := make([]*peer, 0, len(s.peers))
	for _, pr := range s.peers {
		peers = append(peers, pr)
	}
	s.mu.Unlock()
	for _, pr := range peers {
		s.closePeer(pr, "drain")
	}
	return err
}
