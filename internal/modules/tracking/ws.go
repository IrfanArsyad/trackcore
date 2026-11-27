package tracking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// WebSocket live stream (TC-07-002), /ws/v1/tracking.
//
// Protocol (server → client, JSON text frames). Every server frame —
// snapshot, delta, resync-required and pong — consumes the next value of a
// per-connection sequence (1, 2, 3, ... without gaps), so clients can detect
// lost frames; a snapshot after a resync continues the sequence (it does
// not restart at 1):
//
//	{"type":"snapshot","seq":1,"serverTime":...,"devices":[...],"positions":[...]}
//	{"type":"delta","seq":n,"serverTime":...,"positions":[...],"devices":[...],
//	 "removedDevices":[...],"events":[...],"commands":[...],"notifications":[...],"trips":[...]}
//	{"type":"resync-required","seq":n,"reason":"overflow"}
//	{"type":"pong","seq":n}
//
// client → server: {"type":"resync"} (fresh snapshot) and {"type":"ping"}.
//
// Deltas are batched every tracking.wsBatchInterval; positions coalesce per
// device (latest wins). Each client has a bounded queue (Deps.MaxQueue
// items); on overflow, or when the event bus dropped events for this slow
// client, the server sends resync-required, drops queued data and sends no
// further deltas until the client asks for a resync. Only devices visible
// to the principal (and only the principal's tenant) are streamed;
// notification.web only reaches the target user. Access is revalidated on
// permissions.changed / user.changed and every tracking.wsRevalidateEvery;
// session.revoked for the user (or its session) closes the stream with
// 1008 (policy violation).

// Message types.
const (
	MsgSnapshot       = "snapshot"
	MsgDelta          = "delta"
	MsgResyncRequired = "resync-required"
	MsgPong           = "pong"
)

var wsTopics = []string{contracts.TopicPositionLive, contracts.TopicDeviceStatus, contracts.TopicDeviceChanged,
	contracts.TopicEventCreated, contracts.TopicCommandUpdated, contracts.TopicNotificationWeb, contracts.TopicTripsUpdated,
	contracts.TopicPermissionsChanged, contracts.TopicUserChanged, contracts.TopicSessionRevoked}

// SnapshotMessage is the snapshot frame.
type SnapshotMessage struct {
	Type string `json:"type"`
	Seq  uint64 `json:"seq"`
	Snapshot
}

// DeltaMessage is the delta frame.
type DeltaMessage struct {
	Type           string                      `json:"type"`
	Seq            uint64                      `json:"seq"`
	ServerTime     time.Time                   `json:"serverTime"`
	Positions      []contracts.Position        `json:"positions,omitempty"`
	Devices        []TrackedDevice             `json:"devices,omitempty"`
	RemovedDevices []uuid.UUID                 `json:"removedDevices,omitempty"`
	Events         []contracts.Event           `json:"events,omitempty"`
	Commands       []contracts.CommandUpdated  `json:"commands,omitempty"`
	Notifications  []contracts.WebNotification `json:"notifications,omitempty"`
	Trips          []contracts.TripsUpdated    `json:"trips,omitempty"`
}

// ControlMessage is resync-required / pong.
type ControlMessage struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	Reason string `json:"reason,omitempty"`
}

type clientMessage struct {
	Type string `json:"type"`
}

// closeError ends a stream with a WebSocket close status.
type closeError struct {
	code   websocket.StatusCode
	reason string
}

func (c closeError) Error() string { return "websocket close: " + c.reason }

type pending struct {
	positions     map[uuid.UUID]contracts.Position
	devices       map[uuid.UUID]TrackedDevice
	removed       []uuid.UUID
	events        []contracts.Event
	commands      []contracts.CommandUpdated
	notifications []contracts.WebNotification
	trips         []contracts.TripsUpdated
}

func newPending() pending {
	return pending{positions: map[uuid.UUID]contracts.Position{}, devices: map[uuid.UUID]TrackedDevice{}}
}

