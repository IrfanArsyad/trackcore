// Package reports implements TC-21: combined, route, positions, events,
// trips, stops, summary, geofence, chart, statistics, driver and
// maintenance reports over the contracts readers; date/device/group and
// timezone filters; JSON, CSV (formula-injection safe) and localized XLSX
// export; background jobs with pagination and owner-only download; and
// scheduled e-mail reports with optional calendar filter.
package reports

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Module wires the reports service into the module registry.
type Module struct {
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

var (
	_ module.Module           = (*Module)(nil)
	_ module.Router           = (*Module)(nil)
	_ module.JobProvider      = (*Module)(nil)
	_ module.ConsumerProvider = (*Module)(nil)
)

// Consumers implements module.ConsumerProvider.
func (m *Module) Consumers() []outbox.Consumer {
	return []outbox.Consumer{m.Service.CalendarConsumer()}
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "reports", Version: "1.0.0", Required: false,
		Dependencies: []string{"trips", "events", "geofences", "drivers", "maintenance", "calendars"},
		Permissions:  []string{"report:read", "report:write"},
		Routes:       []string{"/api/v1/reports/{kind}", "/api/v1/reports/jobs", "/api/v1/reports/schedules"},
		OwnedTables:  []string{"report_jobs", "report_schedules"},
		Description:  "Reports, CSV/XLSX export, background report jobs and scheduled e-mail reports",
	}
}

// Start launches the background job worker.
func (m *Module) Start(ctx context.Context) error { return m.Service.Start(ctx) }

// Stop drains the worker.
func (m *Module) Stop(ctx context.Context) error { return m.Service.Stop(ctx) }

// Routes implements module.Router (mounted under /api/v1).
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/reports", func(r chi.Router) {
		r.Get("/jobs", h.listJobs)
		r.Post("/jobs", h.createJob)
		r.Get("/jobs/{id}", h.getJob)
		r.Get("/jobs/{id}/download", h.download)
		r.Get("/schedules", h.listSchedules)
		r.Post("/schedules", h.createSchedule)
		r.Get("/schedules/{id}", h.getSchedule)
		r.Put("/schedules/{id}", h.updateSchedule)
		r.Delete("/schedules/{id}", h.deleteSchedule)
		r.Get("/{kind}", h.run)
	})
}

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	s := m.Service
	return []scheduler.Job{
		{Name: "reports.jobs", Every: time.Minute, Timeout: 30 * time.Minute, Run: func(ctx context.Context) error {
			// safety net for the in-process worker (e.g. after lease expiry)
			for {
				n, err := s.ProcessPending(ctx)
				if err != nil || n == 0 {
					return err
				}
			}
		}},
		{Name: "reports.schedules", Every: 15 * time.Minute, Timeout: time.Hour, RunAtStart: true, Run: func(ctx context.Context) error {
			for {
				n, err := s.RunDueSchedules(ctx)
				if err != nil || n < maxDueSchedules {
					return err
				}
			}
		}},
		{Name: "reports.retention", Every: time.Hour, Timeout: 10 * time.Minute, Run: func(ctx context.Context) error {
			_, err := s.PurgeExpired(ctx)
			return err
		}},
	}
}
