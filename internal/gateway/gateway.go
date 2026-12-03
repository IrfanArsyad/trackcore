// Package gateway runs the device protocol listeners (TC-03): it turns
// listener specs (config protocols.* plus admin overrides) into TCP, UDP and
// HTTP servers bound to the protocol adapters of the registry, validates
// port conflicts before binding and reports bind failures clearly, restarts
// individual protocols (admin TC-26-002) with graceful drain, implements
// contracts.SessionRouter for the commands module and offers isolated
// replay decoding for the packet inspector (TC-26-004).
//
// The gateway does not touch the database: persistence of unknown devices
// and packet captures goes through session.UnknownStore/CaptureStore
// implemented by the gateway module.
package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/metrics"
	gwhttp "trackcore/internal/gateway/http"
	"trackcore/internal/gateway/session"
	"trackcore/internal/gateway/tcp"
	"trackcore/internal/gateway/udp"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
)

// Spec is the effective listener configuration of one protocol.
type Spec struct {
	Protocol   string               `json:"protocol"`
	Host       string               `json:"host,omitempty"`
	Port       int                  `json:"port"`
	Transports []protocol.Transport `json:"transports"`
	TLS        bool                 `json:"tls,omitempty"`
	// IdleTimeout overrides gateway.idleTimeout (protocols.<id>.timeout);
	// the adapter manifest IdleTimeout applies when both are zero.
	IdleTimeout time.Duration     `json:"idleTimeout,omitempty"`
	Options     map[string]string `json:"options,omitempty"`
}

// Address renders host:port.
func (s Spec) Address() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

// Override is a persisted admin override of a protocol's listener settings.
type Override struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	Transports []string `json:"transports"`
}

// Deps are the gateway dependencies.
type Deps struct {
	Registry *registry.Registry
	Ingestor contracts.Ingestor
	Devices  contracts.DeviceDirectory
	Unknowns session.UnknownStore
	Captures session.CaptureStore
	Metrics  *metrics.Metrics
	Log      *slog.Logger
	Now      func() time.Time
	Gateway  config.GatewayConfig
	Tracking config.TrackingConfig
	// ServerHost/ServerPort is the API listener (conflict detection).
	ServerHost string
	ServerPort int
	// AllowEphemeralPorts accepts port 0 (kernel-assigned; tests, simulator).
	AllowEphemeralPorts bool
}

// Gateway manages protocol listeners and the shared pipeline.
type Gateway struct {
	d Deps
	P *session.Pipeline

	mu      sync.Mutex
	running map[string]*instance
	failed  map[string]string
	started bool
	tlsCfg  *tls.Config
}

type instance struct {
	spec      Spec
	tcp       *tcp.Server
	udp       *udp.Server
	http      *gwhttp.Server
	startedAt time.Time
}

// New builds a gateway and its pipeline (not yet listening).
func New(d Deps) (*Gateway, error) {
	if d.Registry == nil {
		return nil, errors.New("gateway: registry required")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	gc := d.Gateway
	var tenant uuid.UUID
	if d.Tracking.DefaultTenant != "" {
		t, err := uuid.Parse(d.Tracking.DefaultTenant)
		if err != nil {
			return nil, fmt.Errorf("gateway: tracking.defaultTenant must be a tenant UUID: %w", err)
		}
		tenant = t
	}
	if d.Tracking.RegisterUnknown && tenant == uuid.Nil {
		return nil, errors.New("gateway: tracking.registerUnknown requires tracking.defaultTenant")
	}
	var registerRe *regexp.Regexp
	if d.Tracking.RegisterUnknown && d.Tracking.RegisterUnknownRegex != "" {
		re, err := regexp.Compile(`^(?:` + d.Tracking.RegisterUnknownRegex + `)$`)
		if err != nil {
			return nil, fmt.Errorf("gateway: tracking.registerUnknownRegex: %w", err)
		}
		registerRe = re
	}
	gm := session.NewMetrics(d.Metrics)
	p := session.NewPipeline(&session.Pipeline{
		Cfg: session.Config{RegisterUnknown: d.Tracking.RegisterUnknown, RegisterFilter: registerRe, DefaultTenant: tenant,
			WriteTimeout: gc.WriteTimeout.Duration},
		Ingestor: d.Ingestor, Devices: d.Devices, Unknowns: d.Unknowns,
		Limiter: session.NewLimiter(gc.MaxConnections, gc.MaxConnectionsPerIP),
		Pool:    session.NewPool(gc.IngestWorkers, gc.IngestQueue),
		Quarantine: session.NewQuarantine(session.QuarantineConfig{After: gc.QuarantineAfter,
			Duration: gc.QuarantineDuration.Duration, Rate: gc.UnknownRateLimit}, d.Now),
		Metrics: gm, Log: d.Log.With("component", "gateway"), Now: d.Now,
	})
	g := &Gateway{d: d, P: p, running: map[string]*instance{}, failed: map[string]string{}}
	p.Capture = session.NewCapture(session.CaptureConfig{Enabled: gc.CapturePackets, MaxBytes: gc.CaptureMaxBytes,
		Mask: g.optionFlag("captureMask"), Skip: g.optionFlag("captureDisabled")}, d.Captures, p.Log)
	return g, nil
}

// optionFlag reads a boolean protocol option from the running spec.
func (g *Gateway) optionFlag(key string) func(string) bool {
	return func(protocolID string) bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		in := g.running[protocolID]
		if in == nil {
			return false
		}
		switch strings.ToLower(in.spec.Options[key]) {
		case "true", "1", "yes", "on":
			return true
		}
		return false
	}
}

