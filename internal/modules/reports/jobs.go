package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Job states.
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
)

const (
	maxActiveJobsPerUser = 5
	jobLease             = 10 * time.Minute
	maxJobAttempts       = 3
	pollInterval         = 5 * time.Second
)

// Job is a background report job.
type Job struct {
	ID         uuid.UUID  `json:"id"`
	OwnerID    uuid.UUID  `json:"ownerId"`
	Kind       Kind       `json:"kind"`
	Filters    Filters    `json:"filters"`
	Format     Format     `json:"format"`
	Status     string     `json:"status"`
	Progress   int        `json:"progress"`
	Rows       int64      `json:"rows"`
	FileSize   *int64     `json:"fileSize,omitempty"`
	Error      *string    `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`

	tenant   uuid.UUID
	filePath *string
}

// JobInput is the POST /reports/jobs body.
type JobInput struct {
	Kind    Kind         `json:"kind"`
	Filters FiltersInput `json:"filters"`
	Format  Format       `json:"format"`
}

const jobCols = `tenant_id, id, owner_id, kind, filters, format, status, progress, row_count, file_size, error,
	created_at, started_at, finished_at, expires_at, file_path`

func scanJob(row pgx.Row) (*Job, error) {
	var j Job
	var filters []byte
	if err := row.Scan(&j.tenant, &j.ID, &j.OwnerID, &j.Kind, &filters, &j.Format, &j.Status, &j.Progress, &j.Rows,
		&j.FileSize, &j.Error, &j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.ExpiresAt, &j.filePath); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(filters, &j.Filters); err != nil {
		return nil, fmt.Errorf("reports: decode job filters: %w", err)
	}
	return &j, nil
}

// CreateJob validates, authorizes and queues a background report.
func (s *Service) CreateJob(ctx context.Context, in JobInput) (*Job, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var v httpx.Validation
	v.Check(in.Kind.Valid(), "kind", "unknown report kind")
	if in.Format == "" {
		in.Format = FormatXLSX
	}
	v.Check(in.Format.Valid(), "format", "must be json, csv or xlsx")
	if err := v.Err(); err != nil {
		return nil, err
	}
	prefs := s.prefs(ctx, p)
	f, err := in.Filters.Resolve(in.Kind, resolveOpts{defaultTZ: prefs.Location.String(), now: s.d.Now(), maxRange: s.d.Config.MaxRange.Duration})
	if err != nil {
		return nil, err
	}
	// authorize now so callers get 404 immediately; re-checked when running
	if _, err := s.resolveDevices(ctx, p, f); err != nil {
		return nil, err
	}
	if err := s.checkObjects(ctx, p, f); err != nil {
		return nil, err
	}
	snap, err := json.Marshal(newSnapshot(p, prefs))
	if err != nil {
		return nil, err
	}
	fb, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	var job *Job
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var active int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM report_jobs WHERE tenant_id=$1 AND owner_id=$2 AND status IN ('queued','running')`,
			p.TenantID, p.UserID).Scan(&active); err != nil {
			return err
		}
		if active >= maxActiveJobsPerUser {
			return httpx.ErrRateLimited.WithDetails(map[string]any{"maxActiveJobs": maxActiveJobsPerUser})
		}
		j, err := scanJob(tx.QueryRow(ctx, `INSERT INTO report_jobs (tenant_id, owner_id, principal, kind, filters, format)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+jobCols, p.TenantID, p.UserID, snap, in.Kind, fb, in.Format))
		if err != nil {
			return err
		}
		job = j
		e := audit.FromContext(ctx, "report.job.create", "reportJob", j.ID.String())
		e.Details = map[string]any{"kind": in.Kind, "format": in.Format, "from": f.From, "to": f.To,
			"devices": len(f.DeviceIDs), "groups": len(f.GroupIDs)}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.notify()
	return job, nil
}

// jobVisible: owners see their jobs; tenant admins see all jobs of their tenant.
func jobFilter(p *auth.Principal) (string, []any) {
	if p.IsAdmin() {
		return `tenant_id=$1`, []any{p.TenantID}
	}
	return `tenant_id=$1 AND owner_id=$2`, []any{p.TenantID, p.UserID}
}

// ListJobs returns a page of the caller's jobs, newest first.
func (s *Service) ListJobs(ctx context.Context, page httpx.Page) ([]*Job, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	where, args := jobFilter(p)
	n := len(args)
	args = append(args, page.Limit+1, page.Offset)
	var out []*Job
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT %s FROM report_jobs WHERE %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`,
			jobCols, where, n+1, n+2), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			j, err := scanJob(rows)
			if err != nil {
				return err
			}
			out = append(out, j)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// GetJob returns one visible job (404 otherwise).
func (s *Service) GetJob(ctx context.Context, id uuid.UUID) (*Job, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return s.getJob(ctx, p, id)
}

func (s *Service) getJob(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Job, error) {
	where, args := jobFilter(p)
	args = append(args, id)
	var j *Job
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM report_jobs WHERE %s AND id=$%d`, jobCols, where, len(args)), args...))
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("report job")
	}
	return j, err
}

