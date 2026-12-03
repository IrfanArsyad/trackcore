// Package app wires every TrackCore module into one process (ADR-001):
// configuration, database + migrations, platform workers, module graph,
// HTTP API/WebSocket server, embedded UI and device listeners.
//
// Lifecycle (docs/00-architecture.md): validate config → acquire migration
// lock → migrate → build module DAG → start modules → start workers and
// listeners → readiness. Shutdown: unready → stop listeners (drain) → stop
// HTTP → stop workers (leases recovered later) → stop modules in reverse
// order → close database.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
	"trackcore/internal/modules/admin"
	"trackcore/internal/modules/attributes"
	"trackcore/internal/modules/calendars"
	"trackcore/internal/modules/commands"
	"trackcore/internal/modules/compatibility"
	"trackcore/internal/modules/devices"
	"trackcore/internal/modules/drivers"
	"trackcore/internal/modules/events"
	"trackcore/internal/modules/forwarding"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/modules/gateway"
	"trackcore/internal/modules/geofences"
	"trackcore/internal/modules/history"
	"trackcore/internal/modules/identity"
	"trackcore/internal/modules/location"
	"trackcore/internal/modules/maintenance"
	"trackcore/internal/modules/media"
	"trackcore/internal/modules/notifications"
	"trackcore/internal/modules/operations"
	"trackcore/internal/modules/orders"
	"trackcore/internal/modules/platform"
	"trackcore/internal/modules/poi"
	"trackcore/internal/modules/positions"
	"trackcore/internal/modules/protocolsdk"
	"trackcore/internal/modules/reports"
	"trackcore/internal/modules/sharing"
	"trackcore/internal/modules/simulator"
	"trackcore/internal/modules/telemetry"
	"trackcore/internal/modules/tracking"
	"trackcore/internal/modules/trips"
	"trackcore/internal/modules/ui"
	"trackcore/internal/webassets"
	"trackcore/migrations"
	"trackcore/parity"
	"trackcore/protocols/all"

	"github.com/google/uuid"
)

// App is the assembled server.
type App struct {
	Cfg       config.Config
	Log       *slog.Logger
	Build     foundation.Build
	DB        *database.DB
	Metrics   *metrics.Metrics
	Bus       *eventbus.Bus
	Outbox    *outbox.Outbox
	Scheduler *scheduler.Scheduler
	Links     *auth.Links
	Registry  *module.Registry

	Platform  *platform.Module
	Identity  *identity.Module
	Devices   *devices.Module
	Positions *positions.Module
	Gateway   *gateway.Module
	Admin     *admin.Module
	Ops       *operations.Module
	Compat    *compatibility.Module

	// extra modules registered by optional wiring files (compatibility, quality).
	extras  []module.Module
	native  http.Handler // the /api/v1 handler (for in-process adapters)
	Handler http.Handler
	started time.Time
}

