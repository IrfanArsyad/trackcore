package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

func positionEnv(t *testing.T, tenant, device uuid.UUID, proto string, at time.Time) eventbus.Envelope {
	t.Helper()
	pc := contracts.PositionCreated{Position: contracts.Position{TenantID: tenant, DeviceID: device, Protocol: proto, ServerTime: at, FixTime: at},
		Device: contracts.DeviceRef{TenantID: tenant, DeviceID: device}, Latest: true}
	env, err := eventbus.New(contracts.TopicPositionCreated, 1, tenant, at, pc)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestStatisticsConsumerIdempotentAndQuery(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	var e env
	e = newEnv(t, func(d *Deps) { d.Now = fixedNow(now) })
	e.m.Stats.devices = fakeDevices{byTenant: map[uuid.UUID][]contracts.DeviceInfo{
		e.ta: {{Status: contracts.StatusOnline}, {Status: contracts.StatusOffline}},
		e.tb: {{Status: contracts.StatusOnline}},
	}}
	ctx := context.Background()
	d1, d2 := uuid.New(), uuid.New()
	first := positionEnv(t, e.ta, d1, "gt06", now)
	for i := 0; i < 3; i++ { // redelivery of the same envelope counts once
		if err := e.m.Stats.HandlePosition(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	for _, ev := range []eventbus.Envelope{
		positionEnv(t, e.ta, d1, "gt06", now.Add(time.Minute)),
		positionEnv(t, e.ta, d2, "osmand", now.Add(2*time.Minute)),
		positionEnv(t, e.tb, uuid.New(), "gt06", now.Add(-24*time.Hour)),
	} {
		if err := e.m.Stats.HandlePosition(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	st, err := e.m.Stats.Get(serverAdmin(e.ta), StatsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if st.MessagesStored != 4 || st.Tenants != 2 || *st.Devices != 3 || *st.DevicesOnline != 2 || len(st.Days) != 2 {
		t.Fatalf("stats: %+v", st)
	}
	today := st.Days[1]
	if today.Day != "2026-11-20" || today.MessagesStored != 3 || today.ActiveDevices != 2 || today.Protocols["gt06"] != 2 || today.Protocols["osmand"] != 1 {
		t.Fatalf("today: %+v", today)
	}
	if st.Runtime.Version != "test" || st.Runtime.Goroutines == 0 {
		t.Fatalf("runtime: %+v", st.Runtime)
	}
	// tenant filter
	st, _ = e.m.Stats.Get(serverAdmin(e.ta), StatsQuery{TenantID: &e.tb})
	if st.MessagesStored != 1 || *st.Devices != 1 {
		t.Fatalf("tenant filter: %+v", st)
	}
	// invalid ranges and authorization
	if _, err := e.m.Stats.Get(serverAdmin(e.ta), StatsQuery{From: now, To: now.Add(-48 * time.Hour)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("inverted range: %v", err)
	}
	if _, err := e.m.Stats.Get(serverAdmin(e.ta), StatsQuery{From: now.AddDate(-2, 0, 0), To: now}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range too large: %v", err)
	}
	if _, err := e.m.Stats.Get(tenantAdmin(e.ta), StatsQuery{}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin: %v", err)
	}
	// malformed envelopes are permanent failures
	bad := first
	bad.Data = []byte(`{"position":"nope"}`)
	var perm outbox.PermanentError
	if err := e.m.Stats.HandlePosition(ctx, bad); !errors.As(err, &perm) {
		t.Fatalf("bad payload: %v", err)
	}
	noTenant, _ := eventbus.New(contracts.TopicPositionCreated, 1, uuid.Nil, now, contracts.PositionCreated{})
	if err := e.m.Stats.HandlePosition(ctx, noTenant); !errors.As(err, &perm) {
		t.Fatalf("no tenant: %v", err)
	}
	// retention removes rows older than the window and the dedupe ledger
	e.db.Exec(t, `INSERT INTO admin_device_day_stats (tenant_id, day, device_id, protocol, messages) VALUES ($1, '2020-01-01', gen_random_uuid(), 'gt06', 5)`, e.ta)
	e.db.Exec(t, `UPDATE admin_stats_events SET processed_at = now() - interval '30 days'`)
	if err := e.m.Stats.PruneStats(ctx); err != nil {
		t.Fatal(err)
	}
	var old, ledger int
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_device_day_stats WHERE day < '2021-01-01'`).Scan(&old)
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_stats_events`).Scan(&ledger)
	if old != 0 || ledger != 0 {
		t.Fatalf("retention: old=%d ledger=%d", old, ledger)
	}
}

// TestStatisticsConsumerThroughOutbox wires Consumers() into a real outbox.
func TestStatisticsConsumerThroughOutbox(t *testing.T) {
	e := newEnv(t, nil)
	ob := outbox.New(e.db.DB, outbox.Options{}, nil)
	for _, c := range e.m.Consumers() {
		if err := ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	ev := positionEnv(t, e.ta, uuid.New(), "teltonika", time.Now().UTC())
	for i := 0; i < 2; i++ {
		if err := e.db.Tx(ctx, database.Tenant(e.ta), func(tx pgx.Tx) error {
			_, err := ob.Enqueue(ctx, tx, ev, "dev")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := ob.RunOnce(ctx, StatsConsumerName); err != nil || n != 1 {
		t.Fatalf("run: %d %v", n, err)
	}
	var msgs int64
	if err := e.db.Pool.QueryRow(ctx, `SELECT coalesce(sum(messages),0) FROM admin_device_day_stats`).Scan(&msgs); err != nil || msgs != 1 {
		t.Fatalf("messages: %d %v", msgs, err)
	}
}
