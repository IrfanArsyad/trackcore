package admin

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Health statuses.
const (
	HealthOK       = "ok"
	HealthDegraded = "degraded"
	HealthDown     = "down"
)

// DiskLowPercent marks a volume as degraded below this free percentage.
const DiskLowPercent = 5.0

// DBHealth reports database connectivity.
type DBHealth struct {
	OK        bool    `json:"ok"`
	LatencyMs float64 `json:"latencyMs"`
	Error     string  `json:"error,omitempty"`
	MaxConns  int32   `json:"maxConns"`
	Acquired  int32   `json:"acquiredConns"`
	Idle      int32   `json:"idleConns"`
}

// DiskHealth reports free space on a data volume.
type DiskHealth struct {
	Purpose     string  `json:"purpose"`
	Path        string  `json:"path"`
	FreeBytes   uint64  `json:"freeBytes"`
	TotalBytes  uint64  `json:"totalBytes"`
	FreePercent float64 `json:"freePercent"`
	Error       string  `json:"error,omitempty"`
}

// Health is the GET /admin/health response.
type Health struct {
	Status   string                `json:"status"`
	Time     time.Time             `json:"time"`
	Problems []string              `json:"problems"`
	Database DBHealth              `json:"database"`
	Outbox   []outbox.Stats        `json:"outbox"`
	Jobs     []scheduler.JobStatus `json:"jobs"`
	Modules  []module.State        `json:"modules"`
	Disks    []DiskHealth          `json:"disks"`
}

// OutboxView is the GET /admin/outbox response.
type OutboxView struct {
	Consumers []outbox.Stats `json:"consumers"`
	Processed uint64         `json:"processed"`
	Failed    uint64         `json:"failed"`
}

