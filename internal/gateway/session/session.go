// Package session holds the gateway's per-connection state machine and the
// shared runtime used by the TCP, UDP and HTTP listeners: live session table
// (device -> sessions), connection limits, the bounded ingest worker pool,
// unknown-device quarantine, raw packet capture and the processing pipeline
// (identify -> authenticate -> ingest -> ACK).
//
// Lifecycle (docs/04-HLD-LLD.md): accepted -> identifying -> authenticated
// -> active -> closing (-> closed). Each connection has a bounded buffer,
// deadlines, its protocol state, the device identity and serialized writes.
package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// State is a session lifecycle state.
type State int32

const (
	Accepted State = iota
	Identifying
	Authenticated
	Active
	Closing
	Closed
)

var stateNames = [...]string{"accepted", "identifying", "authenticated", "active", "closing", "closed"}

func (s State) String() string {
	if s < 0 || int(s) >= len(stateNames) {
		return fmt.Sprintf("state(%d)", int(s))
	}
	return stateNames[s]
}

// MarshalText renders the state name in JSON.
func (s State) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// allowed lists legal transitions. Active -> Authenticated covers a device
// re-identifying with a different identifier on the same connection.
var allowed = map[State][]State{
	Accepted:      {Identifying, Closing},
	Identifying:   {Authenticated, Closing},
	Authenticated: {Active, Closing},
	Active:        {Authenticated, Closing},
	Closing:       {Closed},
}

// ErrTransition is returned for an illegal state change.
var ErrTransition = errors.New("session: illegal state transition")

// CanTransition reports whether from -> to is legal.
func CanTransition(from, to State) bool {
	for _, s := range allowed[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Writer writes bytes to the device (TCP connection, UDP peer). Writes are
// serialized by the session.
type Writer interface {
	Write(ctx context.Context, b []byte) error
	Close() error
}

// Session is one TCP connection, UDP peer or HTTP device context.
type Session struct {
	ID          uint64
	Protocol    string
	Transport   protocol.Transport
	Remote      net.Addr
	ConnectedAt time.Time

	adapter  protocol.Adapter // nil for HTTP sessions
	httpA    protocol.HTTPAdapter
	manifest protocol.Manifest

	replyMu sync.Mutex
	replies [][]byte // queued command replies (HTTP pull delivery)

	protoMu sync.Mutex
	proto   *protocol.Session

	writeMu sync.Mutex
	writer  Writer

	mu       sync.Mutex
	state    State
	device   contracts.DeviceRef
	bound    bool
	identity string
	reason   string

	closeOnce sync.Once
	closed    chan struct{}

	lastSeen  atomic.Int64
	bytesIn   atomic.Uint64
	bytesOut  atomic.Uint64
	framesIn  atomic.Uint64
	framesOut atomic.Uint64
	errors    atomic.Uint64
}

// Options configure a new session.
type Options struct {
	ID        uint64
	Protocol  string
	Transport protocol.Transport
	Remote    net.Addr
	Adapter   protocol.Adapter
	// HTTPAdapter is set for HTTP device sessions (pull command delivery).
	HTTPAdapter protocol.HTTPAdapter
	Manifest    protocol.Manifest
	Writer      Writer
	Options     map[string]string
	Now         func() time.Time
}

// New creates a session in state Accepted.
func New(o Options) *Session {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	ps := protocol.NewSession(o.Protocol, o.Transport, o.Remote)
	ps.Now = now
	if len(o.Options) > 0 {
		ps.Options = make(map[string]string, len(o.Options))
		for k, v := range o.Options {
			ps.Options[k] = v
		}
		if m := o.Options["model"]; m != "" {
			ps.Model = m
		}
	}
	s := &Session{ID: o.ID, Protocol: o.Protocol, Transport: o.Transport, Remote: o.Remote,
		ConnectedAt: now().UTC(), adapter: o.Adapter, httpA: o.HTTPAdapter, manifest: o.Manifest, proto: ps, writer: o.Writer,
		closed: make(chan struct{})}
	s.lastSeen.Store(now().UnixNano())
	return s
}

// State returns the current state.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Transition moves to state to, validating legality.
func (s *Session) Transition(to State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transitionLocked(to)
}

func (s *Session) transitionLocked(to State) error {
	if s.state == to {
		return nil
	}
	if !CanTransition(s.state, to) {
		return fmt.Errorf("%w: %s -> %s", ErrTransition, s.state, to)
	}
	s.state = to
	return nil
}

// Device returns the bound device, if authenticated.
func (s *Session) Device() (contracts.DeviceRef, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.device, s.bound
}

// Identity returns the identifier the session authenticated with.
func (s *Session) Identity() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.identity
}

func (s *Session) bind(ref contracts.DeviceRef, identity string) (prev contracts.DeviceRef, hadPrev bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, hadPrev = s.device, s.bound
	s.device, s.bound, s.identity = ref, true, identity
	return prev, hadPrev
}

// Adapter returns the stream adapter (nil for HTTP sessions).
func (s *Session) Adapter() protocol.Adapter { return s.adapter }

// Manifest returns the adapter manifest.
func (s *Session) Manifest() protocol.Manifest { return s.manifest }

// WithProto runs fn with exclusive access to the protocol session state
// (Frame/Decode on the reader goroutine, Encode for commands).
func (s *Session) WithProto(fn func(ps *protocol.Session) error) error {
	s.protoMu.Lock()
	defer s.protoMu.Unlock()
	return fn(s.proto)
}

// Write serializes a write to the device. Sessions without a writer (HTTP)
// return ErrNoWriter.
func (s *Session) Write(ctx context.Context, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	select {
	case <-s.closed:
		return ErrClosed
	default:
	}
	if s.writer == nil {
		return ErrNoWriter
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.writer.Write(ctx, b); err != nil {
		s.errors.Add(1)
		return err
	}
	s.bytesOut.Add(uint64(len(b)))
	s.framesOut.Add(1)
	return nil
}

// CanWrite reports whether the session can push bytes (commands).
func (s *Session) CanWrite() bool { return s.writer != nil }

// MaxQueuedReplies bounds commands waiting for an HTTP device's next request.
const MaxQueuedReplies = 16

// ErrReplyQueueFull is returned when too many commands are pending.
var ErrReplyQueueFull = errors.New("session: command reply queue full")

// HTTPAdapter returns the HTTP adapter of an HTTP device session.
func (s *Session) HTTPAdapter() protocol.HTTPAdapter { return s.httpA }

// CanQueue reports whether commands can be queued for pull delivery
// (HTTP session whose adapter encodes commands).
func (s *Session) CanQueue() bool {
	if s.httpA == nil {
		return false
	}
	_, ok := s.httpA.(protocol.HTTPCommandEncoder)
	return ok
}

// QueueReply queues an encoded command for the device's next request.
func (s *Session) QueueReply(b []byte) error {
	select {
	case <-s.closed:
		return ErrClosed
	default:
	}
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	if len(s.replies) >= MaxQueuedReplies {
		return ErrReplyQueueFull
	}
	s.replies = append(s.replies, append([]byte(nil), b...))
	return nil
}

// TakeReply pops the oldest queued reply (nil when none).
func (s *Session) TakeReply() []byte {
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	if len(s.replies) == 0 {
		return nil
	}
	b := s.replies[0]
	s.replies = s.replies[1:]
	return b
}

// PendingReplies returns the number of queued replies.
func (s *Session) PendingReplies() int {
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	return len(s.replies)
}

// Errors.
var (
	ErrClosed   = errors.New("session: closed")
	ErrNoWriter = errors.New("session: transport cannot push data")
)

// Close marks the session closing/closed and closes the writer once.
func (s *Session) Close(reason string) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		if s.state != Closing && s.state != Closed {
			s.state = Closing
		}
		s.reason = reason
		s.mu.Unlock()
		close(s.closed)
		if s.writer != nil {
			s.writeMu.Lock()
			_ = s.writer.Close()
			s.writeMu.Unlock()
		}
		s.mu.Lock()
		s.state = Closed
		s.mu.Unlock()
	})
}