// Pipeline returns the shared pipeline.
func (g *Gateway) Pipeline() *session.Pipeline { return g.P }

// ---------------------------------------------------------------- specs

// SpecsFromConfig merges config protocols.* with persisted overrides and
// returns the enabled listener specs sorted by protocol.
func SpecsFromConfig(cfg config.Config, overrides map[string]Override, reg *registry.Registry) []Spec {
	ids := map[string]bool{}
	for id := range cfg.Protocols {
		ids[id] = true
	}
	for id := range overrides {
		ids[id] = true
	}
	var out []Spec
	for id := range ids {
		pc, hasCfg := cfg.Protocols[id]
		enabled := hasCfg && pc.Enabled
		port := pc.Port
		transports := pc.Transports
		if ov, ok := overrides[id]; ok {
			enabled, port = ov.Enabled, ov.Port
			if len(ov.Transports) > 0 {
				transports = ov.Transports
			}
		}
		if !enabled {
			continue
		}
		if port == 0 && reg != nil {
			if m, ok := reg.Manifest(id); ok {
				port = m.DefaultPort
			}
		}
		sp := Spec{Protocol: id, Host: pc.Host, Port: port, TLS: pc.TLS, IdleTimeout: pc.Timeout.Duration, Options: pc.Options}
		for _, t := range transports {
			sp.Transports = append(sp.Transports, protocol.Transport(strings.ToLower(t)))
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Protocol < out[j].Protocol })
	return out
}

// ConflictError lists listener configuration problems.
type ConflictError struct{ Problems []string }

func (e *ConflictError) Error() string {
	return "gateway: invalid listener configuration: " + strings.Join(e.Problems, "; ")
}

func hostsOverlap(a, b string) bool {
	wild := func(h string) bool { return h == "" || h == "0.0.0.0" || h == "::" || h == "[::]" }
	return wild(a) || wild(b) || strings.EqualFold(a, b)
}

// Resolve fills default transports from the manifest and validates one spec.
func Resolve(sp Spec, reg *registry.Registry) (Spec, error) { return resolve(sp, reg, false) }

func resolve(sp Spec, reg *registry.Registry, ephemeral bool) (Spec, error) {
	m, ok := reg.Manifest(sp.Protocol)
	if !ok {
		return sp, fmt.Errorf("protocols.%s: unknown protocol", sp.Protocol)
	}
	if m.Status == protocol.StatusCandidate {
		return sp, fmt.Errorf("protocols.%s: no adapter implemented (candidate only)", sp.Protocol)
	}
	if (sp.Port <= 0 && !(ephemeral && sp.Port == 0)) || sp.Port > 65535 {
		return sp, fmt.Errorf("protocols.%s.port must be 1-65535", sp.Protocol)
	}
	if len(sp.Transports) == 0 {
		sp.Transports = append([]protocol.Transport(nil), m.Transports...)
	}
	seen := map[protocol.Transport]bool{}
	for _, t := range sp.Transports {
		if !m.HasTransport(t) {
			return sp, fmt.Errorf("protocols.%s: transport %q not supported (supported: %v)", sp.Protocol, t, m.Transports)
		}
		if seen[t] {
			return sp, fmt.Errorf("protocols.%s: duplicate transport %q", sp.Protocol, t)
		}
		seen[t] = true
	}
	return sp, nil
}