// Download is an open report file.
type Download struct {
	File        *os.File
	Name        string
	ContentType string
	ModTime     time.Time
}

// OpenDownload authorizes and opens a finished job's file. The caller must
// close the file.
func (s *Service) OpenDownload(ctx context.Context, id uuid.UUID) (*Download, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	j, err := s.getJob(ctx, p, id)
	if err != nil {
		return nil, err
	}
	if j.Status != JobDone {
		return nil, httpx.Conflict("report job is " + j.Status)
	}
	if j.filePath == nil || (j.ExpiresAt != nil && !j.ExpiresAt.After(s.d.Now())) {
		return nil, httpx.NotFound("report file")
	}
	full, err := s.safePath(*j.filePath)
	if err != nil {
		return nil, httpx.NotFound("report file")
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, httpx.NotFound("report file")
		}
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		e := audit.FromContext(ctx, "report.job.download", "reportJob", j.ID.String())
		e.Details = map[string]any{"kind": j.Kind, "format": j.Format, "ownerId": j.OwnerID}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	rep := &Report{Kind: j.Kind, From: j.Filters.From, To: j.Filters.To}
	return &Download{File: f, Name: FileName(rep, j.Format), ContentType: j.Format.ContentType(), ModTime: st.ModTime()}, nil
}

// safePath resolves a stored relative path inside the reports directory.
func (s *Service) safePath(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return "", errors.New("reports: invalid file path")
	}
	base, err := filepath.Abs(s.dir)
	if err != nil {
		return "", err
	}
	full := filepath.Join(base, filepath.FromSlash(rel))
	if !strings.HasPrefix(full, base+string(filepath.Separator)) {
		return "", errors.New("reports: path escapes reports directory")
	}
	return full, nil
}

// ---------------------------------------------------------------- worker

func (s *Service) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start launches the background job worker. Jobs left running by a crashed
// worker are recovered after their lease expires.
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil || s.d.DB == nil {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return fmt.Errorf("reports: create %s: %w", s.dir, err)
	}
	wctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(pollInterval)
		defer t.Stop()
		for {
			n, err := s.ProcessPending(wctx)
			if err != nil && wctx.Err() == nil {
				s.log.Warn("report job poll failed", "err", err)
			}
			if n > 0 && wctx.Err() == nil {
				continue
			}
			select {
			case <-wctx.Done():
				return
			case <-t.C:
			case <-s.wake:
			}
		}
	}()
	return nil
}

// Stop stops the worker; running jobs are cancelled and re-queued by lease expiry.
func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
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

type leasedJob struct {
	tenant    uuid.UUID
	id        uuid.UUID
	snap      snapshot
	kind      Kind
	filters   Filters
	format    Format
	attempts  int
	parseErrs error
}

