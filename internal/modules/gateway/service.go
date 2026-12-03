package gateway

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
	gw "trackcore/internal/gateway"
	"trackcore/internal/gateway/session"
	"trackcore/internal/gateway/tcp"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
)

// Deps are the gateway module dependencies.
type Deps struct {
	DB       *database.DB // nil: no persistence (overrides/unknown/captures in memory only)
	Config   config.Config
	Registry *registry.Registry // protocol adapters (protocols/all.NewRegistry)
	Ingestor contracts.Ingestor
	Devices  contracts.DeviceDirectory
	Metrics  *metrics.Metrics
	Log      *slog.Logger
	Now      func() time.Time
	// DeferListeners keeps Start from binding device listeners; the wiring
	// then calls Module.StartListeners after every module started (the
	// positions module must be ready before devices send data).
	DeferListeners bool
	// AllowEphemeralPorts accepts port 0 (tests and simulator only).
	AllowEphemeralPorts bool
	// UnknownRetention bounds unknown_devices rows (default 30 days).
	UnknownRetention time.Duration
}

// Service implements the gateway admin operations (TC-26-002..004) on top
// of the gateway runtime.
type Service struct {
	d    Deps
	repo repo
	gw   *gw.Gateway
	mu   sync.Mutex // serializes protocol reconfiguration
}

// NewService builds the gateway runtime and service.
func NewService(d Deps) (*Service, error) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.UnknownRetention <= 0 {
		d.UnknownRetention = 30 * 24 * time.Hour
	}
	s := &Service{d: d, repo: repo{db: d.DB}}
	gd := gw.Deps{Registry: d.Registry, Ingestor: d.Ingestor, Devices: d.Devices, Metrics: d.Metrics,
		Log: d.Log, Now: d.Now, Gateway: d.Config.Gateway, Tracking: d.Config.Tracking,
		ServerHost: d.Config.Server.Host, ServerPort: d.Config.Server.Port, AllowEphemeralPorts: d.AllowEphemeralPorts}
	if d.DB != nil {
		gd.Unknowns, gd.Captures = s.repo, s.repo
	}
	g, err := gw.New(gd)
	if err != nil {
		return nil, err
	}
	s.gw = g
	return s, nil
}

// Gateway returns the runtime.
func (s *Service) Gateway() *gw.Gateway { return s.gw }

func (s *Service) overrides(ctx context.Context) (map[string]gw.Override, error) {
	if s.d.DB == nil {
		return map[string]gw.Override{}, nil
	}
	return s.repo.overrides(ctx)
}

// Specs returns the effective listener specs (config + overrides).
func (s *Service) Specs(ctx context.Context) ([]gw.Spec, error) {
	ov, err := s.overrides(ctx)
	if err != nil {
		return nil, fmt.Errorf("gateway: load protocol overrides: %w", err)
	}
	return gw.SpecsFromConfig(s.d.Config, ov, s.d.Registry), nil
}

// ---------------------------------------------------------------- protocols

// ProtocolConfig is the effective configuration view.
type ProtocolConfig struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	Host       string   `json:"host,omitempty"`
	Transports []string `json:"transports"`
	TLS        bool     `json:"tls"`
	Source     string   `json:"source"` // default|config|override
}

// ProtocolView is one entry of GET /admin/protocols.
type ProtocolView struct {
	protocol.Manifest
	Config  ProtocolConfig `json:"config"`
	Runtime gw.Status      `json:"runtime"`
}

// ProtocolFilter selects protocols.
type ProtocolFilter struct {
	Status  string // implemented|partial|candidate
	Enabled *bool
	Query   string
}

func (s *Service) view(m protocol.Manifest, ov map[string]gw.Override) ProtocolView {
	pc, hasCfg := s.d.Config.Protocols[m.ID]
	c := ProtocolConfig{Port: m.DefaultPort, Transports: []string{}, Source: "default"}
	if hasCfg {
		c.Enabled, c.Host, c.TLS, c.Source = pc.Enabled, pc.Host, pc.TLS, "config"
		if pc.Port != 0 {
			c.Port = pc.Port
		}
		c.Transports = append(c.Transports, pc.Transports...)
	}
	if o, ok := ov[m.ID]; ok {
		c.Enabled, c.Port, c.Source = o.Enabled, o.Port, "override"
		if len(o.Transports) > 0 {
			c.Transports = append([]string(nil), o.Transports...)
		}
	}
	if len(c.Transports) == 0 {
		for _, t := range m.Transports {
			c.Transports = append(c.Transports, string(t))
		}
	}
	return ProtocolView{Manifest: m, Config: c, Runtime: s.gw.Status(m.ID)}
}