// Validate checks specs for unknown protocols, unsupported transports and
// port conflicts (between protocols and with the API server), mirroring
// config.Validate: two enabled protocols never share a port.
func Validate(specs []Spec, reg *registry.Registry, serverHost string, serverPort int) ([]Spec, error) {
	return validate(specs, reg, serverHost, serverPort, false)
}

func validate(specs []Spec, reg *registry.Registry, serverHost string, serverPort int, ephemeral bool) ([]Spec, error) {
	var problems []string
	out := make([]Spec, 0, len(specs))
	seen := map[string]bool{}
	for _, sp := range specs {
		if seen[sp.Protocol] {
			problems = append(problems, fmt.Sprintf("protocols.%s: duplicate listener spec", sp.Protocol))
			continue
		}
		seen[sp.Protocol] = true
		r, err := resolve(sp, reg, ephemeral)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		out = append(out, r)
	}
	for i := range out {
		if out[i].Port == 0 {
			continue // ephemeral ports never conflict
		}
		if serverPort > 0 && out[i].Port == serverPort && hostsOverlap(out[i].Host, serverHost) {
			problems = append(problems, fmt.Sprintf("port conflict: protocols.%s.port %d already used by server", out[i].Protocol, serverPort))
		}
		for j := 0; j < i; j++ {
			if out[i].Port == out[j].Port && hostsOverlap(out[i].Host, out[j].Host) {
				problems = append(problems, fmt.Sprintf("port conflict: protocols.%s.port %d already used by protocols.%s",
					out[i].Protocol, out[i].Port, out[j].Protocol))
			}
		}
	}
	if len(problems) > 0 {
		return out, &ConflictError{Problems: problems}
	}
	return out, nil
}

// ---------------------------------------------------------------- lifecycle

// Start starts the pool and capture and binds all specs. When any listener
// fails (conflict or bind error) every listener started by this call is
// stopped and the joined error is returned.
func (g *Gateway) Start(ctx context.Context, specs []Spec) error {
	g.mu.Lock()
	if !g.started {
		g.P.Pool.Start()
		g.P.Capture.Start()
		g.started = true
	}
	g.mu.Unlock()
	resolved, err := validate(specs, g.d.Registry, g.d.ServerHost, g.d.ServerPort, g.d.AllowEphemeralPorts)
	if err != nil {
		return err
	}
	var errs []error
	var started []string
	for _, sp := range resolved {
		in, err := g.bind(sp)
		g.mu.Lock()
		if err != nil {
			g.failed[sp.Protocol] = err.Error()
			errs = append(errs, err)
		} else {
			delete(g.failed, sp.Protocol)
			g.running[sp.Protocol] = in
			started = append(started, sp.Protocol)
		}
		g.mu.Unlock()
	}
	if len(errs) > 0 {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.drainTimeout())
		defer cancel()
		for _, id := range started {
			g.stopProtocol(sctx, id)
		}
		return errors.Join(errs...)
	}
	for _, sp := range resolved {
		g.P.Log.Info("gateway listener started", "protocol", sp.Protocol, "address", sp.Address(), "transports", sp.Transports)
	}
	return nil
}

func (g *Gateway) drainTimeout() time.Duration {
	if d := g.d.Gateway.DrainTimeout.Duration; d > 0 {
		return d
	}
	return 10 * time.Second
}

func (g *Gateway) tlsConfig() (*tls.Config, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tlsCfg != nil {
		return g.tlsCfg, nil
	}
	if g.d.Gateway.TLSCertFile == "" || g.d.Gateway.TLSKeyFile == "" {
		return nil, errors.New("gateway.tlsCertFile and gateway.tlsKeyFile are required for device TLS")
	}
	cert, err := tls.LoadX509KeyPair(g.d.Gateway.TLSCertFile, g.d.Gateway.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("gateway: load device TLS certificate: %w", err)
	}
	g.tlsCfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	return g.tlsCfg, nil
}

