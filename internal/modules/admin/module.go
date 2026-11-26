// Package admin implements TC-26-001 (server settings and validation,
// contracts.Settings), TC-26-005 (module enable/disable with dependency
// validation), TC-26-006 (audit log, server statistics, health, jobs and
// outbox administration) and TC-26-007 (encrypted backup and restore
// controls). Protocol/port mapping, connection statistics, the packet
// inspector and unknown devices (TC-26-002..004) belong to the gateway.
package admin

import (
	"context"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Deps are the constructor dependencies.
type Deps struct {
	DB        *database.DB
	Registry  *module.Registry          // module list/enable/disable, health
	Scheduler *scheduler.Scheduler      // jobs list/run, health
	Outbox    *outbox.Outbox            // outbox stats/requeue, health
	Devices   contracts.DeviceDirectory // optional: device counts in statistics
	Users     contracts.UserDirectory   // optional: actor e-mail in audit entries
	Config    config.Config
	// Dumper overrides the pg_dump/pg_restore runner (tests).
	Dumper Dumper
	// BackupKDF overrides the Argon2id parameters (tests use cheap ones).
	BackupKDF *KDFParams
	// StatsRetention overrides DefaultStatsRetention.
	StatsRetention time.Duration
	Version        string
	StartedAt      time.Time
	Log            *slog.Logger
	Now            func() time.Time
}

// Module is the admin module.
type Module struct {
	module.Base
	d        Deps
	Settings *SettingsStore
	Modules  *ModuleService
	Audit    *AuditService
	Stats    *StatsService
	Ops      *OpsService
	Backups  *BackupService
}

// New constructs the module and its services.
func New(d Deps) *Module {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	d.Log = d.Log.With("module", "admin")
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.StartedAt.IsZero() {
		d.StartedAt = d.Now()
	}
	cfg := d.Config
	m := &Module{d: d}
	m.Settings = NewSettings(d.DB, cfg, d.Now)
	pinned := map[string]bool{}
	for id, en := range cfg.Modules {
		pinned[id] = en
	}
	m.Modules = &ModuleService{db: d.DB, reg: d.Registry, pinned: pinned}
	m.Audit = &AuditService{db: d.DB, users: d.Users}
	m.Stats = &StatsService{db: d.DB, devices: d.Devices, outbox: d.Outbox, version: d.Version,
		startedAt: d.StartedAt, retention: d.StatsRetention, now: d.Now}
	m.Ops = &OpsService{db: d.DB, reg: d.Registry, sched: d.Scheduler, ob: d.Outbox, now: d.Now,
		dirs: []struct{ purpose, path string }{{"data", cfg.Server.DataDir}, {"backups", cfg.Backup.Path}}}
	if cfg.Media.Storage == "local" {
		m.Ops.dirs = append(m.Ops.dirs, struct{ purpose, path string }{"media", cfg.Media.Path})
	}
	kdf := DefaultKDF
	if d.BackupKDF != nil {
		kdf = *d.BackupKDF
	}
	dumper := d.Dumper
	if dumper == nil {
		dsn := cfg.Database.MigrateDSN.Value()
		if dsn == "" {
			dsn = cfg.Database.DSN.Value()
		}
		if dsn != "" {
			dumper = ExecDumper{PgDump: cfg.Backup.PgDumpPath, PgRestore: cfg.Backup.PgRestorePath, PSQL: cfg.Backup.PsqlPath, DSN: dsn}
		}
	}
	m.Backups = &BackupService{db: d.DB, dir: cfg.Backup.Path, passphrase: cfg.Backup.Passphrase.Get(), keep: cfg.Backup.Keep,
		kdf: kdf, dumper: dumper, log: d.Log, now: d.Now}
	m.Backups.onRestore = func() {
		m.Settings.Invalidate()
		if d.DB != nil && d.DB.Pool != nil {
			// Restored tables have new OIDs: drop pooled connections so no
			// cached statement plan refers to the replaced schema.
			d.DB.Pool.Reset()
		}
	}
	return m
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "admin", Version: "1.0.0", Required: true,
		Dependencies: []string{"platform", "devices", "identity"},
		Permissions:  []string{"admin:settings", "admin:modules", "admin:audit", "admin:statistics", "admin:backups"},
		Routes: []string{"/api/v1/admin/settings", "/api/v1/admin/settings/schema", "/api/v1/admin/modules",
			"/api/v1/admin/audit", "/api/v1/admin/statistics", "/api/v1/admin/health", "/api/v1/admin/jobs",
			"/api/v1/admin/outbox", "/api/v1/admin/backups"},
		OwnedTables: []string{"admin_device_day_stats", "admin_stats_events"},
		Description: "Server settings, module management, audit log, statistics, health, jobs, outbox and encrypted backups",
	}
}

// LoadDisabled returns module ids to disable at startup (persisted state
// overlaid with config `modules:` pins) for Registry.SetDisabled.
func (m *Module) LoadDisabled(ctx context.Context) (map[string]bool, error) {
	return m.Modules.LoadDisabled(ctx)
}

// PublicSettings returns public-scope settings for unauthenticated server info.
func (m *Module) PublicSettings(ctx context.Context) (map[string]any, error) {
	return m.Settings.PublicSettings(ctx)
}

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{{Name: StatsConsumerName, Topics: []string{contracts.TopicPositionCreated},
		Handler: m.Stats.HandlePosition, Concurrency: 8}}
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	jobs := []scheduler.Job{{Name: "admin.stats-retention", Every: 24 * time.Hour, Timeout: 30 * time.Minute, Run: m.Stats.PruneStats}}
	if every := m.d.Config.Backup.Schedule.Duration; every > 0 && m.Backups.passphrase != "" {
		jobs = append(jobs, scheduler.Job{Name: "admin.backup", Every: every, Timeout: 6 * time.Hour, Run: m.Backups.RunScheduled})
	} else if every > 0 {
		m.d.Log.Warn("backup.schedule set but backup.passphrase is empty; scheduled backups disabled")
	}
	return jobs
}

// Routes implements module.Router (mounted under /api/v1). Full paths are
// registered (no r.Route("/admin")) because the gateway module also owns
// /admin/* routes on the same router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m}
	r.Get("/admin/settings/schema", h.settingsSchema)
	r.Get("/admin/settings", h.getSettings)
	r.Put("/admin/settings", h.putSettings)
	r.Get("/admin/modules", h.listModules)
	r.Put("/admin/modules/{id}", h.putModule)
	r.Get("/admin/audit", h.audit)
	r.Get("/admin/statistics", h.statistics)
	r.Get("/admin/health", h.health)
	r.Get("/admin/jobs", h.jobs)
	r.Post("/admin/jobs/{name}/run", h.runJob)
	r.Get("/admin/outbox", h.outbox)
	r.Post("/admin/outbox/{consumer}/requeue", h.requeue)
	r.Get("/admin/backups", h.listBackups)
	r.Post("/admin/backups", h.createBackup)
	r.Post("/admin/backups/{name}/restore", h.restoreBackup)
	r.Delete("/admin/backups/{name}", h.deleteBackup)
	r.Get("/admin/backups/{name}/download", h.downloadBackup)
}