// JobRun is the POST /admin/jobs/{name}/run response.
type JobRun struct {
	Name       string `json:"name"`
	Ran        bool   `json:"ran"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// OpsService implements health, jobs and outbox administration (TC-26-006).
type OpsService struct {
	db    *database.DB
	reg   *module.Registry
	sched *scheduler.Scheduler
	ob    *outbox.Outbox
	dirs  []struct{ purpose, path string }
	now   func() time.Time
}

// Health aggregates database, outbox, scheduler, module and disk state.
func (s *OpsService) Health(ctx context.Context) (Health, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return Health{}, err
	}
	h := Health{Status: HealthOK, Time: s.now().UTC(), Problems: []string{}, Outbox: []outbox.Stats{},
		Jobs: []scheduler.JobStatus{}, Modules: []module.State{}, Disks: []DiskHealth{}}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	start := time.Now()
	err := s.db.Ping(pctx)
	cancel()
	h.Database.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
	if st := s.db.Pool.Stat(); st != nil {
		h.Database.MaxConns, h.Database.Acquired, h.Database.Idle = st.MaxConns(), st.AcquiredConns(), st.IdleConns()
	}
	if err != nil {
		h.Database.Error = err.Error()
		h.Status = HealthDown
		h.Problems = append(h.Problems, "database unreachable")
	} else {
		h.Database.OK = true
	}
	degrade := func(p string) {
		h.Problems = append(h.Problems, p)
		if h.Status == HealthOK {
			h.Status = HealthDegraded
		}
	}
	if h.Database.OK && s.ob != nil {
		if qs, err := s.ob.QueueStats(ctx); err != nil {
			degrade("outbox stats unavailable: " + err.Error())
		} else if qs != nil {
			h.Outbox = qs
			for _, q := range qs {
				if q.Dead > 0 {
					degrade("outbox consumer " + q.Consumer + " has dead-lettered events")
				}
			}
		}
	}
	if h.Database.OK && s.sched != nil {
		if js, err := s.sched.List(ctx); err != nil {
			degrade("scheduler state unavailable: " + err.Error())
		} else if js != nil {
			h.Jobs = js
			for _, j := range js {
				if j.Enabled && j.LastStatus != nil && *j.LastStatus == "failure" {
					degrade("job " + j.Name + " failed on its last run")
				}
			}
		}
	}
	if s.reg != nil {
		h.Modules = s.reg.States()
		for _, m := range h.Modules {
			if m.Enabled && m.Error != "" {
				degrade("module " + m.Manifest.ID + ": " + m.Error)
			}
		}
	}
	seen := map[string]bool{}
	for _, d := range s.dirs {
		if d.path == "" {
			continue
		}
		abs, _ := filepath.Abs(d.path)
		if seen[abs] {
			continue
		}
		seen[abs] = true
		dh := DiskHealth{Purpose: d.purpose, Path: d.path}
		free, total, err := diskUsage(existingParent(abs))
		if err != nil {
			dh.Error = err.Error()
		} else {
			dh.FreeBytes, dh.TotalBytes = free, total
			if total > 0 {
				dh.FreePercent = float64(free) * 100 / float64(total)
				if dh.FreePercent < DiskLowPercent {
					degrade("low disk space for " + d.purpose)
				}
			}
		}
		h.Disks = append(h.Disks, dh)
	}
	return h, nil
}

// existingParent walks up to the nearest existing directory (paths may not exist yet).
func existingParent(p string) string {
	for {
		if _, err := statPath(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// Jobs lists persisted scheduler state.
func (s *OpsService) Jobs(ctx context.Context) ([]scheduler.JobStatus, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	if s.sched == nil {
		return nil, httpx.Unavailable("scheduler not configured")
	}
	js, err := s.sched.List(ctx)
	if js == nil {
		js = []scheduler.JobStatus{}
	}
	return js, err
}

var jobNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// RunJob executes a registered job now (synchronously, not cancelled when
// the client disconnects). 404 unknown, 409 when another instance holds it.
func (s *OpsService) RunJob(ctx context.Context, name string) (JobRun, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return JobRun{}, err
	}
	if s.sched == nil {
		return JobRun{}, httpx.Unavailable("scheduler not configured")
	}
	if !jobNameRe.MatchString(name) {
		return JobRun{}, httpx.NotFound("job")
	}
	start := time.Now()
	ran, err := s.sched.RunNow(context.WithoutCancel(ctx), name)
	if err != nil && strings.Contains(err.Error(), "unknown job") {
		return JobRun{}, httpx.NotFound("job")
	}
	if !ran && err == nil {
		return JobRun{}, httpx.Conflict("job is running on another instance")
	}
	if !ran {
		return JobRun{}, err
	}
	res := JobRun{Name: name, Ran: true, Status: "success", DurationMs: time.Since(start).Milliseconds()}
	outcome := "success"
	if err != nil {
		res.Status, res.Error, outcome = "failure", truncate(err.Error(), 1000), "failure"
	}
	_ = serverAudit(ctx, s.db, "job.run", "job", name, outcome, map[string]any{"durationMs": res.DurationMs})
	return res, nil
}

// Outbox returns queue depth per consumer.
func (s *OpsService) Outbox(ctx context.Context) (OutboxView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return OutboxView{}, err
	}
	if s.ob == nil {
		return OutboxView{}, httpx.Unavailable("outbox not configured")
	}
	qs, err := s.ob.QueueStats(ctx)
	if err != nil {
		return OutboxView{}, err
	}
	if qs == nil {
		qs = []outbox.Stats{}
	}
	p, f := s.ob.Counters()
	return OutboxView{Consumers: qs, Processed: p, Failed: f}, nil
}

var consumerRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

// Requeue moves dead-lettered rows of a consumer back to pending.
func (s *OpsService) Requeue(ctx context.Context, consumer string) (int64, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return 0, err
	}
	if s.ob == nil {
		return 0, httpx.Unavailable("outbox not configured")
	}
	if !consumerRe.MatchString(consumer) {
		return 0, httpx.Invalid("consumer", "invalid consumer name")
	}
	n, err := s.ob.Requeue(ctx, consumer)
	if err != nil {
		return 0, err
	}
	s.ob.Notify()
	_ = serverAudit(ctx, s.db, "outbox.requeue", "outbox", consumer, "success", map[string]any{"requeued": n})
	return n, nil
}