func (g *Gateway) bind(sp Spec) (*instance, error) {
	gc := g.d.Gateway
	in := &instance{spec: sp, startedAt: g.d.Now()}
	var tlsCfg *tls.Config
	if sp.TLS {
		c, err := g.tlsConfig()
		if err != nil {
			return nil, fmt.Errorf("protocols.%s: %w", sp.Protocol, err)
		}
		tlsCfg = c
	}
	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if in.tcp != nil {
			_ = in.tcp.Shutdown(ctx)
		}
		if in.udp != nil {
			_ = in.udp.Shutdown(ctx)
		}
		if in.http != nil {
			_ = in.http.Shutdown(ctx)
		}
	}
	for _, t := range sp.Transports {
		var err error
		switch t {
		case protocol.TCP:
			a, ok := g.d.Registry.Adapter(sp.Protocol)
			if !ok {
				err = fmt.Errorf("protocols.%s: no stream adapter", sp.Protocol)
				break
			}
			in.tcp, err = tcp.Listen(tcp.Config{Protocol: sp.Protocol, Address: sp.Address(), Adapter: a,
				MaxFrame: gc.MaxFrameBytes, ReadBuffer: gc.ReadBufferBytes, IdleTimeout: idle(sp, gc),
				IdentifyTimeout: gc.IdentifyTimeout.Duration, FrameTimeout: gc.FrameTimeout.Duration,
				WriteTimeout: gc.WriteTimeout.Duration,
				Options:      sp.Options, TLS: tlsCfg}, g.P)
		case protocol.UDP:
			a, ok := g.d.Registry.Adapter(sp.Protocol)
			if !ok {
				err = fmt.Errorf("protocols.%s: no stream adapter", sp.Protocol)
				break
			}
			in.udp, err = udp.Listen(udp.Config{Protocol: sp.Protocol, Address: sp.Address(), Adapter: a,
				MaxDatagram: gc.MaxFrameBytes, PeerTTL: gc.UDPPeerTTL.Duration, MaxPeers: gc.UDPMaxPeers,
				WriteTimeout: gc.WriteTimeout.Duration, Options: sp.Options}, g.P)
		case protocol.HTTP:
			a, ok := g.d.Registry.HTTPAdapter(sp.Protocol)
			if !ok {
				err = fmt.Errorf("protocols.%s: no HTTP adapter", sp.Protocol)
				break
			}
			in.http, err = gwhttp.Listen(gwhttp.Config{Protocol: sp.Protocol, Address: sp.Address(), Adapter: a,
				MaxBody: int64(gc.MaxFrameBytes), IdleTTL: gc.UDPPeerTTL.Duration, MaxSessions: gc.UDPMaxPeers,
				CaptureBytes: gc.CaptureMaxBytes, Options: sp.Options, TLS: tlsCfg}, g.P)
		default:
			err = fmt.Errorf("protocols.%s: unknown transport %q", sp.Protocol, t)
		}
		if err != nil {
			cleanup()
			return nil, err
		}
	}
	return in, nil
}

func idle(sp Spec, gc config.GatewayConfig) time.Duration {
	if sp.IdleTimeout > 0 {
		return sp.IdleTimeout
	}
	return gc.IdleTimeout.Duration
}

// Apply reconfigures one protocol: sp == nil (or disabled) stops it. The old
// listener is drained (gateway.drainTimeout) before the new one binds; if
// binding fails the previous configuration is restored and the error
// returned.
func (g *Gateway) Apply(ctx context.Context, protocolID string, sp *Spec) error {
	var resolved Spec
	if sp != nil {
		sp.Protocol = protocolID
		others := []Spec{}
		g.mu.Lock()
		for id, in := range g.running {
			if id != protocolID {
				others = append(others, in.spec)
			}
		}
		g.mu.Unlock()
		all, err := validate(append(others, *sp), g.d.Registry, g.d.ServerHost, g.d.ServerPort, g.d.AllowEphemeralPorts)
		if err != nil {
			return err
		}
		resolved = all[len(all)-1]
	}
	g.mu.Lock()
	prev := g.running[protocolID]
	g.mu.Unlock()
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.drainTimeout())
	defer cancel()
	if prev != nil {
		g.stopProtocol(dctx, protocolID)
	}
	if sp == nil {
		g.mu.Lock()
		delete(g.failed, protocolID)
		g.mu.Unlock()
		return nil
	}
	in, err := g.bind(resolved)
	if err != nil {
		if prev != nil {
			if back, berr := g.bind(prev.spec); berr == nil {
				g.mu.Lock()
				g.running[protocolID] = back
				g.mu.Unlock()
			} else {
				g.mu.Lock()
				g.failed[protocolID] = berr.Error()
				g.mu.Unlock()
			}
		}
		return err
	}
	g.mu.Lock()
	g.running[protocolID] = in
	delete(g.failed, protocolID)
	g.mu.Unlock()
	g.P.Log.Info("gateway listener restarted", "protocol", protocolID, "address", resolved.Address(), "transports", resolved.Transports)
	return nil
}