// ListProtocols returns registry manifests with config and runtime state.
func (s *Service) ListProtocols(ctx context.Context, f ProtocolFilter) ([]ProtocolView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	switch f.Status {
	case "", protocol.StatusImplemented, protocol.StatusPartial, protocol.StatusCandidate:
	default:
		return nil, httpx.Invalid("status", "must be implemented|partial|candidate")
	}
	ov, err := s.overrides(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(f.Query)
	var out []ProtocolView
	for _, m := range s.d.Registry.List() {
		if f.Status != "" && m.Status != f.Status {
			continue
		}
		if q != "" && !strings.Contains(m.ID, q) && !strings.Contains(strings.ToLower(m.Name), q) {
			continue
		}
		v := s.view(m, ov)
		if f.Enabled != nil && v.Config.Enabled != *f.Enabled {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// GetProtocol returns one protocol view.
func (s *Service) GetProtocol(ctx context.Context, id string) (ProtocolView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return ProtocolView{}, err
	}
	m, ok := s.d.Registry.Manifest(id)
	if !ok {
		return ProtocolView{}, httpx.NotFound("protocol")
	}
	ov, err := s.overrides(ctx)
	if err != nil {
		return ProtocolView{}, err
	}
	return s.view(m, ov), nil
}

// UpdateProtocolInput is the PUT /admin/protocols/{id} body.
type UpdateProtocolInput struct {
	Enabled    *bool    `json:"enabled"`
	Port       *int     `json:"port"`
	Transports []string `json:"transports"`
}

// UpdateProtocol validates, persists the override (with audit) and restarts
// the listener; the change is rolled back when the listener cannot bind.
func (s *Service) UpdateProtocol(ctx context.Context, id string, in UpdateProtocolInput) (ProtocolView, error) {
	p, err := auth.RequireServerAdmin(ctx)
	if err != nil {
		return ProtocolView{}, err
	}
	m, ok := s.d.Registry.Manifest(id)
	if !ok {
		return ProtocolView{}, httpx.NotFound("protocol")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ov, err := s.overrides(ctx)
	if err != nil {
		return ProtocolView{}, err
	}
	cur := s.view(m, ov).Config
	next := gw.Override{Enabled: cur.Enabled, Port: cur.Port, Transports: cur.Transports}
	var v httpx.Validation
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Port != nil {
		next.Port = *in.Port
	}
	if in.Transports != nil {
		next.Transports = nil
		seen := map[string]bool{}
		for _, t := range in.Transports {
			t = strings.ToLower(strings.TrimSpace(t))
			if !m.HasTransport(protocol.Transport(t)) {
				v.Addf("transports", "transport %q not supported by %s (supported: %v)", t, id, m.Transports)
				continue
			}
			if !seen[t] {
				seen[t] = true
				next.Transports = append(next.Transports, t)
			}
		}
		if len(next.Transports) == 0 && len(in.Transports) > 0 {
			v.Add("transports", "at least one supported transport required")
		}
	}
	v.Check(next.Port >= 1 && next.Port <= 65535, "port", "must be 1-65535")
	if next.Enabled && m.Status == protocol.StatusCandidate {
		v.Add("enabled", "protocol has no implemented adapter (candidate)")
	}
	if err := v.Err(); err != nil {
		return ProtocolView{}, err
	}
	var spec *gw.Spec
	if next.Enabled {
		pc := s.d.Config.Protocols[id]
		sp := gw.Spec{Protocol: id, Host: pc.Host, Port: next.Port, TLS: pc.TLS, IdleTimeout: pc.Timeout.Duration, Options: pc.Options}
		for _, t := range next.Transports {
			sp.Transports = append(sp.Transports, protocol.Transport(t))
		}
		spec = &sp
	}
	apply := func() error {
		if err := s.gw.Apply(ctx, id, spec); err != nil {
			var ce *gw.ConflictError
			var be *tcp.BindError
			switch {
			case errors.As(err, &ce):
				return httpx.Conflict("listener configuration conflict").(*httpx.Error).WithDetails(ce.Problems).WithCause(err)
			case errors.As(err, &be):
				return httpx.Conflict(be.Error()).(*httpx.Error).WithCause(err)
			}
			return err
		}
		return nil
	}
	details := map[string]any{"enabled": next.Enabled, "port": next.Port, "transports": next.Transports,
		"previous": map[string]any{"enabled": cur.Enabled, "port": cur.Port, "transports": cur.Transports}}
	if s.d.DB == nil {
		if err := apply(); err != nil {
			return ProtocolView{}, err
		}
		ov[id] = next
		return s.view(m, ov), nil
	}
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		if err := s.repo.upsertOverride(ctx, tx, id, next, p.UserID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "gateway.protocol.update", "protocol", id)
		e.TenantID = uuid.Nil // server-level
		e.Details = details
		if err := audit.Record(ctx, tx, e); err != nil {
			return err
		}
		return apply() // commit only when the listener is (re)bound
	})
	if err != nil {
		return ProtocolView{}, err
	}
	ov[id] = next
	return s.view(m, ov), nil
}

// ---------------------------------------------------------------- connections

// ConnectionsView is GET /admin/connections.
type ConnectionsView struct {
	Stats    gw.Stats           `json:"stats"`
	Sessions []session.Snapshot `json:"sessions"`
}

// Connections returns runtime statistics and (bounded) session list.
func (s *Service) Connections(ctx context.Context, f session.Filter) (ConnectionsView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return ConnectionsView{}, err
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 1000
	}
	snaps := s.gw.P.Table.Snapshots(f)
	if snaps == nil {
		snaps = []session.Snapshot{}
	}
	return ConnectionsView{Stats: s.gw.Stats(), Sessions: snaps}, nil
}

// ---------------------------------------------------------------- packets

// PacketView is one inspected packet (payload as redacted hex).
type PacketView struct {
	session.Packet
	Hex string `json:"hex"`
}

// PacketQuery selects packets for the inspector.
type PacketQuery struct {
	Protocol string
	UniqueID string
	BeforeID int64
	Limit    int
	Source   string // db (default when persistence exists) | memory
}

// Packets returns captured packets newest first.
func (s *Service) Packets(ctx context.Context, q PacketQuery) ([]PacketView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 500 {
		q.Limit = 500
	}
	switch q.Source {
	case "", "db", "memory":
	default:
		return nil, httpx.Invalid("source", "must be db|memory")
	}
	var ps []session.Packet
	if s.d.DB != nil && q.Source != "memory" {
		var err error
		ps, err = s.repo.listPackets(ctx, PacketFilter{Protocol: q.Protocol, UniqueID: q.UniqueID, BeforeID: q.BeforeID, Limit: q.Limit})
		if err != nil {
			return nil, err
		}
	} else {
		ps = s.gw.P.Capture.Recent(session.RecentFilter{Protocol: q.Protocol, UniqueID: q.UniqueID, Limit: q.Limit})
	}
	out := make([]PacketView, 0, len(ps))
	for _, p := range ps {
		out = append(out, PacketView{Packet: p, Hex: hex.EncodeToString(p.Data)})
	}
	return out, nil
}

// Replay runs an isolated decode (no persistence) and audits the request.
func (s *Service) Replay(ctx context.Context, req gw.ReplayRequest) (gw.ReplayResult, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return gw.ReplayResult{}, err
	}
	if req.Protocol == "" {
		return gw.ReplayResult{}, httpx.Invalid("protocol", "required")
	}
	if _, ok := s.d.Registry.Manifest(req.Protocol); !ok {
		return gw.ReplayResult{}, httpx.NotFound("protocol")
	}
	if req.Hex == "" && req.HTTP == nil {
		return gw.ReplayResult{}, httpx.Invalid("hex", "hex or http required")
	}
	res, err := gw.Replay(ctx, s.d.Registry, req, s.d.Config.Gateway.MaxFrameBytes)
	if errors.Is(err, gw.ErrReplayInput) {
		return res, httpx.ErrValidation.WithDetails([]httpx.FieldError{{Field: "hex", Message: err.Error()}})
	}
	if err != nil {
		return res, err
	}
	if s.d.DB != nil {
		e := audit.FromContext(ctx, "gateway.packet.replay", "protocol", req.Protocol)
		e.TenantID = uuid.Nil
		e.Details = map[string]any{"bytes": len(req.Hex) / 2, "frames": len(res.Frames)}
		aerr := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error { return audit.Record(ctx, tx, e) })
		if aerr != nil {
			s.d.Log.Warn("gateway replay audit failed", "err", aerr)
		}
	}
	return res, nil
}