func (p *pending) count() int {
	return len(p.positions) + len(p.devices) + len(p.removed) + len(p.events) + len(p.commands) + len(p.notifications) + len(p.trips)
}

type wsClient struct {
	s       *Service
	conn    *websocket.Conn
	p       *auth.Principal
	cancel  context.CancelFunc
	sub     *eventbus.Subscription
	seq     uint64
	all     bool
	devices map[uuid.UUID]*TrackedDevice // visible devices (tenant scoped)
	ids     map[uuid.UUID]bool           // raw visible ids at the last snapshot (non-admins)
	unknown map[uuid.UUID]bool           // negative cache for admins (other tenants / deleted)
	queue   pending
	await   bool // resync-required sent; waiting for the client's resync
	dropped uint64
	stopped bool
}

// originAllowed enforces same-origin or security.allowedOrigins. Requests
// without an Origin header (non-browser clients authenticating with a
// token) are allowed; browsers always send Origin on WebSocket upgrades.
func (s *Service) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, a := range s.d.AllowedOrigins {
		a = strings.TrimSpace(a)
		switch {
		case a == "":
		case a == "*":
			return true
		case strings.Contains(a, "://"):
			if strings.EqualFold(strings.TrimSuffix(a, "/"), u.Scheme+"://"+u.Host) {
				return true
			}
		default:
			if ok, _ := path.Match(strings.ToLower(a), strings.ToLower(u.Host)); ok {
				return true
			}
		}
	}
	return false
}

// ServeWS handles GET /ws/v1/tracking (authentication middleware applied).
func (s *Service) ServeWS(w http.ResponseWriter, r *http.Request) {
	p, err := auth.Require(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !s.originAllowed(r) {
		httpx.WriteError(w, r, httpx.Forbidden("origin not allowed"))
		return
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		httpx.WriteError(w, r, httpx.Unavailable("server shutting down"))
		return
	}
	// origin verified above (incl. configured cross-origin allow list)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return // Accept has written the HTTP error
	}
	conn.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	cp := *p
	c := &wsClient{s: s, conn: conn, p: &cp, cancel: cancel, queue: newPending()}
	if !s.register(c) {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}
	defer s.unregister(c)
	if s.d.Metrics != nil {
		s.d.Metrics.WSClients.Inc()
		defer s.d.Metrics.WSClients.Dec()
	}
	err = c.run(ctx)
	var ce closeError
	switch {
	case errors.As(err, &ce):
		_ = conn.Close(ce.code, ce.reason)
	case c.isStopped():
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
	case err != nil:
		s.d.Log.Debug("tracking websocket ended", "user", p.UserID, "err", err)
		_ = conn.Close(websocket.StatusInternalError, "stream error")
	default:
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
}

func (s *Service) register(c *wsClient) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.clients[c] = struct{}{}
	return true
}

func (s *Service) unregister(c *wsClient) {
	s.mu.Lock()
	delete(s.clients, c)
	s.mu.Unlock()
}

// Clients returns the number of connected WebSocket clients.
func (s *Service) Clients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

// shutdown closes all streams (module Stop).
func (s *Service) shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	for c := range s.clients {
		c.stopped = true // guarded by s.mu
		c.cancel()
	}
	s.mu.Unlock()
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for s.Clients() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

func (c *wsClient) isStopped() bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.stopped
}

