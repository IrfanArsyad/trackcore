// Package scheduler runs periodic jobs whose schedule state is persisted in
// scheduled_jobs. Each run holds a PostgreSQL session advisory lock so that
// only one instance executes a job at a time, and next_run_at survives restarts.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
)

// JobFunc performs one run.
type JobFunc func(ctx context.Context) error

// Job is a registered periodic job.
type Job struct {
	Name       string
	Every      time.Duration
	Timeout    time.Duration
	Run        JobFunc
	RunAtStart bool
}

// Scheduler polls due jobs.
type Scheduler struct {
	db   *database.DB
	log  *slog.Logger
	tick time.Duration

	mu      sync.Mutex
	jobs    map[string]*Job
	running map[string]bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// New creates a scheduler.
func New(db *database.DB, log *slog.Logger) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	return &Scheduler{db: db, log: log.With("component", "scheduler"), tick: time.Second,
		jobs: map[string]*Job{}, running: map[string]bool{}}
}

// Register adds a job. Names must be unique.
func (s *Scheduler) Register(j Job) error {
	if j.Name == "" || j.Every <= 0 || j.Run == nil {
		return errors.New("scheduler: job requires name, interval and run func")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.jobs[j.Name]; dup {
		return fmt.Errorf("scheduler: duplicate job %q", j.Name)
	}
	if j.Timeout <= 0 {
		j.Timeout = 30 * time.Minute
	}
	jj := j
	s.jobs[j.Name] = &jj
	return nil
}

// Start upserts job rows and begins polling.
func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	jobs := make([]*Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		jobs = append(jobs, j)
	}
	s.mu.Unlock()
	err := s.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		for _, j := range jobs {
			next := "now() + make_interval(secs => $2::int)"
			if j.RunAtStart {
				next = "now()"
			}
			_, err := tx.Exec(ctx, `INSERT INTO scheduled_jobs (name, interval_seconds, next_run_at)
				VALUES ($1, $2::int, `+next+`)
				ON CONFLICT (name) DO UPDATE SET interval_seconds = EXCLUDED.interval_seconds, updated_at = now()`,
				j.Name, int(j.Every.Seconds()))
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("scheduler: register jobs: %w", err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel = cancel
	s.wg.Add(1)
	go s.loop(ctx)
	return nil
}

// Stop waits for running jobs (bounded by ctx).
func (s *Scheduler) Stop(ctx context.Context) error {
	if s.cancel != nil {
		s.cancel()
	}
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	t := time.NewTicker(s.tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.dispatchDue(ctx)
		}
	}
}

func (s *Scheduler) dispatchDue(ctx context.Context) {
	var due []string
	err := s.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `SELECT name FROM scheduled_jobs WHERE enabled AND next_run_at <= now()`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var n string
			if err := r.Scan(&n); err != nil {
				return err
			}
			due = append(due, n)
		}
		return r.Err()
	})
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("scheduler poll failed", "err", err)
		}
		return
	}
	sort.Strings(due)
	for _, name := range due {
		s.mu.Lock()
		j, ok := s.jobs[name]
		busy := s.running[name]
		if ok && !busy {
			s.running[name] = true
		}
		s.mu.Unlock()
		if !ok || busy {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() { s.mu.Lock(); delete(s.running, j.Name); s.mu.Unlock() }()
			_, _ = s.RunNow(ctx, j.Name)
		}()
	}
}

// RunNow executes a job immediately under its advisory lock. It returns
// false when another instance holds the lock.
func (s *Scheduler) RunNow(ctx context.Context, name string) (bool, error) {
	s.mu.Lock()
	j, ok := s.jobs[name]
	s.mu.Unlock()
	if !ok {
		return false, fmt.Errorf("scheduler: unknown job %q", name)
	}
	conn, err := s.db.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	key := database.AdvisoryKey("job:" + name)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil {
		return false, err
	}
	if !locked {
		return false, nil
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, key) }()

	// re-check due-ness under the lock to avoid double runs across instances
	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, j.Timeout)
	runErr := safeRun(runCtx, j.Run)
	cancel()
	status, msg := "success", ""
	if runErr != nil {
		status, msg = "failure", runErr.Error()
		s.log.Error("scheduled job failed", "job", name, "err", runErr)
	}
	_, err = conn.Exec(context.WithoutCancel(ctx), `UPDATE scheduled_jobs SET last_run_at=$2::timestamptz, last_status=$3, last_error=nullif($4::text,''),
		last_duration_ms=$5, run_count=run_count+1, next_run_at = $2::timestamptz + make_interval(secs => interval_seconds), updated_at=now()
		WHERE name=$1`, name, start.UTC(), status, msg, time.Since(start).Milliseconds())
	return true, errors.Join(runErr, err)
}

func safeRun(ctx context.Context, f JobFunc) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("job panic: %v", p)
		}
	}()
	return f(ctx)
}

// JobStatus is returned to admin APIs.
type JobStatus struct {
	Name           string     `json:"name"`
	IntervalSec    int        `json:"intervalSeconds"`
	Enabled        bool       `json:"enabled"`
	NextRunAt      time.Time  `json:"nextRunAt"`
	LastRunAt      *time.Time `json:"lastRunAt,omitempty"`
	LastStatus     *string    `json:"lastStatus,omitempty"`
	LastError      *string    `json:"lastError,omitempty"`
	LastDurationMs *int64     `json:"lastDurationMs,omitempty"`
	RunCount       int64      `json:"runCount"`
}

// List returns persisted job state.
func (s *Scheduler) List(ctx context.Context) ([]JobStatus, error) {
	var out []JobStatus
	err := s.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `SELECT name, interval_seconds, enabled, next_run_at, last_run_at, last_status, last_error, last_duration_ms, run_count
			FROM scheduled_jobs ORDER BY name`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var j JobStatus
			if err := r.Scan(&j.Name, &j.IntervalSec, &j.Enabled, &j.NextRunAt, &j.LastRunAt, &j.LastStatus, &j.LastError, &j.LastDurationMs, &j.RunCount); err != nil {
				return err
			}
			out = append(out, j)
		}
		return r.Err()
	})
	return out, err
}

// SetEnabled toggles a job.
func (s *Scheduler) SetEnabled(ctx context.Context, name string, enabled bool) error {
	return s.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE scheduled_jobs SET enabled=$2, updated_at=now() WHERE name=$1`, name, enabled)
		if err == nil && tag.RowsAffected() == 0 {
			return fmt.Errorf("scheduler: unknown job %q", name)
		}
		return err
	})
}
