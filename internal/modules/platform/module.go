// Package platform exposes the runtime health, readiness and metrics
// endpoints (TC-01-009) and owns the platform lifecycle pieces (outbox,
// scheduler, outbox purge job) as a module in the registry.
package platform

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Check is a named readiness probe.
type Check func(ctx context.Context) error

// Deps are injected dependencies.
type Deps struct {
	DB        *database.DB
	Outbox    *outbox.Outbox
	Scheduler *scheduler.Scheduler
	Metrics   *metrics.Metrics
	Version   string
	// MetricsToken optionally protects /metrics with a bearer token
	// (config metrics.token).
	MetricsToken string
	// MetricsAllowedCIDRs optionally restricts /metrics to client addresses
	// (CIDRs or single IPs; config metrics.allowedCidrs). The client address
	// is httpx.ClientIP (server.trustedProxies aware), else RemoteAddr.
	MetricsAllowedCIDRs []string
}

// Module is the platform module.
type Module struct {
	d       Deps
	mu      sync.RWMutex
	checks  map[string]Check
	ready   atomic.Bool
	started time.Time
}

// New creates the module.
func New(d Deps) *Module { return &Module{d: d, checks: map[string]Check{}} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{ID: "platform", Version: "1.0.0", Required: true, Dependencies: []string{"foundation"},
		Routes:      []string{"/healthz", "/readyz", "/metrics"},
		OwnedTables: []string{"tenants", "outbox", "scheduled_jobs", "audit_log", "server_settings", "module_state"},
		Description: "Config, module graph, database, outbox, scheduler, health and metrics"}
}

// AddCheck registers a readiness probe (database, migrations, listeners…).
func (m *Module) AddCheck(name string, c Check) {
	m.mu.Lock()
	m.checks[name] = c
	m.mu.Unlock()
}

// SetReady flips readiness once startup completed (or false on shutdown).
func (m *Module) SetReady(v bool) { m.ready.Store(v) }

// Start registers the database check. Workers (outbox consumers and the
// scheduler) are started by StartWorkers once every module has started, so
// no consumer runs before the module that owns it is ready.
func (m *Module) Start(ctx context.Context) error {
	m.started = time.Now().UTC()
	if m.d.DB != nil {
		m.AddCheck("database", m.d.DB.Ping)
	}
	return nil
}

// StartWorkers starts the outbox workers and scheduler.
func (m *Module) StartWorkers(ctx context.Context) error {
	if m.d.Outbox != nil {
		if err := m.d.Outbox.Start(ctx); err != nil {
			return err
		}
	}
	if m.d.Scheduler != nil {
		return m.d.Scheduler.Start(ctx)
	}
	return nil
}

// Stop marks the server unready. Workers are stopped by StopWorkers before
// the module registry stops dependents.
func (m *Module) Stop(ctx context.Context) error {
	m.SetReady(false)
	return nil
}

// StopWorkers stops the scheduler then the outbox workers; leased rows are
// recovered after lease expiry, so in-flight work is never lost.
func (m *Module) StopWorkers(ctx context.Context) error {
	if m.d.Scheduler != nil {
		_ = m.d.Scheduler.Stop(ctx)
	}
	if m.d.Outbox != nil {
		return m.d.Outbox.Stop(ctx)
	}
	return nil
}

// Jobs implements module.JobProvider: outbox purge.
func (m *Module) Jobs() []scheduler.Job {
	if m.d.Outbox == nil {
		return nil
	}
	return []scheduler.Job{{Name: "platform.outbox-purge", Every: time.Hour, Run: func(ctx context.Context) error {
		_, err := m.d.Outbox.Purge(ctx)
		return err
	}}}
}

// RootRoutes implements module.RootRouter.
func (m *Module) RootRoutes(r chi.Router) {
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": m.d.Version})
	})
	r.Get("/readyz", m.readyz)
	if m.d.Metrics != nil {
		h := m.d.Metrics.Handler()
		r.Get("/metrics", m.metricsGuard(h).ServeHTTP)
	}
}

func (m *Module) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	m.mu.RLock()
	checks := make(map[string]Check, len(m.checks))
	for k, v := range m.checks {
		checks[k] = v
	}
	m.mu.RUnlock()
	results := map[string]string{}
	ok := m.ready.Load()
	if !ok {
		results["startup"] = "not ready"
	}
	for name, c := range checks {
		if err := c(ctx); err != nil {
			results[name] = err.Error()
			ok = false
		} else {
			results[name] = "ok"
		}
	}
	status := http.StatusOK
	if !ok {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]any{"ready": ok, "checks": results, "startedAt": m.started})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// metricsGuard applies the optional address allowlist (403) and bearer
// token (401) to the metrics handler; both unset leaves it open.
func (m *Module) metricsGuard(next http.Handler) http.Handler {
	allowed := parsePrefixes(m.d.MetricsAllowedCIDRs)
	want := []byte("Bearer " + m.d.MetricsToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if len(m.d.MetricsAllowedCIDRs) > 0 && !addrAllowed(requestIP(r), allowed) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if m.d.MetricsToken != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parsePrefixes(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range list {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(s); err == nil {
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out
}

func requestIP(r *http.Request) string {
	if ip := httpx.ClientIP(r.Context()); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func addrAllowed(ip string, allowed []netip.Prefix) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range allowed {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