func (c *wsClient) run(ctx context.Context) error {
	var events <-chan eventbus.Envelope
	if c.s.d.Bus != nil {
		buf := c.s.d.MaxQueue
		if buf < 256 {
			buf = 256
		}
		c.sub = c.s.d.Bus.Subscribe(buf, wsTopics...)
		defer c.sub.Close()
		events = c.sub.C
	}
	reads := make(chan clientMessage, 8)
	go c.readLoop(ctx, reads)
	go c.pingLoop(ctx)
	if err := c.sendSnapshot(ctx); err != nil {
		return err
	}
	batch := time.NewTicker(c.s.d.Tracking.WSBatchInterval.Duration)
	defer batch.Stop()
	reval := time.NewTicker(c.s.d.Tracking.WSRevalidateEvery.Duration)
	defer reval.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case env, ok := <-events:
			if !ok {
				return closeError{websocket.StatusGoingAway, "server shutting down"}
			}
			if err := c.handle(ctx, env); err != nil {
				return err
			}
		case <-batch.C:
			if err := c.flush(ctx); err != nil {
				return err
			}
		case <-reval.C:
			if err := c.revalidate(ctx, false); err != nil {
				return err
			}
		case m, ok := <-reads:
			if !ok {
				return nil // client closed the connection
			}
			switch m.Type {
			case "resync":
				if err := c.sendSnapshot(ctx); err != nil {
					return err
				}
			case "ping":
				c.seq++
				if err := c.write(ctx, ControlMessage{Type: MsgPong, Seq: c.seq}); err != nil {
					return err
				}
			}
		}
	}
}

func (c *wsClient) readLoop(ctx context.Context, out chan<- clientMessage) {
	defer close(out)
	defer c.cancel() // a dead reader ends the stream
	// Reading with a cancelable context would tear the connection down on
	// cancellation (coder/websocket semantics) and lose the close frame; the
	// read ends when ServeWS closes the connection instead.
	rctx := context.WithoutCancel(ctx)
	for {
		typ, data, err := c.conn.Read(rctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		var m clientMessage
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		select {
		case out <- m:
		default: // client flooding: drop
		}
	}
}

func (c *wsClient) pingLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, cancel := context.WithTimeout(ctx, c.s.d.WriteTimeout)
			err := c.conn.Ping(pctx)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (c *wsClient) write(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, c.s.d.WriteTimeout)
	defer cancel()
	return c.conn.Write(wctx, websocket.MessageText, b)
}

func (c *wsClient) sendSnapshot(ctx context.Context) error {
	snap, vis, err := c.s.buildSnapshot(ctx, c.p)
	if err != nil {
		return err
	}
	c.all, c.ids = vis.all, vis.ids
	c.devices = make(map[uuid.UUID]*TrackedDevice, len(snap.Devices))
	for i := range snap.Devices {
		d := snap.Devices[i]
		c.devices[d.ID] = &d
	}
	c.unknown = map[uuid.UUID]bool{}
	c.queue = newPending()
	c.await = false
	if c.sub != nil {
		c.dropped = c.sub.Dropped()
	}
	c.seq++
	return c.write(ctx, SnapshotMessage{Type: MsgSnapshot, Seq: c.seq, Snapshot: snap})
}

// visible reports whether a device is visible, lazily admitting devices
// created after the snapshot for tenant admins (tenant-scoped lookup).
func (c *wsClient) visible(ctx context.Context, id uuid.UUID) bool {
	if _, ok := c.devices[id]; ok {
		return true
	}
	if !c.all || c.unknown[id] {
		return false
	}
	info, err := c.s.d.Devices.Get(ctx, c.p.TenantID, id)
	if err != nil || (info.TenantID != uuid.Nil && info.TenantID != c.p.TenantID) {
		if len(c.unknown) > 10000 {
			c.unknown = map[uuid.UUID]bool{}
		}
		c.unknown[id] = true
		return false
	}
	td := c.s.tracked(info, nil, false)
	c.devices[id] = &td
	return true
}