// Restart drains and rebinds a running protocol with its current spec.
func (g *Gateway) Restart(ctx context.Context, protocolID string) error {
	g.mu.Lock()
	in := g.running[protocolID]
	g.mu.Unlock()
	if in == nil {
		return fmt.Errorf("gateway: protocol %s is not running", protocolID)
	}
	sp := in.spec
	return g.Apply(ctx, protocolID, &sp)
}

func (g *Gateway) stopProtocol(ctx context.Context, protocolID string) {
	g.mu.Lock()
	in := g.running[protocolID]
	delete(g.running, protocolID)
	g.mu.Unlock()
	if in == nil {
		return
	}
	var wg sync.WaitGroup
	shut := func(f func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f(ctx); err != nil {
				g.P.Log.Warn("gateway listener drain incomplete", "protocol", protocolID, "err", err)
			}
		}()
	}
	if in.tcp != nil {
		shut(in.tcp.Shutdown)
	}
	if in.udp != nil {
		shut(in.udp.Shutdown)
	}
	if in.http != nil {
		shut(in.http.Shutdown)
	}
	wg.Wait()
}

// Stop drains every listener (bounded by gateway.drainTimeout and ctx),
// stops the ingest pool after in-flight work and flushes captures.
func (g *Gateway) Stop(ctx context.Context) error {
	dctx, cancel := context.WithTimeout(ctx, g.drainTimeout())
	defer cancel()
	g.mu.Lock()
	ids := make([]string, 0, len(g.running))
	for id := range g.running {
		ids = append(ids, id)
	}
	started := g.started
	g.started = false
	g.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) { defer wg.Done(); g.stopProtocol(dctx, id) }(id)
	}
	wg.Wait()
	g.P.WaitCallbacks(dctx)
	var err error
	if started {
		err = g.P.Pool.Stop(dctx)
		g.P.Capture.Stop(dctx)
	}
	return err
}

// ---------------------------------------------------------------- status

// Listener is one bound socket.
type Listener struct {
	Transport string `json:"transport"`
	Address   string `json:"address"`
}

