package geofences

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
)

// TestConsumerConcurrentDevicesViaOutbox runs the geofences.positions
// consumer through the real outbox with 8 parallel partitions: six devices
// (three via a nested group link on a shared geofence, three with a direct
// link) receive interleaved position streams including a consumer-level
// duplicate and a late position, while group-ancestry caches are invalidated
// and an unrelated geofence is linked/unlinked concurrently. Every device must
// end with exactly the events and visits of the sequential scenario
// (TestConsumerEntryExitHysteresisDwell), in per-device order.
func TestConsumerConcurrentDevicesViaOutbox(t *testing.T) {
	h := newHarness(t)
	root := h.group(t, h.ta, nil)
	child := h.group(t, h.ta, &root)
	dwell := Some(map[string]any{"dwellSeconds": 120.0})
	shared := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), Attributes: dwell})
	direct := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (55.75414 37.6204, 100)"), Attributes: dwell})
	unrelated := h.geofence(t, h.ta, Input{Area: Some("CIRCLE (10 10, 100)")})
	h.link(t, h.ta, auth.ObjGroup, root, shared.ID)

	type devCase struct {
		id    uuid.UUID
		group *uuid.UUID
		fence uuid.UUID
		base  int64
	}
	var devs []devCase
	for i := 0; i < 6; i++ {
		dc := devCase{base: int64(i+1) * 1000}
		if i < 3 {
			dc.group, dc.fence = &child, shared.ID
			dc.id = h.device(t, h.ta, &child)
		} else {
			dc.fence = direct.ID
			dc.id = h.device(t, h.ta, nil)
			h.link(t, h.ta, auth.ObjDevice, dc.id, direct.ID)
		}
		devs = append(devs, dc)
	}

	ob := outbox.New(h.db.DB, outbox.Options{Workers: 8, BatchSize: 7}, nil)
	m := &Module{Service: h.svc}
	for _, c := range m.Consumers() {
		if err := ob.Register(c); err != nil {
			t.Fatal(err)
		}
	}

	// per-device streams (same geometry as the sequential hysteresis/dwell test)
	lats := []float64{out140Lat, in70Lat, out105Lat, cLat, cLat, out140Lat, out105Lat, in70Lat}
	streams := make([][]contracts.PositionCreated, len(devs))
	for i, d := range devs {
		mk := func(id int64, at time.Time, lat float64) contracts.PositionCreated {
			pc := pos(h.ta, d.id, id, at, lat, cLon)
			pc.Device.GroupID = d.group
			return pc
		}
		var s []contracts.PositionCreated
		for k, lat := range lats {
			s = append(s, mk(d.base+int64(k+1), t0.Add(time.Duration(k)*time.Minute), lat))
			switch k {
			case 0: // late position inside the fence: older than the cursor → ignored
				s = append(s, mk(d.base+50, t0.Add(-time.Minute), in70Lat))
			case 3: // consumer-level duplicate (distinct envelope, same position)
				s = append(s, mk(d.base+4, t0.Add(3*time.Minute), cLat))
			}
		}
		streams[i] = s
	}
	// interleave devices round-robin, a few envelopes per transaction
	var envs []struct {
		env eventbus.Envelope
		dev uuid.UUID
	}
	for k := 0; ; k++ {
		added := false
		for i, s := range streams {
			if k >= len(s) {
				continue
			}
			added = true
			env, err := eventbus.NewKeyed(fmt.Sprintf("pos:%s:%d:%d", devs[i].id, k, s[k].Position.ID),
				contracts.TopicPositionCreated, 1, h.ta, s[k].Position.FixTime, s[k])
			if err != nil {
				t.Fatal(err)
			}
			envs = append(envs, struct {
				env eventbus.Envelope
				dev uuid.UUID
			}{env, devs[i].id})
		}
		if !added {
			break
		}
	}
	for start := 0; start < len(envs); start += 5 {
		end := min(start+5, len(envs))
		err := h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
			for _, e := range envs[start:end] {
				if _, err := ob.Enqueue(context.Background(), tx, e.env, e.dev.String()); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// concurrent cache invalidation and link churn on an unrelated geofence
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		lh := h.svc.Links()[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}]
		for i := 0; ctx.Err() == nil; i++ {
			h.svc.InvalidateGroups()
			_ = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
				if i%2 == 0 {
					return lh.Link(context.Background(), tx, h.ta, devs[i%len(devs)].id, unrelated.ID)
				}
				return lh.Unlink(context.Background(), tx, h.ta, devs[(i-1)%len(devs)].id, unrelated.ID)
			})
			_, _ = h.svc.AssignedTo(context.Background(), h.ta, devs[i%len(devs)].id)
		}
	}()

	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := ob.RunOnce(context.Background(), ConsumerName); err != nil {
			t.Fatal(err)
		}
		var open, dead int
		err := h.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE status IN ('pending','leased')),
				count(*) FILTER (WHERE status='dead') FROM outbox WHERE consumer=$1`, ConsumerName).Scan(&open, &dead)
		})
		if err != nil {
			t.Fatal(err)
		}
		if dead > 0 {
			t.Fatalf("%d dead-lettered rows", dead)
		}
		if open == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("outbox not drained: %d rows open", open)
		}
		time.Sleep(10 * time.Millisecond) // retry backoff rows become available later
	}
	cancel()
	wg.Wait()

	// per-device expectation equals the sequential scenario
	h.events.mu.Lock()
	byDev := map[uuid.UUID][]contracts.NewEvent{}
	for _, e := range h.events.events {
		byDev[e.DeviceID] = append(byDev[e.DeviceID], e)
	}
	h.events.mu.Unlock()
	for _, d := range devs {
		evs := byDev[d.id]
		want := []struct {
			typ string
			key string
		}{
			{contracts.EventGeofenceEnter, fmt.Sprintf("geofenceEnter:%s:%s:%d", d.id, d.fence, d.base+2)},
			{contracts.EventGeofenceDwell, fmt.Sprintf("geofenceDwell:%s:%s:%d", d.id, d.fence, d.base+2)},
			{contracts.EventGeofenceExit, fmt.Sprintf("geofenceExit:%s:%s:%d", d.id, d.fence, d.base+6)},
			{contracts.EventGeofenceEnter, fmt.Sprintf("geofenceEnter:%s:%s:%d", d.id, d.fence, d.base+8)},
		}
		if len(evs) != len(want) {
			t.Fatalf("device %d: %d events, want %d: %+v", d.base, len(evs), len(want), evs)
		}
		for i, w := range want {
			if evs[i].Type != w.typ || evs[i].Key != w.key || *evs[i].GeofenceID != d.fence {
				t.Fatalf("device %d event %d: got %s %s, want %s %s", d.base, i, evs[i].Type, evs[i].Key, w.typ, w.key)
			}
		}
		if evs[2].Attributes["duration"] != int64(240) {
			t.Fatalf("device %d exit duration: %v", d.base, evs[2].Attributes["duration"])
		}
		vs := h.visits(t, h.ta, d.id)
		if len(vs) != 2 || vs[0].Open || vs[0].Duration == nil || *vs[0].Duration != 240 ||
			*vs[0].ExitPositionID != d.base+6 || !vs[1].Open || vs[1].EnterPositionID != d.base+8 {
			t.Fatalf("device %d visits: %+v", d.base, vs)
		}
	}
}

// A concurrently deleted geofence (FK on geofence_id) must be retried, while
// a vanished device (FK on device_id) is acknowledged.
func TestDeviceFKViolationClassification(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&pgconn.PgError{Code: "23503", ConstraintName: "geofence_state_tenant_id_device_id_fkey"}, true},
		{&pgconn.PgError{Code: "23503", ConstraintName: "geofence_device_cursor_tenant_id_device_id_fkey"}, true},
		{&pgconn.PgError{Code: "23503", ConstraintName: "events_tenant_id_device_id_fkey"}, true},
		{fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23503", ConstraintName: "geofence_visits_tenant_id_device_id_fkey"}), true},
		{&pgconn.PgError{Code: "23503", ConstraintName: "geofence_state_tenant_id_geofence_id_fkey"}, false},
		{&pgconn.PgError{Code: "23505", ConstraintName: "geofence_state_tenant_id_device_id_fkey"}, false},
		{errors.New("boom"), false},
	}
	for i, c := range cases {
		if got := deviceFKViolation(c.err); got != c.want {
			t.Fatalf("case %d: got %v want %v", i, got, c.want)
		}
	}
}
