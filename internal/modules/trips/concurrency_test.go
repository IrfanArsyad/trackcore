package trips

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

// keyedEnv builds a position.created envelope with an explicit dedupe key so
// several devices (whose fixture position ids overlap) and deliberate
// duplicate deliveries (distinct envelope ids) can share one outbox.
func keyedEnv(t *testing.T, tenant uuid.UUID, p contracts.Position, tag string) eventbus.Envelope {
	t.Helper()
	p.TenantID = tenant
	e, err := eventbus.NewKeyed(fmt.Sprintf("pos:%s:%d:%s", p.DeviceID, p.ID, tag), contracts.TopicPositionCreated, 1, tenant, p.FixTime,
		contracts.PositionCreated{Position: p, Device: contracts.DeviceRef{TenantID: tenant, DeviceID: p.DeviceID}, Latest: true})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func drain(t *testing.T, h *harness, ob *outbox.Outbox) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		n, err := ob.RunOnce(context.Background(), ConsumerName)
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			continue
		}
		var pending, dead int
		err = h.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE status IN ('pending','leased')),
				count(*) FILTER (WHERE status='dead') FROM outbox WHERE consumer=$1`, ConsumerName).Scan(&pending, &dead)
		})
		if err != nil {
			t.Fatal(err)
		}
		if dead > 0 {
			t.Fatalf("%d outbox rows dead-lettered", dead)
		}
		if pending == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond) // a retry is waiting for its backoff
	}
	t.Fatal("outbox not drained in time")
}

// TestConsumerConcurrentDevicesViaOutbox runs the real outbox with parallel
// partitions over several devices whose streams are interleaved and contain
// duplicate deliveries and late positions, while POST /trips/recalculate
// races with the consumer on one device. Every device must converge to the
// pure segmentation of its full stream (TC-09-006 under concurrency).
func TestConsumerConcurrentDevicesViaOutbox(t *testing.T) {
	h := newHarness(t)
	m := &Module{Service: h.svc}
	ob := outbox.New(h.db.DB, outbox.Options{Workers: 8, BatchSize: 64}, nil)
	for _, c := range m.Consumers() {
		if err := ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	const devices = 6
	devs := make([]uuid.UUID, devices)
	streams := make([][]contracts.Position, devices)
	late := make([][]contracts.Position, devices)
	for i := range devs {
		devs[i] = h.device(t, h.ta)
		ps := withDevice(fixtureDay(devs[i]).ps, devs[i])
		streams[i] = ps
		// hold back two positions per device (inside different segments) as late data
		a, b := len(ps)/3+i, 2*len(ps)/3-i
		late[i] = []contracts.Position{ps[a], ps[b]}
		for j, p := range ps {
			if j != a && j != b {
				h.reader.put(h.ta, p)
			}
		}
	}
	enqueue := func(fn func(tx pgx.Tx) error) {
		t.Helper()
		if err := h.db.Tx(context.Background(), database.Tenant(h.ta), fn); err != nil {
			t.Fatal(err)
		}
		ob.Notify()
	}
	// phase 1: interleave all devices' in-order streams with duplicate deliveries
	enqueue(func(tx pgx.Tx) error {
		maxLen := 0
		for _, s := range streams {
			maxLen = max(maxLen, len(s))
		}
		for j := 0; j < maxLen; j++ {
			for i := range devs {
				if j >= len(streams[i]) {
					continue
				}
				p := streams[i][j]
				if p.ID == late[i][0].ID || p.ID == late[i][1].ID {
					continue
				}
				if _, err := ob.Enqueue(context.Background(), tx, keyedEnv(t, h.ta, p, "a"), p.DeviceID.String()); err != nil {
					return err
				}
				if j%7 == 0 { // duplicate delivery with a distinct envelope id
					if _, err := ob.Enqueue(context.Background(), tx, keyedEnv(t, h.ta, p, "dup"), p.DeviceID.String()); err != nil {
						return err
					}
				}
				if j%11 == 5 && j > 0 { // replay of an older position
					q := streams[i][j-3]
					if q.ID != late[i][0].ID && q.ID != late[i][1].ID {
						if _, err := ob.Enqueue(context.Background(), tx, keyedEnv(t, h.ta, q, fmt.Sprintf("replay%d", j)), q.DeviceID.String()); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	})
	// recalculate device 0 repeatedly while the consumer drains
	admin := asPrincipal(pgtest.Admin(h.ta))
	var wg sync.WaitGroup
	recalcErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for k := 0; k < 5; k++ {
			if _, err := h.svc.Recalculate(admin, RecalculateInput{DeviceID: devs[0], From: t0, To: t0.Add(3 * time.Hour)}); err != nil {
				recalcErr <- err
				return
			}
		}
	}()
	drain(t, h, ob)
	wg.Wait()
	select {
	case err := <-recalcErr:
		t.Fatalf("concurrent recalculate: %v", err)
	default:
	}
	// phase 2: the late positions arrive (committed, then their events)
	for i := range devs {
		h.reader.put(h.ta, late[i]...)
	}
	enqueue(func(tx pgx.Tx) error {
		for i := range devs {
			for _, p := range late[i] {
				if _, err := ob.Enqueue(context.Background(), tx, keyedEnv(t, h.ta, p, "late"), p.DeviceID.String()); err != nil {
					return err
				}
				if _, err := ob.Enqueue(context.Background(), tx, keyedEnv(t, h.ta, p, "late-dup"), p.DeviceID.String()); err != nil {
					return err
				}
			}
		}
		return nil
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := h.svc.Recalculate(admin, RecalculateInput{DeviceID: devs[1], From: t0, To: t0.Add(3 * time.Hour)}); err != nil {
			recalcErr <- err
		}
	}()
	drain(t, h, ob)
	wg.Wait()
	select {
	case err := <-recalcErr:
		t.Fatalf("concurrent recalculate: %v", err)
	default:
	}
	for i, d := range devs {
		if got, want := h.materialized(t, h.ta, d), expected(t, streams[i], defaultCfg()); got != want {
			t.Fatalf("device %d diverged from pure segmentation\n got %s\nwant %s", i, got, want)
		}
		v := h.version(t, h.ta, d)
		if v < 1 {
			t.Fatalf("device %d: version %d", i, v)
		}
		var maxRow int
		err := h.db.ReadTx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT coalesce(max(version),0) FROM (
				SELECT version FROM trips WHERE tenant_id=$1 AND device_id=$2
				UNION ALL SELECT version FROM stops WHERE tenant_id=$1 AND device_id=$2) v`, h.ta, d).Scan(&maxRow)
		})
		if err != nil {
			t.Fatal(err)
		}
		if maxRow < 1 || maxRow > v {
			t.Fatalf("device %d: row version %d outside (0, state version %d]", i, maxRow, v)
		}
	}
}

// TestOptimisticRebuildDetectsStaleSnapshot proves a plan computed from an
// outdated snapshot is rejected (and that Apply re-plans instead of
// overwriting newer state).
func TestOptimisticRebuildDetectsStaleSnapshot(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta)
	ps := withDevice(fixtureDay(dev).ps, dev)
	h.deliver(t, h.ta, ps[:40]...)
	var snap *stateRow
	if err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
		var err error
		snap, err = h.svc.repo.lockState(context.Background(), tx, h.ta, dev)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.deliver(t, h.ta, ps[40:]...) // state advances after the snapshot
	_, err := h.svc.rebuildOptimistic(context.Background(), h.ta, dev, defaultCfg(), rebuildReq{snap: snap}, nil)
	if !errors.Is(err, errStale) {
		t.Fatalf("stale snapshot must be rejected, got %v", err)
	}
	if got, want := h.materialized(t, h.ta, dev), expected(t, ps, defaultCfg()); got != want {
		t.Fatal("rejected plan must not change the materialized output")
	}
}