// ---------------------------------------------------------------- unknown devices

// ListUnknown returns unknown identifiers (persisted attempts, plus
// in-memory quarantine state when persistence is off).
// ListUnknown lists unknown devices, optionally filtered by protocol and by
// exact identifier (uniqueID, used by the device form's IMEI check).
func (s *Service) ListUnknown(ctx context.Context, protocolID, uniqueID string, page httpx.Page) ([]UnknownDevice, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	if s.d.DB != nil {
		return s.repo.listUnknown(ctx, protocolID, uniqueID, page.Limit+1, page.Offset)
	}
	var out []UnknownDevice
	for _, e := range s.gw.P.Quarantine.Entries() {
		if e.Kind != "id" {
			continue
		}
		proto, uid, _ := strings.Cut(e.Key, "|")
		if (protocolID != "" && proto != protocolID) || (uniqueID != "" && uid != uniqueID) {
			continue
		}
		u := UnknownDevice{UniqueID: uid, Protocol: proto, FirstSeen: e.FirstSeen, LastSeen: e.LastSeen, Count: int64(e.Count), Quarantined: e.Quarantined}
		if e.Quarantined {
			until := e.Until
			u.QuarantinedUntil = &until
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	if page.Offset >= len(out) {
		return nil, nil
	}
	out = out[page.Offset:]
	if len(out) > page.Limit+1 {
		out = out[:page.Limit+1]
	}
	return out, nil
}

// RegisterUnknownInput is the POST /admin/unknown-devices/{uniqueId}/register body.
type RegisterUnknownInput struct {
	TenantID uuid.UUID `json:"tenantId"`
	Name     string    `json:"name"`
	Protocol string    `json:"protocol"`
}

// RegisterUnknown creates the device through the devices module, removes
// the unknown record and lifts the quarantine.
func (s *Service) RegisterUnknown(ctx context.Context, uid string, in RegisterUnknownInput) (contracts.DeviceRef, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return contracts.DeviceRef{}, err
	}
	var v httpx.Validation
	v.Check(uid != "" && len(uid) <= 128 && !strings.ContainsAny(uid, " \t\r\n"), "uniqueId", "invalid identifier")
	v.Check(in.TenantID != uuid.Nil, "tenantId", "required")
	v.Check(len(in.Name) <= 200, "name", "at most 200 characters")
	if err := v.Err(); err != nil {
		return contracts.DeviceRef{}, err
	}
	if s.d.Devices == nil {
		return contracts.DeviceRef{}, httpx.Unavailable("device directory not available")
	}
	proto := in.Protocol
	if s.d.DB != nil {
		p, found, err := s.repo.unknownProtocol(ctx, uid)
		if err != nil {
			return contracts.DeviceRef{}, err
		}
		if !found {
			return contracts.DeviceRef{}, httpx.NotFound("unknown device")
		}
		if proto == "" {
			proto = p
		}
	}
	ref, err := s.d.Devices.RegisterUnknown(ctx, in.TenantID, uid, proto, in.Name)
	if err != nil {
		if database.IsUniqueViolation(err) {
			return contracts.DeviceRef{}, httpx.Conflict("device identifier already registered")
		}
		if database.IsForeignKeyViolation(err) {
			return contracts.DeviceRef{}, httpx.Invalid("tenantId", "unknown tenant")
		}
		return contracts.DeviceRef{}, err
	}
	s.gw.P.Quarantine.Clear(uid)
	if s.d.DB != nil {
		err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			if _, err := s.repo.deleteUnknown(ctx, tx, uid); err != nil {
				return err
			}
			e := audit.FromContext(ctx, "gateway.unknown.register", "device", ref.DeviceID.String())
			e.TenantID = in.TenantID
			e.Details = map[string]any{"uniqueId": uid, "protocol": proto, "name": in.Name}
			return audit.Record(ctx, tx, e)
		})
		if err != nil {
			return ref, err
		}
	}
	return ref, nil
}

