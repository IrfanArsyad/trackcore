package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
)

// concurrencyFixture is the shared input of the sequential baseline and the
// concurrent outbox run: six devices (four in one group, two ungrouped),
// each with a drive stream (motion, ignition, overspeed, alarms, fuel,
// driver, text) plus one duplicate envelope and one late position, proximity
// between neighbouring devices, and online/offline status changes.
type concurrencyFixture struct {
	devs    []uuid.UUID
	group   uuid.UUID
	streams [][]contracts.Position // per device, delivery order (incl. duplicate and late)
	all     [][]contracts.Position // per device, every distinct position (reader content)
}

func newConcurrencyFixture() concurrencyFixture {
	f := concurrencyFixture{group: uuid.MustParse("00000000-0000-0000-0000-00000000c0de")}
	for i := 0; i < 6; i++ {
		dev := uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-0000000c%04d", i))
		f.devs = append(f.devs, dev)
		ps := fixtureDrive(dev)
		for j := range ps {
			ps[j].ID = int64(1000*(i+1) + j)
			ps[j].Latitude = 52.5 + float64(i)*0.0005 // ~55 m apart → proximity at the final step
			ps[j].Attributes = cloneAttrs(ps[j].Attributes)
		}
		late := contracts.Position{ID: int64(1000*(i+1) + 50), DeviceID: dev, FixTime: t0.Add(150 * time.Second),
			ServerTime: t0.Add(30 * time.Minute), Valid: true, Latitude: ps[0].Latitude, Longitude: 13.4,
			Attributes: map[string]any{"alarm": "tow", "ignition": false}}
		stream := append([]contracts.Position{}, ps[:5]...)
		stream = append(stream, ps[4]) // duplicate (fresh envelope id: producer retry)
		stream = append(stream, late)
		stream = append(stream, ps[5:]...)
		f.streams = append(f.streams, stream)
		f.all = append(f.all, append(append([]contracts.Position{}, ps...), late))
	}
	return f
}

func cloneAttrs(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (f concurrencyFixture) groupOf(i int) *uuid.UUID {
	if i < 4 {
		g := f.group
		return &g
	}
	return nil
}

// setup registers the fixture devices (explicit ids, so both databases yield
// identical dedupe keys), the reader content and the group in harness h.
func (f concurrencyFixture) setup(t *testing.T, h *harness) {
	t.Helper()
	for i, dev := range f.devs {
		err := h.db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `INSERT INTO devices (tenant_id, id, unique_id, name) VALUES ($1,$2,$3,'dev')`,
				h.ta, dev, "conc-"+dev.String())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		h.dir.mu.Lock()
		h.dir.devices[dev] = contracts.DeviceInfo{ID: dev, TenantID: h.ta, Status: contracts.StatusUnknown, GroupID: f.groupOf(i)}
		h.dir.attrs[dev] = map[string]any{"speedLimit": 30.0, "proximityDistance": 200.0}
		h.dir.mu.Unlock()
		for _, p := range f.all[i] {
			p.TenantID = h.ta
			h.pos.add(p)
		}
		last := f.all[i][len(f.all[i])-2] // newest by fix time (the late one is appended last)
		last.TenantID = h.ta
		h.pos.setLatest(last)
	}
	h.dir.mu.Lock()
	h.dir.groups[f.group] = append([]uuid.UUID{}, f.devs[:4]...)
	h.dir.mu.Unlock()
}

func (f concurrencyFixture) statusEnvs(t *testing.T, h *harness, i int) []eventbus.Envelope {
	return []eventbus.Envelope{
		statusEnv(t, h.ta, f.devs[i], contracts.StatusOnline, contracts.StatusUnknown, t0.Add(-time.Minute)),
		statusEnv(t, h.ta, f.devs[i], contracts.StatusOffline, contracts.StatusOnline, t0.Add(20*time.Minute)),
	}
}

