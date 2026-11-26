package compatibility

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
)

// /api/socket (AsyncSocket): on open the client receives
// {"positions":[latest positions of visible devices]}; afterwards one
// message per update {"devices":[..]}, {"positions":[..]} or
// {"events":[..]}, and {} keepalives. Client messages {"logs":true} are
// accepted and ignored (no log streaming). Every update is filtered by the
// connection principal's device visibility (auth.DeviceAccess, revalidated
// on permission/user/session changes and periodically).

const (
	socketQueue     = 512
	socketReadLimit = 64 << 10
)

type socket struct {
	m      *Module
	conn   *websocket.Conn
	cred   credential
	send   chan []byte
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once

	mu      sync.Mutex
	p       *auth.Principal
	ids     *idCache
	all     bool
	visible map[uuid.UUID]bool
}

func (m *Module) serveSocket(w http.ResponseWriter, r *http.Request) {
	m.sockMu.Lock()
	closing := m.closing
	m.sockMu.Unlock()
	if closing {
		writeText(w, http.StatusServiceUnavailable, "shutting down")
		return
	}
	var p *auth.Principal
	var cred credential
	var err error
	if tok := r.URL.Query().Get("token"); tok != "" && m.d.Auth != nil {
		p, err = m.d.Auth.Authenticate(r)
		cred = credential{bearer: tok}
	} else {
		p, cred, err = m.authenticate(r)
		if err == nil && cred.cookie != "" && !m.originAllowed(r) {
			writeText(w, http.StatusForbidden, "Cross-origin WebSocket request rejected")
			return
		}
	}
	if err != nil {
		writeUnauthorized(w, r)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // origin checked above
	if err != nil {
		return
	}
	conn.SetReadLimit(socketReadLimit)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	s := &socket{m: m, conn: conn, cred: cred, send: make(chan []byte, socketQueue), ctx: ctx, cancel: cancel, p: p,
		ids: newIDCache(m.ids, p.TenantID)}
	m.sockMu.Lock()
	if m.closing {
		m.sockMu.Unlock()
		_ = conn.Close(websocket.StatusGoingAway, "shutting down")
		cancel()
		return
	}
	m.sockets[s] = struct{}{}
	m.sockMu.Unlock()
	defer func() {
		m.sockMu.Lock()
		delete(m.sockets, s)
		m.sockMu.Unlock()
		cancel()
	}()
	s.run(r)
}

// request builds a synthetic request carrying the socket principal.
func (s *socket) request() *http.Request {
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	r, _ := http.NewRequestWithContext(s.ctx, http.MethodGet, "/api/socket", nil)
	return s.m.withPrincipal(r, p, s.cred)
}

func (s *socket) xf(r *http.Request) *xf { return &xf{ctx: r.Context(), ids: s.ids} }

func (s *socket) run(src *http.Request) {
	m := s.m
	var sub *eventbus.Subscription
	if m.d.Bus != nil {
		sub = m.d.Bus.Subscribe(1024, contracts.TopicPositionLive, contracts.TopicDeviceStatus, contracts.TopicDeviceChanged,
			contracts.TopicEventCreated, contracts.TopicPermissionsChanged, contracts.TopicSessionRevoked, contracts.TopicUserChanged)
		defer sub.Close()
	}
	if err := s.refreshVisible(); err != nil {
		_ = s.conn.Close(websocket.StatusInternalError, "visibility")
		return
	}
	if err := s.snapshot(); err != nil {
		m.log.Debug("compatibility: socket snapshot failed", "err", err)
		_ = s.conn.Close(websocket.StatusInternalError, "snapshot failed")
		return
	}
	go s.reader()
	go s.writer()
	keep := time.NewTicker(m.d.KeepAlive)
	defer keep.Stop()
	reval := m.d.Config.Tracking.WSRevalidateEvery.Duration
	if reval <= 0 {
		reval = time.Minute
	}
	revalT := time.NewTicker(reval)
	defer revalT.Stop()
	var events <-chan eventbus.Envelope
	if sub != nil {
		events = sub.C
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-keep.C:
			s.enqueue([]byte("{}"))
		case <-revalT.C:
			if !s.revalidate() {
				<-s.ctx.Done() // close handshake in progress
				return
			}
		case env, ok := <-events:
			if !ok {
				s.close(websocket.StatusGoingAway, "bus closed")
				<-s.ctx.Done()
				return
			}
			if !s.handle(env) {
				<-s.ctx.Done() // close handshake in progress
				return
			}
		}
	}
}

func (s *socket) principal() *auth.Principal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p
}

func (s *socket) refreshVisible() error {
	p := s.principal()
	if s.m.d.DeviceAccess == nil {
		s.mu.Lock()
		s.all, s.visible = false, nil
		s.mu.Unlock()
		return nil
	}
	ids, all, err := s.m.d.DeviceAccess.VisibleDevices(s.ctx, p)
	if err != nil {
		return err
	}
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	s.mu.Lock()
	s.all, s.visible = all, set
	s.mu.Unlock()
	return nil
}

// canSee reports device visibility; without DeviceAccess the native device
// endpoint decides (404 = invisible).
func (s *socket) canSee(id uuid.UUID) bool {
	s.mu.Lock()
	all, vis, hasAccess := s.all, s.visible, s.m.d.DeviceAccess != nil
	s.mu.Unlock()
	if hasAccess {
		return all || vis[id]
	}
	r := s.request()
	_, err := s.m.jsonCall(r.Context(), r, http.MethodGet, "/devices/"+id.String(), nil, nil, nil)
	return err == nil
}