// Open connects to the database, applies migrations (when enabled) and
// assembles every module. It does not start anything.
func Open(ctx context.Context, cfg config.Config, log *slog.Logger, b foundation.Build) (*App, error) {
	if cfg.Database.DSN.Value() == "" {
		return nil, config.ErrNoDSN
	}
	a := &App{Cfg: cfg, Log: log, Build: b, started: time.Now().UTC()}
	if cfg.Database.AutoMigrate {
		if err := Migrate(ctx, cfg, log); err != nil {
			return nil, err
		}
	}
	db, err := database.Open(ctx, cfg.Database.DSN.Value(), database.Options{
		MaxConns: cfg.Database.MaxConns, MinConns: cfg.Database.MinConns,
		ConnMaxLifetime: cfg.Database.ConnMaxLifetime.Duration, StatementTimeout: cfg.Database.StatementTimeout.Duration,
		ApplicationName: "trackcore"}, log)
	if err != nil {
		return nil, err
	}
	a.DB = db
	if err := a.assemble(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

// Migrate applies pending migrations with the owner DSN and grants the
// runtime role (ADR-009).
func Migrate(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	dsn := cfg.Database.MigrateDSN.Value()
	if dsn == "" {
		dsn = cfg.Database.DSN.Value()
	}
	if dsn == "" {
		return config.ErrNoDSN
	}
	res, err := database.Migrate(ctx, dsn, migrations.FS, log)
	if err != nil {
		return err
	}
	log.Info("database schema ready", "version", res.Current, "applied", len(res.Applied))
	return database.GrantRuntimeRole(ctx, dsn, cfg.Database.RuntimeRole)
}

func (a *App) assemble(ctx context.Context) error {
	cfg, log, db := a.Cfg, a.Log, a.DB
	now := func() time.Time { return time.Now().UTC() }
	a.Metrics = metrics.New()
	a.Bus = eventbus.NewBus()
	a.Outbox = outbox.New(db, outbox.Options{Workers: cfg.Outbox.Workers, BatchSize: cfg.Outbox.BatchSize, LeaseTTL: cfg.Outbox.LeaseTTL.Duration,
		PollInterval: cfg.Outbox.PollInterval.Duration, MaxAttempts: cfg.Outbox.MaxAttempts,
		MaxBackoff: cfg.Outbox.MaxBackoff.Duration, Retention: cfg.Outbox.Retention.Duration}, log)
	a.Scheduler = scheduler.New(db, log)
	a.Links = auth.NewLinks()
	a.Registry = module.NewRegistry(log)
	pol := egress.Policy{AllowPrivate: cfg.Egress.AllowPrivate, AllowHosts: cfg.Egress.AllowHosts, DenyHosts: cfg.Egress.DenyHosts,
		Timeout: cfg.Egress.Timeout.Duration, MaxResponseBytes: cfg.Egress.MaxResponseBytes}

	// late-binding proxies (construction cycles)
	mail, sms := &mailerProxy{}, &smsProxy{}
	emit, geoR := &emitterProxy{}, &geofenceProxy{}
	sink, mediaP := &resultSinkProxy{}, &mediaProxy{}
	devDir, users := &deviceDirProxy{}, &userDirProxy{}
	router := &routerProxy{}

	// --- foundation / platform / admin (settings are needed early)
	found := foundation.New(a.Build, parity.FS)
	a.Platform = platform.New(platform.Deps{DB: db, Outbox: a.Outbox, Scheduler: a.Scheduler, Metrics: a.Metrics, Version: a.Build.Version,
		MetricsToken: cfg.Metrics.Token.Get(), MetricsAllowedCIDRs: cfg.Metrics.AllowedCIDRs})
	a.Admin = admin.New(admin.Deps{DB: db, Registry: a.Registry, Scheduler: a.Scheduler, Outbox: a.Outbox,
		Devices: devDir, Users: users, Config: cfg, Version: a.Build.Version, StartedAt: a.started, Log: log, Now: now})
	settings := a.Admin.Settings

	// --- identity ↔ devices
	a.Identity = identity.New(identity.Deps{DB: db, Config: cfg, Bus: a.Bus, Links: a.Links, Mailer: mail, Settings: settings,
		Version: a.Build.Version, Log: log, Now: now})
	idSvc := a.Identity.Service
	a.Devices = devices.New(devices.Deps{DB: db, Access: idSvc, Outbox: a.Outbox, Bus: a.Bus, Settings: settings, Log: log, Now: now,
		RegisterCategory: cfg.Tracking.RegisterUnknownCategory, RegisterGroup: cfg.Tracking.RegisterUnknownGroup})
	devSvc := a.Devices.Service
	dir := devSvc.Directory()
	idSvc.SetDeviceAccess(devSvc)
	idSvc.SetDeviceDirectory(dir)
	devDir.set(dir)
	users.set(idSvc.Directory())

	// --- protocol SDK
	reg, err := all.NewRegistry()
	if err != nil {
		return fmt.Errorf("protocol registry: %w", err)
	}
	psdk, err := protocolsdk.New(protocolsdk.Deps{Registry: reg})
	if err != nil {
		return err
	}

	// --- calendars, positions
	cal := calendars.New(calendars.Deps{DB: db, Access: idSvc, Outbox: a.Outbox, Log: log, Now: now})
	a.Positions = positions.New(positions.Deps{DB: db, Devices: dir, DeviceAccess: devSvc, Outbox: a.Outbox, Bus: a.Bus,
		CommandResults: sink, Media: mediaP, Tracking: cfg.Tracking, Filter: cfg.Filter, Coordinates: cfg.Coordinates,
		Calendars: cal.Service, Location: cfg.Location, MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold,
		Metrics: a.Metrics, Log: log, Now: now})
	pos := a.Positions.Service

	// --- gateway (listeners started after all modules)
	a.Gateway, err = gateway.New(gateway.Deps{DB: db, Config: cfg, Registry: reg, Ingestor: pos, Devices: dir,
		Metrics: a.Metrics, Log: log, Now: now, DeferListeners: true})
	if err != nil {
		return fmt.Errorf("gateway: %w", err)
	}
	router.bind(a.Gateway.Router())
	sim := simulator.New(simulator.Deps{Registry: reg, Log: log, Now: now})

	// --- processing modules
	tel := telemetry.New(telemetry.Deps{DB: db, Devices: devSvc, Directory: dir, Positions: pos, Tracking: cfg.Tracking, Log: log, Now: now})
	attr := attributes.New(attributes.Deps{DB: db, Access: idSvc, Devices: devSvc, Directory: dir, Positions: pos, Log: log, Now: now})
	drv := drivers.New(drivers.Deps{DB: db, Access: idSvc, Devices: devSvc, Directory: dir, Events: emit, Outbox: a.Outbox, Log: log, Now: now})
	trp := trips.New(trips.Deps{DB: db, Devices: devSvc, Directory: dir, Positions: pos, Drivers: drv.Reader(), Bus: a.Bus,
		Config: cfg.Trips, LegacyMotionLogic: !cfg.Trips.NewLogic, MinDistance: cfg.Trips.MinDistance,
		MinDuration: cfg.Trips.MinDuration.Duration, StopGap: cfg.Trips.StopGap.Duration,
		MaxRange: cfg.Tracking.MaxQueryRange.Duration, Log: log, Now: now})
	ev := events.New(events.Deps{DB: db, Devices: devSvc, Directory: dir, Positions: pos, Geofences: geoR, Outbox: a.Outbox, Bus: a.Bus,
		Events: cfg.Events, Trips: cfg.Trips, Tracking: cfg.Tracking, LegacyMotionLogic: !cfg.Trips.NewLogic, Log: log, Now: now})
	emit.set(ev.Emitter())
	geo := geofences.New(geofences.Deps{DB: db, Access: idSvc, Devices: devSvc, Directory: dir, Calendars: cal.Service, Events: emit,
		Outbox: a.Outbox, Hysteresis: cfg.Events.GeofenceHysteresis, SegmentCrossing: cfg.Events.GeofenceSegmentCrossing,
		MaxRange: cfg.Tracking.MaxQueryRange.Duration, Log: log, Now: now})
	geoR.set(geo.Reader())
	mnt := maintenance.New(maintenance.Deps{DB: db, Access: idSvc, Devices: devSvc, Directory: dir, Events: emit, Outbox: a.Outbox,
		Positions: pos, Log: log, Now: now})

	// --- commands ↔ notifications
	cmds := commands.New(commands.Deps{DB: db, Access: idSvc, Devices: devSvc, Directory: dir, Catalog: reg, Router: router, SMS: sms,
		Positions: pos, Events: emit, Outbox: a.Outbox, Bus: a.Bus, Metrics: a.Metrics, Text: reg, Retry: reg,
		Options: commands.OptionsFromConfig(cfg.Commands), Log: log, Now: now})
	sink.set(cmds.ResultSink())
	notif := notifications.New(notifications.Deps{DB: db, Access: idSvc, Directory: dir, Users: users, Calendars: cal.Service,
		Positions: pos, Geofences: geoR, Maintenance: mnt.Reader(), Drivers: drv.Reader(),
		Commands: func(ctx context.Context, tenant, saved, device uuid.UUID, key string) error {
			_, err := cmds.Service.SendSavedCommand(ctx, tenant, saved, device, key)
			return err
		},
		Settings: settings, Bus: a.Bus, Egress: pol, Config: cfg.Notifications, WebURL: cfg.Server.PublicURL, Metrics: a.Metrics, Log: log, Now: now})
	mail.set(notif.Mailer())
	sms.set(notif.SMS())

	// --- media, location, tracking, history, sharing
	med, err := media.New(media.Deps{DB: db, DeviceAccess: devSvc, Devices: dir, Outbox: a.Outbox, Events: emit, Config: cfg.Media, Log: log, Now: now})
	if err != nil {
		return fmt.Errorf("media: %w", err)
	}
	mediaP.set(med.Service)
	loc := location.New(location.Deps{DB: db, Positions: pos, Egress: pol, Geocoder: cfg.Geocoder, Geolocation: cfg.Geolocation,
		MapMatching: cfg.MapMatching, Log: log, Now: now})
	pois := poi.New(poi.Deps{DB: db, Access: idSvc, Egress: pol, Log: log, Now: now})
	trk := tracking.New(tracking.Deps{DB: db, DeviceAccess: devSvc, Devices: dir, Positions: pos, Bus: a.Bus, Auth: idSvc, Settings: settings,
		Overlays: poiOverlays{pois.Service},
		Tracking: cfg.Tracking, Map: cfg.Map, AllowedOrigins: cfg.Security.AllowedOrigins,
		MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold, Metrics: a.Metrics, Log: log, Now: now})
	hd := history.Deps{DeviceAccess: devSvc, Devices: dir, Positions: pos, Trips: trp.Service, Events: ev.Reader(),
		Tracking: cfg.Tracking, TripsConfig: cfg.Trips, Log: log}
	if loc.Matcher != nil {
		hd.Matcher = loc.Matcher
	}
	hist := history.New(hd)
	shr := sharing.New(sharing.Deps{DB: db, DeviceAccess: devSvc, Devices: dir, Positions: pos, Users: users, Access: idSvc,
		Config: cfg.Sharing, PublicURL: cfg.Server.PublicURL, Log: log, Now: now})

	// --- management / reporting / integration
	ord := orders.New(orders.Deps{DB: db, Access: idSvc, Devices: devSvc, Log: log, Now: now})
	rep := reports.New(reports.Deps{DB: db, DeviceAccess: devSvc, Access: idSvc, Devices: dir, Positions: pos, Events: ev.Reader(),
		Trips: trp.Service, Geofences: geoR, Drivers: drv.Reader(), Maintenance: mnt.Reader(), Calendars: cal.Service,
		Users: users, Mailer: mail, Config: cfg.Reports, MotionSpeedThreshold: cfg.Events.MotionSpeedThreshold,
		DataDir: cfg.Server.DataDir, Log: log, Now: now})
	fwd := forwarding.New(forwarding.Deps{DB: db, Access: idSvc, Devices: dir, Positions: pos, Egress: pol, Metrics: a.Metrics, Log: log, Now: now})
	a.Ops = operations.New(operations.Deps{Config: cfg, DB: db, Outbox: a.Outbox, Scheduler: a.Scheduler, Bus: a.Bus,
		Metrics: a.Metrics, UI: webassets.FS(), Version: a.Build.Version, Log: log, Now: now,
		DynamicOrigins: func() []string { return mapSettingOrigins(settings) }})
	uiMod := ui.New(nil) // SPA served by operations' root catch-all

	mods := []module.Module{found, a.Platform, uiMod, a.Admin, a.Identity, a.Devices, psdk, a.Gateway, sim, cal, a.Positions,
		tel, attr, drv, trp, ev, geo, mnt, cmds, notif, med, loc, trk, hist, shr, ord, pois, rep, fwd, a.Ops}
	mods = append(mods, a.optionalModules()...)
	for _, m := range mods {
		if err := a.Registry.Register(m); err != nil {
			return err
		}
	}
	if _, err := a.Registry.Order(); err != nil {
		return err
	}

	// --- module enable/disable state (persisted + config pins)
	disabled, err := a.Admin.LoadDisabled(ctx)
	if err != nil {
		return fmt.Errorf("load module state: %w", err)
	}
	for id, on := range cfg.Modules {
		disabled[id] = !on
	}
	if err := a.Registry.SetDisabled(disabled); err != nil {
		return err
	}

	// --- capability discovery for enabled modules
	order, _ := a.Registry.Order()
	var enrichers []contracts.PositionEnricher
	for _, id := range order {
		if !a.Registry.Enabled(id) {
			continue
		}
		m, _ := a.Registry.Get(id)
		if p, ok := m.(module.LinkProvider); ok {
			keys := make([]auth.LinkKey, 0)
			hs := p.Links()
			for k := range hs {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			for _, k := range keys {
				a.Links.Register(k, hs[k])
			}
		}
		if p, ok := m.(module.ConsumerProvider); ok {
			for _, c := range p.Consumers() {
				if err := a.Outbox.Register(c); err != nil {
					return fmt.Errorf("module %s: %w", id, err)
				}
			}
		}
		if p, ok := m.(module.JobProvider); ok {
			for _, j := range p.Jobs() {
				j := j
				run := j.Run
				j.Run = func(ctx context.Context) error {
					err := run(ctx)
					status := "success"
					if err != nil {
						status = "failure"
					}
					a.Metrics.JobRuns.WithLabelValues(j.Name, status).Inc()
					return err
				}
				if err := a.Scheduler.Register(j); err != nil {
					return fmt.Errorf("module %s: %w", id, err)
				}
			}
		}
		if p, ok := m.(module.EnricherProvider); ok {
			enrichers = append(enrichers, p.Enrichers()...)
		}
	}
	sort.SliceStable(enrichers, func(i, j int) bool { return enrichers[i].Order() < enrichers[j].Order() })
	pos.AddEnrichers(enrichers...)

	// --- readiness checks
	a.Platform.AddCheck("migrations", func(ctx context.Context) error { return a.checkMigrations(ctx) })
	a.Platform.AddCheck("listeners", func(context.Context) error { return a.Gateway.Ready() })

	// --- HTTP
	h, err := a.buildHTTP()
	if err != nil {
		return err
	}
	a.Handler = h
	return nil
}

func (a *App) checkMigrations(ctx context.Context) error {
	var v int64
	err := a.DB.ReadTx(ctx, database.System(), func(tx pgxTx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied`).Scan(&v)
	})
	if err != nil {
		// the runtime role may not read goose_db_version (revoked); treat as ok
		return nil
	}
	latest, err := latestMigration()
	if err != nil {
		return err
	}
	if v < latest {
		return fmt.Errorf("schema version %d behind %d", v, latest)
	}
	return nil
}

func (a *App) buildHTTP() (http.Handler, error) {
	cfg := a.Cfg
	r := chi.NewRouter()
	r.Use(httpx.RequestIDMiddleware, httpx.ClientIPMiddleware(cfg.Server.TrustedProxies), httpx.Recoverer,
		httpx.SecurityHeaders, httpx.Logger(a.Log, a.Metrics.ObserveHTTP), a.bodyLimit)

	api := chi.NewRouter()
	api.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.NotFound("route")) })
	api.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "method not allowed"})
	})
	var public, authed chi.Router
	api.Group(func(g chi.Router) { public = g })
	api.Group(func(g chi.Router) {
		g.Use(a.Identity.Service.Middleware)
		authed = g
	})
	ws := chi.NewRouter()
	ws.Use(a.Identity.Service.Middleware)
	if err := a.Registry.MountRoutes(module.Mounts{Authed: authed, Public: public, WS: ws, Root: r}); err != nil {
		return nil, err
	}
	a.native = api
	r.Mount("/api/v1", api)
	r.Mount("/ws/v1", ws)
	a.afterHTTP()
	return r, nil
}

// bodyLimit bounds request bodies except media uploads (own limit).
func (a *App) bodyLimit(next http.Handler) http.Handler {
	limited := httpx.MaxBody(a.Cfg.Server.MaxBodyBytes)(next)
	mediaMax := a.Cfg.Media.MaxFileBytes + (1 << 20)
	media := httpx.MaxBody(mediaMax)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.TrimSuffix(r.URL.Path, "/") == "/api/v1/media" {
			media.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	})
}

// Run starts modules, workers, listeners and the HTTP server, and blocks
// until ctx is cancelled; then it shuts down gracefully.
func (a *App) Run(ctx context.Context) error {
	cfg := a.Cfg
	if err := a.Registry.StartAll(ctx); err != nil {
		return err
	}
	if err := a.Platform.StartWorkers(ctx); err != nil {
		_ = a.Registry.StopAll(context.WithoutCancel(ctx))
		return err
	}
	srv := &http.Server{Addr: net.JoinHostPort(cfg.Server.Host, fmt.Sprint(cfg.Server.Port)), Handler: a.Handler,
		ReadHeaderTimeout: 15 * time.Second, ReadTimeout: cfg.Server.ReadTimeout.Duration, WriteTimeout: 0,
		IdleTimeout: 120 * time.Second, ErrorLog: slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn)}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		a.shutdown(ctx, nil)
		return fmt.Errorf("http listen %s: %w", srv.Addr, err)
	}
	errc := make(chan error, 1)
	go func() {
		var err error
		if cfg.Server.TLSCertFile != "" {
			err = srv.ServeTLS(ln, cfg.Server.TLSCertFile, cfg.Server.TLSKeyFile)
		} else {
			err = srv.Serve(ln)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()
	if err := a.Gateway.StartListeners(ctx); err != nil {
		a.shutdown(ctx, srv)
		return fmt.Errorf("device listeners: %w", err)
	}
	a.Platform.SetReady(true)
	a.Log.Info("trackcore started", "http", ln.Addr().String(), "version", a.Build.Version)
	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil {
			a.Log.Error("http server failed", "err", err)
		}
	}
	return a.shutdown(ctx, srv)
}

func (a *App) shutdown(ctx context.Context, srv *http.Server) error {
	a.Platform.SetReady(false)
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.Cfg.Server.ShutdownTimeout.Duration)
	defer cancel()
	a.Log.Info("shutting down")
	var errs []error
	if a.Gateway != nil {
		errs = append(errs, a.Gateway.Stop(sctx)) // stop accepting, drain bounded work
	}
	if srv != nil {
		errs = append(errs, srv.Shutdown(sctx))
	}
	errs = append(errs, a.Platform.StopWorkers(sctx))
	errs = append(errs, a.Registry.StopAll(sctx))
	a.Bus.Close()
	a.DB.Close()
	return errors.Join(errs...)
}

// Close releases resources of an App that was opened but not run.
func (a *App) Close() {
	if a.DB != nil {
		a.DB.Close()
	}
}

// DataPath resolves a path under server.dataDir.
func (a *App) DataPath(elem ...string) string {
	return filepath.Join(append([]string{a.Cfg.Server.DataDir}, elem...)...)
}

// mapSettingOrigins returns the CSP origins of the admin map settings
// map.tileUrl / map.styleUrl, so a runtime override (e.g. a local tile server)
// is allowed by the UI Content-Security-Policy (cached one minute by the SPA
// handler). Errors leave the static config origins in place.
func mapSettingOrigins(st contracts.Settings) []string {
	if st == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var m config.MapConfig
	for key, dst := range map[string]*string{"map.tileUrl": &m.TileURL, "map.styleUrl": &m.StyleURL} {
		var v string
		if ok, err := st.Get(ctx, key, &v); err == nil && ok {
			*dst = v
		}
	}
	return operations.MapOrigins(m)
}