func (f concurrencyFixture) positionEnvs(t *testing.T, h *harness, i int) []eventbus.Envelope {
	var out []eventbus.Envelope
	for k, p := range f.streams[i] {
		e := h.envelope(t, h.ta, p, f.groupOf(i))
		if k == 5 { // the duplicate: same position, different envelope id
			e.ID = uuid.NewString()
		}
		out = append(out, e)
	}
	return out
}

type eventFingerprint struct {
	Key, Type string
	PosID     int64
	Attrs     string
}

func (f concurrencyFixture) snapshot(t *testing.T, h *harness) (map[uuid.UUID][]eventFingerprint, map[uuid.UUID]string) {
	t.Helper()
	evs := map[uuid.UUID][]eventFingerprint{}
	states := map[uuid.UUID]string{}
	for _, dev := range f.devs {
		var fps []eventFingerprint
		for _, r := range h.events(t, h.ta, dev) {
			b, _ := json.Marshal(r.Attrs)
			fp := eventFingerprint{Key: r.Key, Type: r.Type, Attrs: string(b)}
			if r.PosID != nil {
				fp.PosID = *r.PosID
			}
			fps = append(fps, fp)
		}
		sort.Slice(fps, func(i, j int) bool { return fps[i].Key < fps[j].Key })
		evs[dev] = fps
		st := h.state(t, h.ta, dev)
		if st == nil || st.LastPosID == nil {
			t.Fatalf("device %s has no state", dev)
		}
		states[dev] = fmt.Sprintf("%d|%s", *st.LastPosID, stateJSON(t, st))
	}
	return evs, states
}