func (c *wsClient) handle(ctx context.Context, env eventbus.Envelope) error {
	tenantOK := env.TenantID == "" || env.Tenant() == c.p.TenantID
	switch env.Type {
	case contracts.TopicSessionRevoked:
		var v contracts.SessionRevoked
		if env.Decode(&v) == nil && tenantOK && v.UserID == c.p.UserID && (v.SessionID == "" || v.SessionID == c.p.SessionID) {
			return closeError{websocket.StatusPolicyViolation, "session revoked"}
		}
		return nil
	case contracts.TopicUserChanged:
		var v contracts.UserChanged
		if env.Decode(&v) == nil && tenantOK && v.UserID == c.p.UserID {
			return c.revalidate(ctx, true)
		}
		return nil
	case contracts.TopicPermissionsChanged:
		var v contracts.PermissionsChanged
		if env.Decode(&v) != nil || !tenantOK {
			return nil
		}
		affected := v.All
		for _, u := range v.UserIDs {
			affected = affected || u == c.p.UserID
		}
		if affected {
			return c.revalidate(ctx, true)
		}
		return nil
	}
	// data events must carry this principal's tenant
	if env.Tenant() != c.p.TenantID || c.await {
		return nil
	}
	q := &c.queue
	switch env.Type {
	case contracts.TopicPositionLive:
		var v contracts.PositionCreated
		if env.Decode(&v) != nil || v.Position.TenantID != c.p.TenantID || !c.visible(ctx, v.Position.DeviceID) {
			return nil
		}
		pos := v.Position
		if cur, ok := q.positions[pos.DeviceID]; ok && pos.FixTime.Before(cur.FixTime) {
			return nil // coalesce: never send an older live position
		}
		q.positions[pos.DeviceID] = pos
		td := c.devices[pos.DeviceID]
		c.s.applyPosition(td, &pos)
		q.devices[pos.DeviceID] = *td
	case contracts.TopicDeviceStatus:
		var v contracts.DeviceStatusChanged
		if env.Decode(&v) != nil || !c.visible(ctx, v.DeviceID) {
			return nil
		}
		td := c.devices[v.DeviceID]
		td.Status, td.Connection = v.Status, v.Status
		c.s.refreshLive(td)
		if !v.At.IsZero() && v.Status == contracts.StatusOnline {
			at := v.At
			if td.LastUpdate == nil || at.After(*td.LastUpdate) {
				td.LastUpdate = &at
			}
		}
		q.devices[v.DeviceID] = *td
	case contracts.TopicDeviceChanged:
		var v contracts.DeviceChanged
		if env.Decode(&v) != nil {
			return nil
		}
		return c.deviceChanged(ctx, v)
	case contracts.TopicEventCreated:
		var v contracts.Event
		if env.Decode(&v) != nil || (v.TenantID != uuid.Nil && v.TenantID != c.p.TenantID) || !c.visible(ctx, v.DeviceID) {
			return nil
		}
		q.events = append(q.events, v)
	case contracts.TopicCommandUpdated:
		var v contracts.CommandUpdated
		if env.Decode(&v) != nil || !c.visible(ctx, v.DeviceID) {
			return nil
		}
		q.commands = append(q.commands, v)
	case contracts.TopicNotificationWeb:
		var v contracts.WebNotification
		if env.Decode(&v) != nil || v.UserID != c.p.UserID {
			return nil
		}
		q.notifications = append(q.notifications, v)
	case contracts.TopicTripsUpdated:
		var v contracts.TripsUpdated
		if env.Decode(&v) != nil || !c.visible(ctx, v.DeviceID) {
			return nil
		}
		q.trips = append(q.trips, v)
	default:
		return nil
	}
	if q.count() > c.s.d.MaxQueue {
		return c.overflow(ctx, 0)
	}
	return nil
}

