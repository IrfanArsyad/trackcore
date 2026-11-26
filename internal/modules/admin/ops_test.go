package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

func TestHealthJobsAndOutbox(t *testing.T) {
	reg := testRegistry(t)
	var sched *scheduler.Scheduler
	var ob *outbox.Outbox
	e := newEnv(t, func(d *Deps) {
		sched = scheduler.New(d.DB, nil)
		ob = outbox.New(d.DB, outbox.Options{MaxAttempts: 1}, nil)
		d.Registry, d.Scheduler, d.Outbox = reg, sched, ob
	})
	ctx := context.Background()
	sa := serverAdmin(e.ta)
	runs := 0
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(sched.Register(scheduler.Job{Name: "test.ok", Every: time.Hour, Run: func(context.Context) error { runs++; return nil }}))
	must(sched.Register(scheduler.Job{Name: "test.fail", Every: time.Hour, Run: func(context.Context) error { return errors.New("boom") }}))
	for _, j := range e.m.Jobs() {
		must(sched.Register(j))
	}
	must(ob.Register(outbox.Consumer{Name: "test.dead", Topics: []string{"test.topic"},
		Handler: func(context.Context, eventbus.Envelope) error { return outbox.Permanent(errors.New("nope")) }}))
	must(reg.StartAll(ctx))
	must(sched.Start(ctx))
	t.Cleanup(func() { _ = sched.Stop(context.Background()) })

	h, err := e.m.Ops.Health(sa)
	if err != nil || h.Status != HealthOK || !h.Database.OK || len(h.Modules) != 5 || len(h.Jobs) != 3 || len(h.Disks) < 2 {
		t.Fatalf("health: %+v %v", h, err)
	}
	for _, d := range h.Disks {
		if d.Error != "" || d.TotalBytes == 0 {
			t.Fatalf("disk: %+v", d)
		}
	}

	res, err := e.m.Ops.RunJob(sa, "test.ok")
	if err != nil || !res.Ran || res.Status != "success" || runs != 1 {
		t.Fatalf("run ok: %+v %v", res, err)
	}
	if res, err = e.m.Ops.RunJob(sa, "test.fail"); err != nil || res.Status != "failure" || res.Error == "" {
		t.Fatalf("run fail: %+v %v", res, err)
	}
	if _, err := e.m.Ops.RunJob(sa, "missing.job"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown job: %v", err)
	}
	if _, err := e.m.Ops.RunJob(sa, "../etc"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invalid job name: %v", err)
	}
	// another instance holding the advisory lock → 409
	conn, err := e.db.Pool.Acquire(ctx)
	must(err)
	_, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, database.AdvisoryKey("job:test.ok"))
	must(err)
	if _, err := e.m.Ops.RunJob(sa, "test.ok"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("locked job: %v", err)
	}
	_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, database.AdvisoryKey("job:test.ok"))
	conn.Release()
	js, err := e.m.Ops.Jobs(sa)
	if err != nil || len(js) != 3 {
		t.Fatalf("jobs: %d %v", len(js), err)
	}
	// failed job degrades health
	if h, _ = e.m.Ops.Health(sa); h.Status != HealthDegraded {
		t.Fatalf("health after failed job: %+v", h)
	}

	// dead-lettered event → visible in stats → requeue
	env, _ := eventbus.New("test.topic", 1, e.ta, time.Now(), map[string]any{"x": 1})
	must(e.db.Tx(ctx, database.Tenant(e.ta), func(tx pgx.Tx) error {
		_, err := ob.Enqueue(ctx, tx, env, "p")
		return err
	}))
	if _, err := ob.RunOnce(ctx, "test.dead"); err != nil {
		t.Fatal(err)
	}
	v, err := e.m.Ops.Outbox(sa)
	if err != nil || len(v.Consumers) != 1 || v.Consumers[0].Dead != 1 {
		t.Fatalf("outbox view: %+v %v", v, err)
	}
	n, err := e.m.Ops.Requeue(sa, "test.dead")
	if err != nil || n != 1 {
		t.Fatalf("requeue: %d %v", n, err)
	}
	if _, err := e.m.Ops.Requeue(sa, "bad name!"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid consumer: %v", err)
	}
	var audited int
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('job.run','outbox.requeue') AND tenant_id IS NULL`).Scan(&audited)
	if audited != 3 {
		t.Fatalf("ops audit rows: %d", audited)
	}

	// authorization: everything is server-admin only
	ta := tenantAdmin(e.ta)
	checks := []func() error{
		func() error { _, err := e.m.Ops.Health(ta); return err },
		func() error { _, err := e.m.Ops.Jobs(ta); return err },
		func() error { _, err := e.m.Ops.RunJob(ta, "test.ok"); return err },
		func() error { _, err := e.m.Ops.Outbox(ta); return err },
		func() error { _, err := e.m.Ops.Requeue(ta, "test.dead"); return err },
	}
	for i, c := range checks {
		if err := c(); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("check %d: want forbidden, got %v", i, err)
		}
	}
}