// TestConsumersConcurrentDevicesViaOutbox runs the events consumers through
// the real outbox with 8 parallel partitions (devices) while the offline and
// inactive jobs run concurrently, and checks the result equals a sequential
// baseline: same events (incl. proximity between concurrently processed
// devices, duplicate and late input) and the same per-device detector state,
// with no handler failure (every outbox row done on its first attempt).
func TestConsumersConcurrentDevicesViaOutbox(t *testing.T) {
	f := newConcurrencyFixture()

	// sequential baseline: handlers called directly, device after device
	base := newHarness(t)
	base.svc.d.Events.StatusEnable = true // exercise status events concurrently too
	f.setup(t, base)
	ctx := context.Background()
	for i := range f.devs {
		for _, e := range f.statusEnvs(t, base, i)[:1] {
			if err := base.svc.HandleDeviceStatus(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		for _, e := range f.positionEnvs(t, base, i) {
			if err := base.svc.HandlePositionCreated(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		if err := base.svc.HandleDeviceStatus(ctx, f.statusEnvs(t, base, i)[1]); err != nil {
			t.Fatal(err)
		}
	}
	wantEvents, wantStates := f.snapshot(t, base)
	total := 0
	for _, evs := range wantEvents {
		total += len(evs)
	}
	if total < 6*10 {
		t.Fatalf("baseline too small to be meaningful: %d events", total)
	}
	hasProx := false
	for _, evs := range wantEvents {
		for _, e := range evs {
			hasProx = hasProx || e.Type == contracts.EventProximityEnter
		}
	}
	if !hasProx {
		t.Fatal("baseline must contain proximity events between concurrently processed devices")
	}

	// concurrent run: everything enqueued interleaved, 8 partitions in parallel
	h := newHarnessOpts(t, outbox.Options{Workers: 8, BatchSize: 25})
	h.svc.d.Events.StatusEnable = true
	f.setup(t, h)
	var queues [][]eventbus.Envelope
	for i := range f.devs {
		st := f.statusEnvs(t, h, i)
		q := append([]eventbus.Envelope{st[0]}, f.positionEnvs(t, h, i)...)
		queues = append(queues, append(q, st[1]))
	}
	for k := 0; ; k++ {
		more := false
		for i, q := range queues {
			if k >= len(q) {
				continue
			}
			more = true
			e := q[k]
			if err := h.db.Tx(ctx, database.Tenant(h.ta), func(tx pgx.Tx) error {
				_, err := h.ob.Enqueue(ctx, tx, e, f.devs[i].String())
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if !more {
			break
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var errs []error
	record := func(err error) {
		if err != nil && runCtx.Err() == nil && !errors.Is(err, context.Canceled) {
			errMu.Lock()
			errs = append(errs, err)
			errMu.Unlock()
		}
	}
	// one loop per consumer (as in production); each RunOnce runs up to 8 devices in parallel
	for _, name := range []string{ConsumerPositions, ConsumerStatus, ConsumerLive} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for runCtx.Err() == nil {
				n, err := h.ob.RunOnce(runCtx, name)
				record(err)
				if n == 0 {
					time.Sleep(2 * time.Millisecond)
				}
			}
		}()
	}
	// scheduler jobs racing with the consumers on the same state rows
	wg.Add(1)
	go func() {
		defer wg.Done()
		for runCtx.Err() == nil {
			_, err := h.svc.RunOfflineCheck(runCtx, t0.Add(12*time.Hour))
			record(err)
			_, err = h.svc.RunInactiveCheck(runCtx, t0.Add(12*time.Hour))
			record(err)
			time.Sleep(time.Millisecond)
		}
	}()

	deadline := time.Now().Add(2 * time.Minute)
	idle := 0
	for idle < 3 {
		if time.Now().After(deadline) {
			cancel()
			wg.Wait()
			t.Fatal("outbox did not drain")
		}
		var pending int
		if err := h.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE status IN ('pending','leased')`).Scan(&pending)
		}); err != nil {
			t.Fatal(err)
		}
		if pending == 0 {
			idle++
		} else {
			idle = 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent run errors: %v", errors.Join(errs...))
	}

	var dead, retried, liveRows int
	if err := h.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='dead'), count(*) FILTER (WHERE attempts > 1 OR last_error IS NOT NULL),
			count(*) FILTER (WHERE consumer=$1) FROM outbox`, ConsumerLive).Scan(&dead, &retried, &liveRows); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if dead != 0 || retried != 0 {
		t.Fatalf("outbox: %d dead, %d retried rows (handler failures under concurrency)", dead, retried)
	}
	if liveRows != total {
		t.Fatalf("event.created rows %d, events %d", liveRows, total)
	}

	gotEvents, gotStates := f.snapshot(t, h)
	for _, dev := range f.devs {
		if fmt.Sprint(gotEvents[dev]) != fmt.Sprint(wantEvents[dev]) {
			t.Fatalf("device %s events differ from sequential baseline:\n got %v\nwant %v", dev, gotEvents[dev], wantEvents[dev])
		}
		if gotStates[dev] != wantStates[dev] {
			t.Fatalf("device %s state differs:\n got %s\nwant %s", dev, gotStates[dev], wantStates[dev])
		}
	}
}

// Concurrent Emit of the same logical event from independent transactions:
// exactly one row, no unique-violation error for the losers.
func TestEmitConcurrentSameKey(t *testing.T) {
	h := newHarness(t)
	dev := h.device(t, h.ta, nil)
	ev := contracts.NewEvent{TenantID: h.ta, DeviceID: dev, Type: contracts.EventAlarm, Key: "alarm:race:1:sos",
		EventTime: t0, Attributes: map[string]any{"alarm": "sos"}}
	const n = 12
	var wg sync.WaitGroup
	start := make(chan struct{})
	created := make([]bool, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = h.db.Tx(context.Background(), database.Tenant(h.ta), func(tx pgx.Tx) error {
				c, err := h.svc.Emit(context.Background(), tx, ev)
				created[i] = c
				time.Sleep(5 * time.Millisecond) // keep the tx open so the others collide
				return err
			})
		}()
	}
	close(start)
	wg.Wait()
	wins := 0
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("emit %d: %v", i, errs[i])
		}
		if created[i] {
			wins++
		}
	}
	if wins != 1 || len(h.events(t, h.ta, dev)) != 1 || countOutbox(t, h, ConsumerLive) != 1 {
		t.Fatalf("created=%d rows=%d outbox=%d", wins, len(h.events(t, h.ta, dev)), countOutbox(t, h, ConsumerLive))
	}
}
