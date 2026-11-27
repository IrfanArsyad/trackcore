package reports

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

// dbEnv is env backed by a fresh migrated database and temp data dir.
func dbEnv(t *testing.T, mod func(*Deps)) (*env, *pgtest.DB) {
	t.Helper()
	db := pgtest.New(t)
	dir := t.TempDir()
	e := newEnv(func(d *Deps) {
		d.DB = db.DB
		d.DataDir = dir
		if mod != nil {
			mod(d)
		}
	})
	e.ta = db.Tenant(t, "A")
	e.tb = db.Tenant(t, "B")
	return e, db
}

func jobInput(ids ...uuid.UUID) JobInput {
	return JobInput{Kind: KindRoute, Format: FormatCSV, Filters: rng(ids...)}
}

// TC-21-010: creation, pagination, authorization, worker, download.
func TestJobsLifecycleAndAuthorization(t *testing.T) {
	e, _ := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	for i := 0; i < 3; i++ {
		e.pos.add(a, t0.Add(time.Duration(i)*time.Minute), -6.3, 106.7, 10, nil)
	}
	owner := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator, Readonly: true}
	e.acc.link(owner.UserID, auth.ObjDevice, a.ID)
	octx := asP(owner)

	if _, err := e.s.CreateJob(context.Background(), jobInput(a.ID)); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := e.s.CreateJob(octx, JobInput{Kind: "nope", Filters: rng(a.ID)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad kind: %v", err)
	}
	if _, err := e.s.CreateJob(octx, JobInput{Kind: KindRoute, Format: "pdf", Filters: rng(a.ID)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad format: %v", err)
	}
	if _, err := e.s.CreateJob(octx, jobInput(uuid.New())); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	var jobs []*Job
	for i := 0; i < 3; i++ {
		j, err := e.s.CreateJob(octx, jobInput(a.ID))
		if err != nil {
			t.Fatal(err)
		}
		if j.Status != JobQueued || !j.Filters.From.Equal(t0) {
			t.Fatalf("new job: %+v", j)
		}
		jobs = append(jobs, j)
	}
	page1, next, err := e.s.ListJobs(octx, httpx.Page{Limit: 2})
	if err != nil || len(page1) != 2 || next == "" {
		t.Fatalf("page 1: %d %q %v", len(page1), next, err)
	}
	page2, next2, err := e.s.ListJobs(octx, httpx.Page{Limit: 2, Offset: 2})
	if err != nil || len(page2) != 1 || next2 != "" {
		t.Fatalf("page 2: %d %q %v", len(page2), next2, err)
	}
	if _, err := e.s.OpenDownload(octx, jobs[0].ID); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("download before done: %v", err)
	}

	other := asP(&auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator})
	cross := asP(admin(e.tb))
	for name, ctx := range map[string]context.Context{"other user": other, "cross tenant": cross} {
		if _, err := e.s.GetJob(ctx, jobs[0].ID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s get: %v", name, err)
		}
		if items, _, _ := e.s.ListJobs(ctx, httpx.Page{Limit: 10}); len(items) != 0 {
			t.Fatalf("%s list: %d", name, len(items))
		}
	}
	// tenant admin of the same tenant sees the job
	if _, err := e.s.GetJob(asP(admin(e.ta)), jobs[0].ID); err != nil {
		t.Fatalf("tenant admin: %v", err)
	}

	for {
		n, err := e.s.ProcessPending(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	j, err := e.s.GetJob(octx, jobs[0].ID)
	if err != nil || j.Status != JobDone || j.Progress != 100 || j.Rows != 3 || j.ExpiresAt == nil || *j.FileSize == 0 {
		t.Fatalf("finished job: %+v %v", j, err)
	}
	d, err := e.s.OpenDownload(octx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(d.File).ReadAll()
	d.File.Close()
	if err != nil || len(recs) != 4 || d.Name != "route-20261101-20261102.csv" {
		t.Fatalf("download: %d %q %v", len(recs), d.Name, err)
	}
	for name, ctx := range map[string]context.Context{"other user": other, "cross tenant": cross} {
		if _, err := e.s.OpenDownload(ctx, j.ID); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s download: %v", name, err)
		}
	}
}

// TC-21-010 failure paths: reader failure, row limit, quota.
func TestJobFailuresAndQuota(t *testing.T) {
	e, _ := dbEnv(t, func(d *Deps) { d.Config.MaxRows = 2 })
	a := e.devs.add(e.ta, "Alpha", nil)
	for i := 0; i < 3; i++ {
		e.pos.add(a, t0.Add(time.Duration(i)*time.Minute), 1, 1, 1, nil)
	}
	ctx := asP(admin(e.ta))
	big, err := e.s.CreateJob(ctx, jobInput(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	j, _ := e.s.GetJob(ctx, big.ID)
	if j.Status != JobFailed || j.Error == nil || !strings.HasPrefix(*j.Error, "report exceeds the row limit (limit ") {
		t.Fatalf("row limit job: %+v", j)
	}
	e.pos.err = errors.New("connection refused to 10.0.0.5")
	broken, _ := e.s.CreateJob(ctx, jobInput(a.ID))
	_, _ = e.s.ProcessPending(context.Background())
	j, _ = e.s.GetJob(ctx, broken.ID)
	if j.Status != JobFailed || *j.Error != "internal error while generating report" {
		t.Fatalf("reader failure must be recorded without leaking internals: %+v", *j.Error)
	}
	if _, err := e.s.OpenDownload(ctx, j.ID); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("download failed job: %v", err)
	}
	for i := 0; i < maxActiveJobsPerUser; i++ {
		if _, err := e.s.CreateJob(ctx, jobInput(a.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.CreateJob(ctx, jobInput(a.ID)); !errors.Is(err, httpx.ErrRateLimited) {
		t.Fatalf("active job quota: %v", err)
	}
}

// Crash safety: a job left running with an expired lease is recovered.
func TestJobLeaseRecovery(t *testing.T) {
	e, db := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Minute), 1, 1, 1, nil)
	ctx := asP(admin(e.ta))
	j, err := e.s.CreateJob(ctx, jobInput(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(t, `UPDATE report_jobs SET status='running', attempts=1, lease_until=now() - interval '1 minute' WHERE id=$1`, j.ID)
	if n, err := e.s.ProcessPending(context.Background()); err != nil || n != 1 {
		t.Fatalf("recovery: %d %v", n, err)
	}
	if got, _ := e.s.GetJob(ctx, j.ID); got.Status != JobDone {
		t.Fatalf("recovered job: %+v", got)
	}
	// a live lease is never stolen
	j2, _ := e.s.CreateJob(ctx, jobInput(a.ID))
	db.Exec(t, `UPDATE report_jobs SET status='running', lease_until=now() + interval '5 minutes' WHERE id=$1`, j2.ID)
	if n, _ := e.s.ProcessPending(context.Background()); n != 0 {
		t.Fatalf("leased job processed twice: %d", n)
	}
	// repeated crashes are abandoned
	db.Exec(t, `UPDATE report_jobs SET lease_until=now() - interval '1 minute', attempts=$2 WHERE id=$1`, j2.ID, maxJobAttempts)
	_, _ = e.s.ProcessPending(context.Background())
	if got, _ := e.s.GetJob(ctx, j2.ID); got.Status != JobFailed {
		t.Fatalf("abandoned job: %+v", got)
	}
}

// TC-21-010 file retention job.
func TestJobRetentionPurge(t *testing.T) {
	var shift atomic.Int64
	e, _ := dbEnv(t, func(d *Deps) {
		d.Now = func() time.Time { return time.Now().UTC().Add(time.Duration(shift.Load())) }
		d.Config.FileRetention.Duration = time.Hour
	})
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Minute), 1, 1, 1, nil)
	ctx := asP(admin(e.ta))
	j, _ := e.s.CreateJob(ctx, jobInput(a.ID))
	_, _ = e.s.ProcessPending(context.Background())
	got, _ := e.s.GetJob(ctx, j.ID)
	full, err := e.s.safePath(*got.filePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatalf("file missing: %v", err)
	}
	stale := filepath.Join(filepath.Dir(full), ".tmp-stale")
	_ = os.WriteFile(stale, []byte("x"), 0o600)
	_ = os.Chtimes(stale, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	if n, err := e.s.PurgeExpired(context.Background()); err != nil || n != 0 {
		t.Fatalf("premature purge: %d %v", n, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale temp file not removed")
	}
	shift.Store(int64(2 * time.Hour))
	if _, err := e.s.OpenDownload(ctx, j.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("expired download: %v", err)
	}
	if n, err := e.s.PurgeExpired(context.Background()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatal("expired file not removed")
	}
	if _, err := e.s.GetJob(ctx, j.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("expired row: %v", err)
	}
}

func TestSafePath(t *testing.T) {
	s := NewService(Deps{DataDir: t.TempDir()})
	for _, bad := range []string{"", "../x", "/etc/passwd", "a/../../b"} {
		if _, err := s.safePath(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := s.safePath("t/j.csv"); err != nil {
		t.Fatal(err)
	}
}

// Background worker started by the module processes queued jobs and stops cleanly.
func TestWorkerStartStop(t *testing.T) {
	e, _ := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Minute), 1, 1, 1, nil)
	m := &Module{Service: e.s}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := asP(admin(e.ta))
	in := jobInput(a.ID)
	in.Format = FormatXLSX
	j, err := e.s.CreateJob(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		got, _ := e.s.GetJob(ctx, j.ID)
		if got.Status == JobDone {
			d, err := e.s.OpenDownload(ctx, j.ID)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(d.File)
			d.File.Close()
			if len(b) < 4 || string(b[:2]) != "PK" {
				t.Fatal("xlsx file is not a zip")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker did not finish job: %+v", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
}

// HTTP adapter for jobs: 202 on create, list envelope, ranged download.
func TestJobsHTTP(t *testing.T) {
	e, _ := dbEnv(t, nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Minute), 1, 1, 1, nil)
	m := &Module{Service: e.s}
	r := chi.NewRouter()
	p := admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m.Routes(r)
	body := `{"kind":"route","format":"csv","filters":{"deviceIds":["` + a.ID.String() + `"],"from":"2026-11-01","to":"2026-11-01","timezone":"Asia/Jakarta"}}`
	req := httptest.NewRequest(http.MethodPost, "/reports/jobs", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var j Job
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &j) != nil || j.Filters.Timezone != "Asia/Jakarta" {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/reports/jobs", strings.NewReader(`{"kind":"route","bogus":1}`))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 422 {
		t.Fatalf("unknown field: %d", w.Code)
	}
	_, _ = e.s.ProcessPending(context.Background())
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/reports/jobs?limit=1", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"done"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/reports/jobs/"+j.ID.String()+"/download", nil)
	req.Header.Set("Range", "bytes=0-5")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent || w.Body.Len() != 6 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("ranged download: %d %d %v", w.Code, w.Body.Len(), w.Header())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/reports/jobs/"+uuid.NewString()+"/download", nil))
	if w.Code != 404 {
		t.Fatalf("unknown job: %d", w.Code)
	}
}