// Done is closed when the session is closed.
func (s *Session) Done() <-chan struct{} { return s.closed }

// CloseReason returns why the session closed.
func (s *Session) CloseReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// Touch records activity.
func (s *Session) Touch(t time.Time) { s.lastSeen.Store(t.UnixNano()) }

// LastSeen returns the last activity time.
func (s *Session) LastSeen() time.Time { return time.Unix(0, s.lastSeen.Load()).UTC() }

// CountIn records inbound bytes/frames.
func (s *Session) CountIn(bytes, frames int) {
	s.bytesIn.Add(uint64(bytes))
	s.framesIn.Add(uint64(frames))
}

// CountError records a protocol error.
func (s *Session) CountError() { s.errors.Add(1) }

// Info returns the contracts view.
func (s *Session) Info() contracts.SessionInfo {
	ref, _ := s.Device()
	remote := ""
	if s.Remote != nil {
		remote = s.Remote.String()
	}
	return contracts.SessionInfo{DeviceID: ref.DeviceID, UniqueID: s.Identity(), Protocol: s.Protocol,
		Transport: string(s.Transport), Remote: remote, ConnectedAt: s.ConnectedAt, LastSeen: s.LastSeen()}
}

// Snapshot is the admin view of a session.
type Snapshot struct {
	ID          uint64    `json:"id"`
	Protocol    string    `json:"protocol"`
	Transport   string    `json:"transport"`
	Remote      string    `json:"remote"`
	State       State     `json:"state"`
	DeviceID    uuid.UUID `json:"deviceId,omitempty"`
	TenantID    uuid.UUID `json:"tenantId,omitempty"`
	UniqueID    string    `json:"uniqueId,omitempty"`
	ConnectedAt time.Time `json:"connectedAt"`
	LastSeen    time.Time `json:"lastSeen"`
	BytesIn     uint64    `json:"bytesIn"`
	BytesOut    uint64    `json:"bytesOut"`
	FramesIn    uint64    `json:"framesIn"`
	FramesOut   uint64    `json:"framesOut"`
	Errors      uint64    `json:"errors"`
}

// Snapshot returns the admin view.
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	st, ref, id := s.state, s.device, s.identity
	s.mu.Unlock()
	remote := ""
	if s.Remote != nil {
		remote = s.Remote.String()
	}
	return Snapshot{ID: s.ID, Protocol: s.Protocol, Transport: string(s.Transport), Remote: remote, State: st,
		DeviceID: ref.DeviceID, TenantID: ref.TenantID, UniqueID: id, ConnectedAt: s.ConnectedAt, LastSeen: s.LastSeen(),
		BytesIn: s.bytesIn.Load(), BytesOut: s.bytesOut.Load(), FramesIn: s.framesIn.Load(), FramesOut: s.framesOut.Load(),
		Errors: s.errors.Load()}
}

// RemoteIP returns the host part of an address ("" when unknown).
func RemoteIP(a net.Addr) string {
	switch x := a.(type) {
	case *net.TCPAddr:
		return x.IP.String()
	case *net.UDPAddr:
		return x.IP.String()
	case nil:
		return ""
	}
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return h
}
