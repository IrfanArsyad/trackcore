// Package operations implements TC-30 runtime pieces that belong to the
// single-binary deployment: serving the embedded Vue UI (TC-30-001),
// structured, redacting logs and operational Prometheus collectors
// (TC-30-007), the external-provider inventory, reachability probes and
// offline-readiness findings (TC-30-008) and the secure configuration
// wizard used by scripts/setup (TC-30-003).
//
// Deployment artefacts (Dockerfile, compose.yaml, deploy/, docs/runbooks)
// live at the application root; the tests in this package validate them.
package operations

import (
	"context"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
	"trackcore/internal/webassets"
)

// ProbeJobName is the scheduled external-provider reachability probe.
const ProbeJobName = "operations.provider-probe"

// Deps are the injected dependencies. Everything except Config is optional.
type Deps struct {
	Config    config.Config
	DB        *database.DB
	Outbox    *outbox.Outbox
	Scheduler *scheduler.Scheduler
	Bus       *eventbus.Bus
	Metrics   *metrics.Metrics
	// UI is the embedded UI build; defaults to webassets.FS().
	UI fs.FS
	// DynamicOrigins optionally extends the UI CSP at runtime (e.g. from
	// admin map settings); see webassets.Options.DynamicOrigins.
	DynamicOrigins func() []string
	Version        string
	Log            *slog.Logger
	Now            func() time.Time
	// ProbeInterval defaults to 5 minutes; ProbeTimeout to 5 seconds.
	ProbeInterval time.Duration
	ProbeTimeout  time.Duration
	// Dial overrides the probe dialer (tests).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Module is the operations module.
type Module struct {
	d      Deps
	ui     http.Handler
	probes *Prober

	once sync.Once
}

// New constructs the module.
func New(d Deps) *Module {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.UI == nil {
		d.UI = webassets.FS()
	}
	if d.ProbeInterval <= 0 {
		d.ProbeInterval = 5 * time.Minute
	}
	if d.ProbeTimeout <= 0 {
		d.ProbeTimeout = 5 * time.Second
	}
	m := &Module{d: d}
	m.ui = webassets.Handler(d.UI, webassets.Options{Origins: MapOrigins(d.Config.Map), DynamicOrigins: d.DynamicOrigins})
	m.probes = NewProber(Inventory(d.Config), ProberOptions{Timeout: d.ProbeTimeout, Dial: d.Dial, Log: d.Log, Now: d.Now})
	return m
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "operations", Version: "1.0.0", Required: true,
		Dependencies: []string{"platform"},
		Routes:       []string{"/ (embedded UI, GET/HEAD fallback)"},
		OwnedTables:  []string{},
		Description:  "Embedded UI, structured logs, operational metrics, external-provider probes, setup wizard",
	}
}

// Start registers collectors (once) and logs the deployment posture.
func (m *Module) Start(ctx context.Context) error {
	m.once.Do(func() {
		if m.d.Metrics != nil {
			m.d.Metrics.Registry.MustRegister(NewCollector(CollectorSources{
				Version: m.d.Version, DB: m.d.DB, Outbox: m.d.Outbox, Scheduler: m.d.Scheduler, Bus: m.d.Bus,
				Volumes: Volumes(m.d.Config), UI: webassets.Status(m.d.UI), Probes: m.probes, Now: m.d.Now,
			}))
		}
	})
	st := webassets.Status(m.d.UI)
	if !st.Present || st.Placeholder {
		m.d.Log.Warn("web UI not embedded: serving placeholder page; build with `make build`", "files", st.Files)
	}
	enabled := []string{}
	for _, p := range m.probes.Providers() {
		if p.Enabled {
			enabled = append(enabled, p.Name)
		}
	}
	findings := OfflineFindings(m.d.Config)
	m.d.Log.Info("external providers", "enabled", strings.Join(enabled, ","), "offlineReady", len(findings) == 0)
	for _, f := range findings {
		m.d.Log.Info("offline readiness", "provider", f.Provider, "finding", f.Message)
	}
	return nil
}

// Stop implements module.Module.
func (m *Module) Stop(context.Context) error { return nil }

// UIHandler returns the SPA handler (for wiring that mounts it itself,
// e.g. as the root router's NotFound handler).
func (m *Module) UIHandler() http.Handler { return m.ui }

// Prober exposes the external-provider prober (status for admin views).
func (m *Module) Prober() *Prober { return m.probes }

// RootRoutes implements module.RootRouter: the UI is the GET/HEAD
// catch-all at the server root. More specific routes (/api, /ws, /healthz,
// /readyz, /metrics) registered by other modules take precedence in chi;
// unmatched reserved prefixes still return a JSON 404 from the handler.
func (m *Module) RootRoutes(r chi.Router) {
	r.Method(http.MethodGet, "/*", m.ui)
	r.Method(http.MethodHead, "/*", m.ui)
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{
		Name: ProbeJobName, Every: m.d.ProbeInterval, Timeout: time.Minute, RunAtStart: true,
		Run: func(ctx context.Context) error { m.probes.ProbeAll(ctx); return nil },
	}}
}
