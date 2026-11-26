package operations

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
	"trackcore/internal/testutil/pgtest"
)

// TC-30-007: queue depth/lag, job health and pool gauges from a real database.
func TestCollectorWithDatabase(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	ob := outbox.New(db.DB, outbox.Options{}, nil)
	if err := ob.Register(outbox.Consumer{Name: "ops.test", Topics: []string{"ops.*"}, Handler: func(context.Context, eventbus.Envelope) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	enqueue := func() {
		env, err := eventbus.New("ops.ping", 1, [16]byte{}, time.Now(), map[string]any{"n": 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			_, err := ob.Enqueue(ctx, tx, env, "p")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue()
	sch := scheduler.New(db.DB, nil)
	db.Exec(t, `INSERT INTO scheduled_jobs (name, interval_seconds, last_run_at, last_status, last_duration_ms, run_count)
		VALUES ('ops.job', 60, now(), 'failure', 1500, 3)`)

	now := time.Unix(1_800_000_000, 0)
	c := NewCollector(CollectorSources{DB: db.DB, Outbox: ob, Scheduler: sch, Now: func() time.Time { return now }, CacheTTL: 10 * time.Second})
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(c)
	got := gather(t, reg)
	for k, v := range map[string]float64{
		`trackcore_outbox_rows{consumer="ops.test",status="pending"}`: 1,
		`trackcore_outbox_rows{consumer="ops.test",status="dead"}`:    0,
		`trackcore_job_last_success{job="ops.job"}`:                   0,
		`trackcore_job_last_duration_seconds{job="ops.job"}`:          1.5,
		`trackcore_job_runs{job="ops.job"}`:                           3,
		`trackcore_db_pool_connections{state="max"}`:                  10,
		`trackcore_operations_scrape_errors_total`:                    0,
	} {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v (all %v)", k, got[k], v, got)
		}
	}
	if _, ok := got[`trackcore_outbox_lag_seconds{consumer="ops.test"}`]; !ok {
		t.Fatal("missing lag gauge")
	}
	// cached within TTL: a new row is not visible until the cache expires
	enqueue()
	if g := gather(t, reg)[`trackcore_outbox_rows{consumer="ops.test",status="pending"}`]; g != 1 {
		t.Fatalf("cache not used: %v", g)
	}
	now = now.Add(11 * time.Second)
	if g := gather(t, reg)[`trackcore_outbox_rows{consumer="ops.test",status="pending"}`]; g != 2 {
		t.Fatalf("cache not refreshed: %v", g)
	}
	// database failure is counted, not fatal for the scrape
	db.Close()
	now = now.Add(11 * time.Second)
	if g := gather(t, reg)[`trackcore_operations_scrape_errors_total`]; g < 1 {
		t.Fatalf("scrape errors not counted: %v", g)
	}
}