func (c *wsClient) deviceChanged(ctx context.Context, v contracts.DeviceChanged) error {
	q := &c.queue
	switch v.Op {
	case "delete":
		if _, ok := c.devices[v.DeviceID]; ok {
			delete(c.devices, v.DeviceID)
			delete(q.positions, v.DeviceID)
			delete(q.devices, v.DeviceID)
			q.removed = append(q.removed, v.DeviceID)
		}
		c.unknown[v.DeviceID] = true
	case "create":
		delete(c.unknown, v.DeviceID)
		if !c.all {
			// a non-admin creator gains access through a new link: recheck
			return c.revalidate(ctx, false)
		}
		fallthrough
	default: // update
		td, ok := c.devices[v.DeviceID]
		if !ok && !c.visible(ctx, v.DeviceID) {
			return nil
		}
		info, err := c.s.d.Devices.Get(ctx, c.p.TenantID, v.DeviceID)
		if err != nil {
			return nil
		}
		if !ok {
			td = c.devices[v.DeviceID]
		}
		updated := c.s.tracked(info, nil, td.Favorite)
		// keep live state from the cached entry
		updated.lastMotion, updated.PositionID, updated.FixTime, updated.Latitude, updated.Longitude =
			td.lastMotion, td.PositionID, td.FixTime, td.Latitude, td.Longitude
		updated.Speed, updated.Course, updated.Valid, updated.Address, updated.Sensors = td.Speed, td.Course, td.Valid, td.Address, td.Sensors
		if td.LastUpdate != nil && (updated.LastUpdate == nil || td.LastUpdate.After(*updated.LastUpdate)) {
			updated.LastUpdate = td.LastUpdate
		}
		c.s.refreshLive(&updated)
		c.devices[v.DeviceID] = &updated
		q.devices[v.DeviceID] = updated
	}
	if q.count() > c.s.d.MaxQueue {
		return c.overflow(ctx, 0)
	}
	return nil
}

// revalidate reloads the principal and the visible device set; access
// loss closes the stream, a changed visible set (or force) sends a fresh
// snapshot so the client never keeps stale devices.
func (c *wsClient) revalidate(ctx context.Context, force bool) error {
	if c.s.d.Auth != nil {
		np, err := c.s.d.Auth.Revalidate(ctx, c.p)
		if err != nil || np == nil {
			return closeError{websocket.StatusPolicyViolation, "access revoked"}
		}
		if np.UserID != c.p.UserID || np.TenantID != c.p.TenantID {
			return closeError{websocket.StatusPolicyViolation, "principal changed"}
		}
		cp := *np
		if cp.SessionID == "" {
			cp.SessionID = c.p.SessionID
		}
		c.p = &cp
	}
	if !force {
		ids, all, err := c.s.d.DeviceAccess.VisibleDevices(ctx, c.p)
		if err != nil {
			return err
		}
		if all == c.all && (all || sameSet(ids, c.ids)) {
			return nil
		}
	}
	return c.sendSnapshot(ctx)
}

func sameSet(ids []uuid.UUID, have map[uuid.UUID]bool) bool {
	uniq := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		uniq[id] = true
	}
	if len(uniq) != len(have) {
		return false
	}
	for id := range uniq {
		if !have[id] {
			return false
		}
	}
	return true
}

func (c *wsClient) overflow(ctx context.Context, busDropped uint64) error {
	n := uint64(c.queue.count()) + busDropped
	c.queue = newPending()
	c.await = true
	if c.s.d.Metrics != nil {
		c.s.d.Metrics.WSDropped.Add(float64(n))
	}
	c.seq++
	return c.write(ctx, ControlMessage{Type: MsgResyncRequired, Seq: c.seq, Reason: "overflow"})
}

func (c *wsClient) flush(ctx context.Context) error {
	if c.await {
		return nil
	}
	if c.sub != nil {
		if d := c.sub.Dropped(); d > c.dropped {
			n := d - c.dropped
			c.dropped = d
			return c.overflow(ctx, n)
		}
	}
	q := &c.queue
	if q.count() == 0 {
		return nil
	}
	c.seq++
	m := DeltaMessage{Type: MsgDelta, Seq: c.seq, ServerTime: c.s.d.Now(), RemovedDevices: q.removed,
		Events: q.events, Commands: q.commands, Notifications: q.notifications, Trips: q.trips}
	for _, p := range q.positions {
		m.Positions = append(m.Positions, p)
	}
	sort.Slice(m.Positions, func(i, j int) bool { return m.Positions[i].DeviceID.String() < m.Positions[j].DeviceID.String() })
	for _, d := range q.devices {
		m.Devices = append(m.Devices, d)
	}
	sort.Slice(m.Devices, func(i, j int) bool { return m.Devices[i].ID.String() < m.Devices[j].ID.String() })
	c.queue = newPending()
	return c.write(ctx, m)
}