// DeleteUnknown discards the unknown record and lifts the quarantine so the
// device may try again.
func (s *Service) DeleteUnknown(ctx context.Context, uid string) error {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return err
	}
	tracked := false
	for _, e := range s.gw.P.Quarantine.Entries() {
		if e.Kind == "id" && strings.HasSuffix(e.Key, "|"+uid) {
			tracked = true
		}
	}
	s.gw.P.Quarantine.Clear(uid)
	if s.d.DB == nil {
		if !tracked {
			return httpx.NotFound("unknown device")
		}
		return nil
	}
	return s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		n, err := s.repo.deleteUnknown(ctx, tx, uid)
		if err != nil {
			return err
		}
		if n == 0 && !tracked {
			return httpx.NotFound("unknown device")
		}
		e := audit.FromContext(ctx, "gateway.unknown.delete", "unknownDevice", uid)
		e.TenantID = uuid.Nil
		e.Details = map[string]any{"rows": n}
		return audit.Record(ctx, tx, e)
	})
}

// Purge applies capture and unknown-device retention (scheduled job).
func (s *Service) Purge(ctx context.Context) error {
	if s.d.DB == nil {
		return nil
	}
	ret := s.d.Config.Gateway.CaptureRetention.Duration
	if ret <= 0 {
		ret = 24 * time.Hour
	}
	now := s.d.Now()
	c, u, err := s.repo.purge(ctx, now.Add(-ret), now.Add(-s.d.UnknownRetention))
	if c+u > 0 {
		s.d.Log.Info("gateway retention", "captures", c, "unknownDevices", u)
	}
	return err
}