// Status is the runtime view of a protocol.
type Status struct {
	Protocol  string     `json:"protocol"`
	Running   bool       `json:"running"`
	Spec      *Spec      `json:"spec,omitempty"`
	Listeners []Listener `json:"listeners"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	Sessions  int        `json:"sessions"`
	UDP       *udp.Stats `json:"udp,omitempty"`
}

// Status returns the runtime state of protocolID.
func (g *Gateway) Status(protocolID string) Status {
	counts := g.P.Table.CountBy()
	g.mu.Lock()
	defer g.mu.Unlock()
	st := Status{Protocol: protocolID, Listeners: []Listener{}, Error: g.failed[protocolID]}
	for _, n := range counts[protocolID] {
		st.Sessions += n
	}
	in := g.running[protocolID]
	if in == nil {
		return st
	}
	sp := in.spec
	st.Running, st.Spec = true, &sp
	t := in.startedAt
	st.StartedAt = &t
	if in.tcp != nil {
		st.Listeners = append(st.Listeners, Listener{"tcp", in.tcp.Addr().String()})
	}
	if in.udp != nil {
		st.Listeners = append(st.Listeners, Listener{"udp", in.udp.Addr().String()})
		us := in.udp.Stats()
		st.UDP = &us
	}
	if in.http != nil {
		st.Listeners = append(st.Listeners, Listener{"http", in.http.Addr().String()})
	}
	return st
}

// Running returns the IDs of running protocols.
func (g *Gateway) Running() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, 0, len(g.running))
	for id := range g.running {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Specs returns the running specs.
func (g *Gateway) Specs() map[string]Spec {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]Spec, len(g.running))
	for id, in := range g.running {
		out[id] = in.spec
	}
	return out
}

// Addr returns the bound address of a protocol transport (tests, simulator).
func (g *Gateway) Addr(protocolID string, t protocol.Transport) (net.Addr, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	in := g.running[protocolID]
	if in == nil {
		return nil, false
	}
	switch {
	case t == protocol.TCP && in.tcp != nil:
		return in.tcp.Addr(), true
	case t == protocol.UDP && in.udp != nil:
		return in.udp.Addr(), true
	case t == protocol.HTTP && in.http != nil:
		return in.http.Addr(), true
	}
	return nil, false
}

// Stats is the gateway-wide admin view (GET /admin/connections).
type Stats struct {
	Sessions        int                                `json:"sessions"`
	Devices         int                                `json:"devicesOnline"`
	ByProtocol      map[string]map[string]int          `json:"byProtocol"`
	Counters        map[string]session.CounterSnapshot `json:"counters"`
	Pool            session.PoolStats                  `json:"ingest"`
	MaxConnections  int                                `json:"maxConnections"`
	MaxPerIP        int                                `json:"maxConnectionsPerIp"`
	DistinctIPs     int                                `json:"distinctIps"`
	Quarantined     int                                `json:"quarantined"`
	CaptureEnabled  bool                               `json:"captureEnabled"`
	CaptureSaved    uint64                             `json:"captureSaved"`
	CaptureDropped  uint64                             `json:"captureDropped"`
	RunningProtocol []string                           `json:"runningProtocols"`
}

// Stats returns runtime statistics.
func (g *Gateway) Stats() Stats {
	_, ips := g.P.Limiter.Stats()
	maxT, maxIP := g.P.Limiter.Limits()
	saved, dropped := g.P.Capture.Stats()
	return Stats{Sessions: g.P.Table.Count(), Devices: g.P.Table.Devices(), ByProtocol: g.P.Table.CountBy(),
		Counters: g.P.Metrics.Snapshot(), Pool: g.P.Pool.Stats(), MaxConnections: maxT, MaxPerIP: maxIP,
		DistinctIPs: ips, Quarantined: g.P.Quarantine.QuarantinedCount(), CaptureEnabled: g.P.Capture.Enabled(),
		CaptureSaved: saved, CaptureDropped: dropped, RunningProtocol: g.Running()}
}

// ---------------------------------------------------------------- SessionRouter

var _ contracts.SessionRouter = (*Gateway)(nil)

// Session implements contracts.SessionRouter.
func (g *Gateway) Session(deviceID uuid.UUID) (contracts.SessionInfo, bool) {
	s, ok := g.P.Table.ForDevice(deviceID)
	if !ok {
		return contracts.SessionInfo{}, false
	}
	return s.Info(), true
}

// SendCommand encodes cmd with the live session's adapter (capability
// checked, bounded output) and writes it through the session's serialized
// writer. Devices without a push-capable session return ErrDeviceOffline.
func (g *Gateway) SendCommand(ctx context.Context, deviceID uuid.UUID, cmd protocol.Command) error {
	s, ok := g.P.Table.ForDeviceWritable(deviceID)
	if !ok || s.Adapter() == nil {
		if q, ok := g.P.Table.ForDeviceQueueable(deviceID); ok {
			return g.queueCommand(q, cmd)
		}
		return contracts.ErrDeviceOffline
	}
	var out []byte
	var err error
	_ = s.WithProto(func(ps *protocol.Session) error {
		out, err = registry.EncodeBounded(s.Adapter(), s.Manifest(), cmd, ps)
		return nil
	})
	if err != nil {
		return err
	}
	wctx := ctx
	if _, has := ctx.Deadline(); !has {
		var cancel context.CancelFunc
		wctx, cancel = context.WithTimeout(ctx, g.P.Cfg.WriteTimeout)
		defer cancel()
	}
	if err := s.Write(wctx, out); err != nil {
		if errors.Is(err, session.ErrClosed) {
			return contracts.ErrDeviceOffline
		}
		return fmt.Errorf("gateway: write command: %w", err)
	}
	g.P.Metrics.Bytes(s.Protocol, session.Out, len(out))
	g.P.Capture.Record(session.Packet{Time: g.d.Now(), Protocol: s.Protocol, Transport: string(s.Transport),
		Direction: session.Out, Remote: s.Info().Remote, UniqueID: s.Identity(), Note: "command " + cmd.Type}, out)
	return nil
}

// queueCommand encodes cmd with the HTTP adapter and queues it for delivery
// in the response to the device's next request (upstream OsmAnd pull model).
func (g *Gateway) queueCommand(s *session.Session, cmd protocol.Command) error {
	enc, _ := s.HTTPAdapter().(protocol.HTTPCommandEncoder)
	var out []byte
	var err error
	_ = s.WithProto(func(ps *protocol.Session) error {
		out, err = registry.EncodeHTTPBounded(enc, s.Manifest(), cmd, ps)
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.QueueReply(out); err != nil {
		if errors.Is(err, session.ErrClosed) {
			return contracts.ErrDeviceOffline
		}
		return fmt.Errorf("gateway: queue command: %w", err)
	}
	return nil
}

// OnConnect implements contracts.SessionRouter.
func (g *Gateway) OnConnect(cb func(context.Context, contracts.DeviceRef)) { g.P.OnConnect(cb) }
