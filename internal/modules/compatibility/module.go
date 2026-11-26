// Package compatibility implements TC-29: the Traccar 6.17.0 compatible
// REST (/api/*) and WebSocket (/api/socket) adapters, the traccar.xml
// configuration translator and the offline Traccar database importer.
//
// The REST adapter owns no business logic. Every upstream request is
// authenticated with the injected auth.Authenticator (upstream session
// semantics), translated into an in-process request to the native /api/v1
// handler (SetNative) carrying the same principal and credential, and the
// native JSON is transformed into the exact upstream JSON shape (numeric
// ids = native legacyId, upstream field names, knots, base64 calendars,
// WKT geofences). Numeric id ↔ UUID resolution uses the documented
// read-only ADR-012 exception (ids.go: whitelisted table → legacy_id
// lookups in tenant scope); entity data is never read from other modules'
// tables at runtime.
package compatibility

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/module"
)

// UpstreamVersion is the pinned reference version reported by GET /api/server
// (clients gate features on it); the TrackCore build version is reported in
// server attributes.trackcoreVersion.
const UpstreamVersion = "6.17.0"

// Deps are the injected dependencies.
type Deps struct {
	// DB is used only for the ADR-012 legacy-id lookups (ids.go), the health
	// probe and, by the importer, owner-credential migration writes.
	DB *database.DB
	// Auth authenticates upstream sessions, tokens and Basic credentials.
	Auth auth.Authenticator
	// CSRFToken returns the CSRF token of a cookie session (identity
	// Service.CSRFToken). Required when the native handler enforces CSRF
	// (production: identity Middleware); without it unsafe cookie-session
	// requests fail natively with 403 csrf_failed.
	CSRFToken func(ctx context.Context, p *auth.Principal) (string, error)
	// DeviceAccess filters /api/socket live updates (devices module).
	DeviceAccess auth.DeviceAccess
	// Bus delivers live updates for /api/socket (optional: without it the
	// socket only sends the snapshot and keepalives).
	Bus *eventbus.Bus
	// Config supplies server.enableTraccarApi, server.publicUrl,
	// security.allowedOrigins and tracking.wsRevalidateEvery.
	Config config.Config
	// Version is the TrackCore build version (reported in server attributes).
	Version string
	// NativePrefix is prepended to native paths ("" when the native handler
	// is the /api/v1 router itself, "/api/v1" when it is the root handler).
	NativePrefix string
	// KeepAlive is the /api/socket keepalive period (default 30 s; upstream
	// sends {} from ConnectionManager's keepalive timer).
	KeepAlive time.Duration
	Log       *slog.Logger
	Now       func() time.Time
}

// Module is the compatibility module.
type Module struct {
	module.Base
	d   Deps
	log *slog.Logger

	mu     sync.RWMutex
	native http.Handler

	basic *basicCache
	ids   resolver

	sockMu  sync.Mutex
	sockets map[*socket]struct{}
	closing bool
}

// New constructs the module. The native handler is injected later with
// SetNative because it is built after all modules mounted their routes.
func New(d Deps) *Module {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.KeepAlive <= 0 {
		d.KeepAlive = 30 * time.Second
	}
	m := &Module{d: d, log: d.Log.With("module", "compatibility"), basic: newBasicCache(5*time.Minute, 1024),
		sockets: map[*socket]struct{}{}}
	m.ids = &idResolver{db: d.DB}
	return m
}

// SetNative injects the in-process native /api/v1 handler.
func (m *Module) SetNative(h http.Handler) {
	m.mu.Lock()
	m.native = h
	m.mu.Unlock()
}

func (m *Module) nativeHandler() http.Handler {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.native
}

// Enabled reports whether the upstream API is enabled by configuration.
func (m *Module) Enabled() bool { return m.d.Config.Server.EnableTraccarAPI }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "compatibility", Version: "1.0.0", Required: false,
		Dependencies: []string{"foundation"},
		Permissions:  []string{},
		Routes:       []string{"/api/*", "/api/socket"},
		OwnedTables:  []string{"import_batches", "import_id_map", "import_checkpoints"},
		Description:  "Traccar 6.17.0 compatible REST/WebSocket adapters, traccar.xml translation and database importer",
	}
}

// Start implements module.Module.
func (m *Module) Start(context.Context) error {
	m.sockMu.Lock()
	m.closing = false
	m.sockMu.Unlock()
	return nil
}

// Stop closes all upstream WebSocket connections (1001 going away).
func (m *Module) Stop(context.Context) error {
	m.sockMu.Lock()
	m.closing = true
	socks := make([]*socket, 0, len(m.sockets))
	for s := range m.sockets {
		socks = append(socks, s)
	}
	m.sockMu.Unlock()
	for _, s := range socks {
		s.shutdown()
	}
	return nil
}

// RootRoutes implements module.RootRouter: explicit upstream paths only
// (never /api/v1/*). Nothing is mounted when server.enableTraccarApi=false.
func (m *Module) RootRoutes(r chi.Router) {
	if !m.Enabled() {
		return
	}
	m.mountUpstream(r)
}
