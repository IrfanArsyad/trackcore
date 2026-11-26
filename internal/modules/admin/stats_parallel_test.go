package admin

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

// Regression (10k-device benchmark): the per-tenant/day counter row was a
// hot row, so parallel outbox partitions blocked each other. Many devices of
// ONE tenant are drained through the real outbox with 8 parallel partitions
// on a connection pool whose lock_timeout is 25 ms: any hot-row wait would
// fail handlers (counted as outbox failures). Counts must stay exact.
func TestStatsConsumerParallelNoHotRow(t *testing.T) {
	base := pgtest.New(t)
	ctx := context.Background()
	db, err := database.Open(ctx, base.DSN+"&lock_timeout=25", database.Options{MaxConns: 12, ApplicationName: "stats-parallel"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var lt string
	if err := db.Pool.QueryRow(ctx, `SHOW lock_timeout`).Scan(&lt); err != nil || lt != "25ms" {
		t.Fatalf("lock_timeout guard not active: %q %v", lt, err)
	}
	tenant := base.Tenant(t, "Fleet")
	cfg := config.Default()
	cfg.Backup.Path, cfg.Server.DataDir = t.TempDir(), t.TempDir()
	m := New(Deps{DB: db, Config: cfg, Version: "test"})

	ob := outbox.New(db, outbox.Options{BatchSize: 200, PollInterval: 20 * time.Millisecond, MaxAttempts: 50}, nil)
	for _, c := range m.Consumers() {
		if c.Concurrency < 8 {
			t.Fatalf("consumer concurrency %d, want >= 8", c.Concurrency)
		}
		if err := ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	const devices, perDevice = 120, 12
	day := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	var envs []eventbus.Envelope
	type item struct {
		env eventbus.Envelope
		dev uuid.UUID
	}
	var items []item
	for d := 0; d < devices; d++ {
		dev := uuid.New()
		proto := "gt06"
		if d%3 == 0 {
			proto = "teltonika"
		}
		for i := 0; i < perDevice; i++ {
			env := positionEnv(t, tenant, dev, proto, day.Add(time.Duration(i)*time.Minute))
			envs = append(envs, env)
			items = append(items, item{env, dev})
		}
	}
	for start := 0; start < len(items); start += 200 {
		end := min(start+200, len(items))
		if err := db.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			for _, it := range items[start:end] {
				if _, err := ob.Enqueue(ctx, tx, it.env, it.dev.String()); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ob.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ob.Notify()
	deadline := time.Now().Add(60 * time.Second)
	for {
		st, err := ob.QueueStats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		left := int64(0)
		for _, s := range st {
			left += s.Pending + s.Leased + s.Dead
		}
		if left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("consumer did not drain: %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := ob.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	if processed, failed := ob.Counters(); failed != 0 || processed != uint64(devices*perDevice) {
		t.Fatalf("outbox processed=%d failed=%d (lock waits/timeouts?)", processed, failed)
	}

	// at-least-once redelivery in parallel must not change the counts
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for _, env := range envs[i*20 : i*20+20] {
				if err := m.Stats.HandlePosition(ctx, env); err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()

	stats, err := m.Stats.Get(serverAdmin(tenant), StatsQuery{From: day, To: day, TenantID: &tenant})
	if err != nil {
		t.Fatal(err)
	}
	wantTelt := int64((devices + 2) / 3 * perDevice)
	if stats.MessagesStored != devices*perDevice || len(stats.Days) != 1 || stats.Days[0].ActiveDevices != devices ||
		stats.Days[0].Protocols["teltonika"] != wantTelt || stats.Days[0].Protocols["gt06"] != devices*perDevice-wantTelt {
		t.Fatalf("statistics not exact: %+v", stats)
	}
}