// ProcessPending leases up to Workers jobs and runs them concurrently. It
// returns the number of jobs processed (exported for the scheduler job and tests).
func (s *Service) ProcessPending(ctx context.Context) (int, error) {
	var jobs []leasedJob
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE report_jobs j SET status='running', attempts=j.attempts+1,
				lease_until=now() + make_interval(secs => $1), started_at=coalesce(j.started_at, now()), progress=0
			FROM (SELECT tenant_id, id FROM report_jobs
			      WHERE status='queued' OR (status='running' AND lease_until < now())
			      ORDER BY created_at, id LIMIT $2 FOR UPDATE SKIP LOCKED) c
			WHERE j.tenant_id=c.tenant_id AND j.id=c.id
			RETURNING j.tenant_id, j.id, j.principal, j.kind, j.filters, j.format, j.attempts`,
			jobLease.Seconds(), s.d.Workers)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l leasedJob
			var snap, filters []byte
			if err := rows.Scan(&l.tenant, &l.id, &snap, &l.kind, &filters, &l.format, &l.attempts); err != nil {
				return err
			}
			l.parseErrs = errors.Join(json.Unmarshal(snap, &l.snap), json.Unmarshal(filters, &l.filters))
			jobs = append(jobs, l)
		}
		return rows.Err()
	})
	if err != nil || len(jobs) == 0 {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, l := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.runJob(ctx, l)
		}()
	}
	wg.Wait()
	return len(jobs), nil
}

func (s *Service) runJob(ctx context.Context, l leasedJob) {
	scope := database.Tenant(l.tenant)
	wctx := context.WithoutCancel(ctx)
	fail := func(msg string) {
		_ = s.d.DB.Tx(wctx, scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(wctx, `UPDATE report_jobs SET status='failed', error=$3, finished_at=now(), lease_until=NULL
				WHERE tenant_id=$1 AND id=$2`, l.tenant, l.id, msg)
			return err
		})
	}
	switch {
	case l.parseErrs != nil:
		fail("corrupt job record")
		return
	case l.attempts > maxJobAttempts:
		fail("job abandoned after repeated worker failures")
		return
	case l.snap.Principal.TenantID != l.tenant:
		fail("job owner does not belong to the job tenant")
		return
	}
	p := l.snap.Principal
	p.Method = auth.MethodSystem // background execution, owner's permissions
	jctx := auth.WithPrincipal(httpx.WithRequestID(ctx, "report-job-"+l.id.String()), &p)
	var lastProgress time.Time
	progress := func(done, total int) {
		if total == 0 || time.Since(lastProgress) < time.Second {
			return
		}
		lastProgress = time.Now()
		pct := done * 99 / total
		_ = s.d.DB.Tx(wctx, scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(wctx, `UPDATE report_jobs SET progress=$3, lease_until=now() + make_interval(secs => $4)
				WHERE tenant_id=$1 AND id=$2 AND status='running'`, l.tenant, l.id, pct, jobLease.Seconds())
			return err
		})
	}
	limitErr := ErrRowLimit.WithDetails(map[string]any{"limit": s.d.Config.MaxRows})
	rep, err := s.generate(jctx, &p, l.kind, l.filters, &budget{limit: s.d.Config.MaxRows, err: limitErr}, s.d.Config.MaxRows*4, progress)
	if err != nil {
		if ctx.Err() != nil {
			return // shutting down: lease expiry re-queues the job
		}
		s.log.Warn("report job failed", "job", l.id, "kind", l.kind, "err", err)
		fail(publicMessage(err))
		return
	}
	rel, size, err := s.writeFile(l.tenant, l.id, rep, l.format, l.snap.prefs(l.filters.Timezone))
	if err != nil {
		s.log.Error("report job write failed", "job", l.id, "err", err)
		fail("failed to write report file")
		return
	}
	expires := s.d.Now().Add(s.d.Config.FileRetention.Duration)
	err = s.d.DB.Tx(wctx, scope, func(tx pgx.Tx) error {
		tag, err := tx.Exec(wctx, `UPDATE report_jobs SET status='done', progress=100, row_count=$3, file_path=$4, file_size=$5,
			finished_at=now(), expires_at=$6, lease_until=NULL, error=NULL WHERE tenant_id=$1 AND id=$2 AND status='running'`,
			l.tenant, l.id, rep.Rows(), rel, size, expires)
		if err == nil && tag.RowsAffected() == 0 {
			return errors.New("job no longer running")
		}
		return err
	})
	if err != nil {
		s.log.Warn("report job completion not recorded", "job", l.id, "err", err)
		if full, perr := s.safePath(rel); perr == nil {
			_ = os.Remove(full)
		}
	}
}

// publicMessage maps an error to a client-safe message.
func publicMessage(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		// The row limit travels in the message so the UI can localize it
		// ("report exceeds the row limit (limit N rows)", see web reports/errors.ts).
		if d, ok := he.Details.(map[string]any); ok && he.Code == ErrRowLimit.Code {
			if limit, ok := d["limit"].(int); ok {
				return fmt.Sprintf("%s (limit %d rows)", he.Message, limit)
			}
		}
		return he.Message
	}
	return "internal error while generating report"
}

// writeFile renders the report atomically (temp file + rename) and returns
// the path relative to the reports directory.
func (s *Service) writeFile(tenant, id uuid.UUID, rep *Report, f Format, prefs Prefs) (string, int64, error) {
	dir := filepath.Join(s.dir, tenant.String())
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", 0, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := Render(tmp, rep, f, prefs); err != nil {
		return "", 0, err
	}
	if err := tmp.Sync(); err != nil {
		return "", 0, err
	}
	st, err := tmp.Stat()
	if err != nil {
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		return "", 0, err
	}
	rel := tenant.String() + "/" + id.String() + "." + string(f)
	full, err := s.safePath(rel)
	if err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmp.Name(), full); err != nil {
		return "", 0, err
	}
	ok = true
	return rel, st.Size(), nil
}

// PurgeExpired deletes expired job files and rows (reports.fileRetention),
// failed jobs older than the retention period and stale temp files.
func (s *Service) PurgeExpired(ctx context.Context) (int, error) {
	retention := s.d.Config.FileRetention.Duration
	now := s.d.Now()
	var paths []string
	n := 0
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `DELETE FROM report_jobs WHERE (status='done' AND expires_at <= $1)
			OR (status='failed' AND finished_at <= $2) RETURNING file_path`, now, now.Add(-retention))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p *string
			if err := rows.Scan(&p); err != nil {
				return err
			}
			n++
			if p != nil {
				paths = append(paths, *p)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	for _, rel := range paths {
		full, err := s.safePath(rel)
		if err != nil {
			continue
		}
		if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("report file removal failed", "path", rel, "err", err)
		}
	}
	s.purgeTemp(now)
	return n, nil
}

func (s *Service) purgeTemp(now time.Time) {
	tenants, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, t := range tenants {
		if !t.IsDir() {
			continue
		}
		dir := filepath.Join(s.dir, t.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if !strings.HasPrefix(f.Name(), ".tmp-") {
				continue
			}
			if info, err := f.Info(); err == nil && now.Sub(info.ModTime()) > time.Hour {
				_ = os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
}