func (s *socket) snapshot() error {
	r := s.request()
	items, err := s.m.listAll(r.Context(), r, "/positions", nil)
	if err != nil {
		return err
	}
	x := s.xf(r)
	x.prefetch(items, positionRefs)
	out := make([]obj, 0, len(items))
	for _, it := range items {
		out = append(out, positionUp(x, it))
	}
	b, _ := json.Marshal(map[string]any{"positions": out})
	s.enqueue(b)
	return nil
}

func (s *socket) revalidate() bool {
	if s.m.d.Auth == nil {
		return true
	}
	np, err := s.m.d.Auth.Revalidate(s.ctx, s.principal())
	if err != nil {
		s.close(websocket.StatusPolicyViolation, "access revoked")
		return false
	}
	s.mu.Lock()
	s.p = np
	s.mu.Unlock()
	if err := s.refreshVisible(); err != nil {
		s.close(websocket.StatusInternalError, "visibility")
		return false
	}
	return true
}

// handle processes one bus envelope; false ends the connection.
func (s *socket) handle(env eventbus.Envelope) bool {
	p := s.principal()
	switch env.Type {
	case contracts.TopicSessionRevoked:
		var ev contracts.SessionRevoked
		if env.Decode(&ev) != nil || ev.UserID != p.UserID {
			return true
		}
		if ev.TokenID != nil && *ev.TokenID != p.TokenID {
			return true
		}
		if ev.SessionID != "" && ev.SessionID != p.SessionID {
			return true
		}
		if ev.SessionID == "" && ev.TokenID == nil {
			return s.revalidate()
		}
		s.close(websocket.StatusPolicyViolation, "session revoked")
		return false
	case contracts.TopicUserChanged:
		var ev contracts.UserChanged
		if env.Decode(&ev) == nil && ev.UserID == p.UserID {
			return s.revalidate()
		}
		return true
	case contracts.TopicPermissionsChanged:
		if env.Tenant() != p.TenantID {
			return true
		}
		var ev contracts.PermissionsChanged
		if env.Decode(&ev) != nil {
			return true
		}
		hit := ev.All
		for _, u := range ev.UserIDs {
			hit = hit || u == p.UserID
		}
		if hit {
			return s.revalidate()
		}
		return true
	}
	if env.Tenant() != p.TenantID {
		return true
	}
	switch env.Type {
	case contracts.TopicPositionLive:
		var pc struct {
			Position json.RawMessage `json:"position"`
			Latest   bool            `json:"latest"`
		}
		if env.Decode(&pc) != nil || !pc.Latest {
			return true
		}
		pos := decodeObj(pc.Position)
		dev := uuidOf(pos["deviceId"])
		if dev == uuid.Nil || !s.canSee(dev) {
			return true
		}
		r := s.request()
		x := s.xf(r)
		x.prefetch([]obj{pos}, positionRefs)
		s.enqueueJSON(map[string]any{"positions": []obj{positionUp(x, pos)}})
	case contracts.TopicEventCreated:
		ev := decodeObj(env.Data)
		dev := uuidOf(ev["deviceId"])
		if dev == uuid.Nil || !s.canSee(dev) {
			return true
		}
		r := s.request()
		x := s.xf(r)
		x.prefetch([]obj{ev}, eventRefs)
		s.enqueueJSON(map[string]any{"events": []obj{eventUp(x, ev)}})
	case contracts.TopicDeviceStatus, contracts.TopicDeviceChanged:
		d := decodeObj(env.Data)
		dev := uuidOf(d["deviceId"])
		if env.Type == contracts.TopicDeviceChanged {
			if strOf(d["op"]) == "delete" {
				return true
			}
			if err := s.refreshVisible(); err != nil {
				return true
			}
		}
		if dev == uuid.Nil || !s.canSee(dev) {
			return true
		}
		r := s.request()
		var n obj
		if _, err := s.m.jsonCall(r.Context(), r, http.MethodGet, "/devices/"+dev.String(), nil, nil, &n); err != nil {
			return true
		}
		up := s.m.upOne(r, s.xf(r), deviceEntity, n)
		s.enqueueJSON(map[string]any{"devices": []obj{up}})
	}
	return true
}

func decodeObj(b []byte) obj {
	var o obj
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	_ = dec.Decode(&o)
	if o == nil {
		o = obj{}
	}
	return o
}

func (s *socket) enqueueJSON(v any) {
	b, err := json.Marshal(v)
	if err == nil {
		s.enqueue(b)
	}
}

// enqueue never blocks: a full queue closes the connection (the client
// reconnects and receives a fresh snapshot).
func (s *socket) enqueue(b []byte) {
	select {
	case s.send <- b:
	default:
		s.close(websocket.StatusPolicyViolation, "client too slow")
	}
}

func (s *socket) writer() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case b := <-s.send:
			wctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
			err := s.conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				s.close(websocket.StatusGoingAway, "write failed")
				return
			}
		}
	}
}

func (s *socket) reader() {
	for {
		_, b, err := s.conn.Read(s.ctx)
		if err != nil {
			var ce websocket.CloseError
			if !errors.As(err, &ce) {
				s.close(websocket.StatusGoingAway, "")
			}
			s.cancel()
			return
		}
		_ = decodeObj(b) // {"logs":bool} accepted, log streaming not offered
	}
}

func (s *socket) close(code websocket.StatusCode, reason string) {
	s.once.Do(func() {
		// complete the close handshake before cancelling the read context
		// (cancelling a pending Read tears the connection down abruptly).
		go func() {
			_ = s.conn.Close(code, reason)
			s.cancel()
		}()
	})
}

func (s *socket) shutdown() { s.close(websocket.StatusGoingAway, "server shutting down") }
