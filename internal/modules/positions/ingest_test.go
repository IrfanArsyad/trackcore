package positions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/modules/devices"
	"trackcore/internal/protocol"
)

type fixtureFile struct {
	UniqueID string `json:"uniqueId"`
	Filter   struct {
		Enable, Zero, Duplicate bool
	} `json:"filter"`
	Frames []struct {
		Name      string `json:"name"`
		Positions []struct {
			FixTime    time.Time      `json:"fixTime"`
			Lat        float64        `json:"lat"`
			Lon        float64        `json:"lon"`
			Speed      float64        `json:"speed"`
			Course     float64        `json:"course"`
			Valid      bool           `json:"valid"`
			MessageKey string         `json:"messageKey"`
			Attributes map[string]any `json:"attributes"`
		} `json:"positions"`
		Expect struct {
			Accepted, Duplicates, Filtered int
			LatestFix                      time.Time `json:"latestFix"`
		} `json:"expect"`
	} `json:"frames"`
	Final struct {
		Stored, Outbox int
	} `json:"final"`
}

// TC-06-001, TC-06-002, TC-06-005, TC-06-006, TC-06-007: deterministic
// duplicate, late and replayed input against the fixture.
func TestIngestFixtureReplayLateDuplicate(t *testing.T) {
	b, err := os.ReadFile("testdata/replay_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(d *Deps) {
		d.Filter = config.FilterConfig{Enable: fx.Filter.Enable, Zero: fx.Filter.Zero, Duplicate: fx.Filter.Duplicate}
	})
	dev := e.device(t, e.ta, fx.UniqueID)
	// replay the whole fixture twice: the second pass must be all duplicates/filtered
	for pass := 0; pass < 2; pass++ {
		for _, f := range fx.Frames {
			var ps []protocol.Position
			for _, p := range f.Positions {
				ps = append(ps, protocol.Position{FixTime: p.FixTime, DeviceTime: p.FixTime, Latitude: p.Lat, Longitude: p.Lon,
					Speed: p.Speed, Course: p.Course, Valid: p.Valid, MessageKey: p.MessageKey, Attributes: p.Attributes})
			}
			res := e.ingest(t, fx.UniqueID, ps...)
			if pass == 0 && (res.Accepted != f.Expect.Accepted || res.Duplicates != f.Expect.Duplicates || res.Filtered != f.Expect.Filtered) {
				t.Fatalf("%s: got accepted=%d duplicates=%d filtered=%d, want %+v", f.Name, res.Accepted, res.Duplicates, res.Filtered, f.Expect)
			}
			if pass == 1 && res.Accepted != 0 {
				t.Fatalf("replay pass %s accepted %d", f.Name, res.Accepted)
			}
			if res.Device.DeviceID != dev {
				t.Fatalf("%s: device %v", f.Name, res.Device.DeviceID)
			}
			wantLatest := f.Expect.LatestFix
			if pass == 1 {
				wantLatest = fx.Frames[len(fx.Frames)-1].Expect.LatestFix
			}
			if l := e.latest(t, e.ta, dev); l == nil || !l.FixTime.Equal(wantLatest) {
				t.Fatalf("%s: latest %v want %v", f.Name, l, wantLatest)
			}
		}
	}
	if n := e.stored(t, dev); n != fx.Final.Stored {
		t.Fatalf("stored %d want %d", n, fx.Final.Stored)
	}
	if n := e.outboxRows(t); n != fx.Final.Outbox {
		t.Fatalf("outbox %d want %d", n, fx.Final.Outbox)
	}
	// late position event is flagged as not-latest; course normalized
	var lateLatest bool
	var course float64
	err = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(context.Background(), `SELECT (payload->'data'->>'latest')::boolean FROM outbox
			WHERE topic='position.created' AND (payload->'data'->'position'->>'fixTime')::timestamptz = '2026-11-20T10:00:30Z'`).Scan(&lateLatest); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), `SELECT course FROM positions WHERE fix_time='2026-11-20T10:01:00Z'`).Scan(&course)
	})
	if err != nil {
		t.Fatal(err)
	}
	if lateLatest || course != 90 {
		t.Fatalf("late latest flag %v, course %v", lateLatest, course)
	}
	// late position accumulates from its predecessor by fix time
	ps, _ := e.svc.Range(context.Background(), e.ta, dev, fixedNow.Add(-3*time.Hour), fixedNow, 100, nil)
	if len(ps) != 5 || !ps[1].FixTime.Equal(time.Date(2026, 11, 20, 10, 0, 30, 0, time.UTC)) {
		t.Fatalf("range order: %d", len(ps))
	}
	want := Distance(52.5, 13.4, 52.5005, 13.4)
	if math.Abs(ps[1].Distance-want) > 0.01 || math.Abs(ps[1].TotalDistance-ps[0].TotalDistance-want) > 0.02 {
		t.Fatalf("late distance %v total %v want %v", ps[1].Distance, ps[1].TotalDistance, want)
	}
}

// TC-06-004: upstream default duplicate filter catches retransmission of the live fix.
func TestIngestDefaultDuplicateFilter(t *testing.T) {
	e := newEnv(t, func(d *Deps) { d.Filter = config.FilterConfig{Enable: true, Zero: true, Duplicate: true} })
	dev := e.device(t, e.ta, "dup-filter")
	p := fix(fixedNow.Add(-time.Hour), 1, 1, 3, map[string]any{"a": 1})
	if r := e.ingest(t, "dup-filter", p); r.Accepted != 1 {
		t.Fatalf("first: %+v", r)
	}
	if r := e.ingest(t, "dup-filter", p); r.Filtered != 1 || r.Accepted != 0 {
		t.Fatalf("retransmission: %+v", r)
	}
	if e.stored(t, dev) != 1 || e.outboxRows(t) != 1 {
		t.Fatal("duplicate produced domain effects")
	}
}

func TestIngestUnknownDisabledAndMultiDevice(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "nope",
		Result: &protocol.Result{Positions: []protocol.Position{fix(fixedNow, 1, 1, 0, nil)}}}); !errors.Is(err, contracts.ErrUnknownDevice) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{
		Result: &protocol.Result{Positions: []protocol.Position{fix(fixedNow, 1, 1, 0, nil)}}}); !errors.Is(err, contracts.ErrUnknownDevice) {
		t.Fatalf("no identity: %v", err)
	}
	d := e.device(t, e.ta, "to-disable")
	yes := true
	if _, err := e.dev.Update(admin(e.ta), d, devices.DeviceInput{Disabled: devices.Optional[bool]{Set: true, Value: &yes}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "to-disable",
		Result: &protocol.Result{Positions: []protocol.Position{fix(fixedNow, 1, 1, 0, nil)}}}); !errors.Is(err, contracts.ErrDeviceDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	if e.stored(t, d) != 0 {
		t.Fatal("disabled device stored")
	}
	// multi-device frame: per-position identity, unknown sub-device dropped
	gw := e.device(t, e.ta, "gateway")
	sub := e.device(t, e.tb, "sub-in-b")
	p1 := fix(fixedNow.Add(-time.Minute), 1, 1, 0, nil)
	p2 := fix(fixedNow.Add(-time.Minute), 2, 2, 0, nil)
	p2.UniqueID = "sub-in-b"
	p3 := fix(fixedNow.Add(-time.Minute), 3, 3, 0, nil)
	p3.UniqueID = "unknown-sub"
	r := e.ingest(t, "gateway", p1, p2, p3)
	if r.Accepted != 2 || r.Filtered != 1 || r.Device.DeviceID != gw {
		t.Fatalf("multi-device: %+v", r)
	}
	if e.stored(t, gw) != 1 || e.stored(t, sub) != 1 {
		t.Fatal("multi-device rows")
	}
	// identification-only frame records communication time
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "gateway", Protocol: "test",
		ReceivedAt: fixedNow, Result: &protocol.Result{Identify: "gateway"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{}); err != nil {
		t.Fatal("nil result must be a no-op")
	}
}

// TC-06-009: latest position, positions and outbox commit atomically.
func TestAtomicLatestAndOutboxCrashSafety(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "atomic")
	e.dir.mu.Lock()
	e.dir.fail = true
	e.dir.mu.Unlock()
	_, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "atomic", ReceivedAt: fixedNow,
		Result: &protocol.Result{Positions: []protocol.Position{fix(fixedNow.Add(-2*time.Minute), 1, 1, 1, nil), fix(fixedNow.Add(-time.Minute), 1.001, 1, 1, nil)}}})
	if !errors.Is(err, errInjected) {
		t.Fatalf("want injected failure, got %v", err)
	}
	if e.stored(t, dev) != 0 || e.outboxRows(t) != 0 || e.latest(t, e.ta, dev) != nil {
		t.Fatal("partial commit after failure inside the transaction")
	}
	e.dir.mu.Lock()
	e.dir.fail = false
	e.dir.mu.Unlock()
	// the device retransmits the un-ACKed frame: now everything commits once
	for i := 0; i < 2; i++ {
		e.ingest(t, "atomic", fix(fixedNow.Add(-2*time.Minute), 1, 1, 1, nil), fix(fixedNow.Add(-time.Minute), 1.001, 1, 1, nil))
	}
	if e.stored(t, dev) != 2 || e.outboxRows(t) != 2 {
		t.Fatalf("stored %d outbox %d", e.stored(t, dev), e.outboxRows(t))
	}
	// every outbox row references an existing position and vice versa
	orphans := e.count(t, `SELECT count(*) FROM outbox o WHERE o.topic='position.created' AND NOT EXISTS
		(SELECT 1 FROM positions p WHERE p.id = (o.payload->'data'->'position'->>'id')::bigint)`)
	missing := e.count(t, `SELECT count(*) FROM positions p WHERE NOT EXISTS
		(SELECT 1 FROM outbox o WHERE o.topic='position.created' AND (o.payload->'data'->'position'->>'id')::bigint = p.id)`)
	if orphans != 0 || missing != 0 {
		t.Fatalf("orphans %d missing %d", orphans, missing)
	}
	l := e.latest(t, e.ta, dev)
	if l == nil || !l.FixTime.Equal(fixedNow.Add(-time.Minute)) {
		t.Fatalf("latest: %+v", l)
	}
	var last *time.Time
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT last_update FROM devices WHERE id=$1`, dev).Scan(&last)
	})
	if last == nil || !last.Equal(fixedNow) {
		t.Fatalf("device last update %v", last)
	}
}

// TC-06-004: invalid fix policy store|reject|useLast and outdated handling.
func TestInvalidFixPolicyAndOutdated(t *testing.T) {
	for _, policy := range []string{"store", "reject", "useLast"} {
		t.Run(policy, func(t *testing.T) {
			e := newEnv(t, func(d *Deps) { d.Tracking.InvalidFixPolicy = policy })
			dev := e.device(t, e.ta, "fix-"+policy)
			e.ingest(t, "fix-"+policy, fix(fixedNow.Add(-2*time.Minute), 10, 20, 5, nil))
			bad := fix(fixedNow.Add(-time.Minute), 30, 40, 5, nil)
			bad.Valid = false
			r := e.ingest(t, "fix-"+policy, bad)
			l := e.latest(t, e.ta, dev)
			switch policy {
			case "store":
				if r.Accepted != 1 || l.Latitude != 30 || l.Valid {
					t.Fatalf("store: %+v %+v", r, l)
				}
			case "reject":
				if r.Filtered != 1 || l.Latitude != 10 {
					t.Fatalf("reject: %+v %+v", r, l)
				}
			case "useLast":
				if r.Accepted != 1 || l.Latitude != 10 || l.Longitude != 20 || l.Attributes["invalidFix"] != "useLast" || l.Speed != 0 {
					t.Fatalf("useLast: %+v %+v", r, l)
				}
			}
		})
	}
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "outdated")
	e.ingest(t, "outdated", fix(fixedNow.Add(-time.Hour), 10, 20, 5, nil))
	od := fix(fixedNow, 0, 0, 0, map[string]any{"battery": 3.9})
	od.Outdated = true
	if r := e.ingest(t, "outdated", od); r.Accepted != 1 {
		t.Fatalf("outdated: %+v", r)
	}
	l := e.latest(t, e.ta, dev)
	if !l.FixTime.Equal(fixedNow.Add(-time.Hour)) || l.Latitude != 10 || l.Attributes["battery"] != 3.9 || !l.DeviceTime.Equal(fixedNow) {
		t.Fatalf("outdated did not reuse last fix: %+v", l)
	}
}

type recEnricher struct {
	name  string
	order int
	delay time.Duration
	err   error
	panic bool
	mu    *sync.Mutex
	calls *[]string
}

func (r recEnricher) Name() string { return r.name }
func (r recEnricher) Order() int   { return r.order }
func (r recEnricher) Enrich(ctx context.Context, _ contracts.DeviceRef, _ *contracts.Position, p *contracts.Position) error {
	r.mu.Lock()
	*r.calls = append(*r.calls, r.name)
	r.mu.Unlock()
	if r.panic {
		panic("boom")
	}
	if r.delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.delay):
			p.Attributes["late"] = true
		}
	}
	if r.err == nil {
		p.Attributes[r.name] = true
	}
	return r.err
}

func TestEnrichersOrderedBoundedNonFatal(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	mk := func(name string, order int) recEnricher {
		return recEnricher{name: name, order: order, mu: &mu, calls: &calls}
	}
	slow := mk("slow", 300)
	slow.delay = 5 * time.Second
	failing := mk("failing", 100)
	failing.err = errors.New("provider down")
	panicking := mk("panicking", 150)
	panicking.panic = true
	e := newEnv(t, func(d *Deps) {
		d.EnricherTimeout = 50 * time.Millisecond
		d.Enrichers = []contracts.PositionEnricher{mk("geo", 400), slow, failing}
	})
	e.svc.AddEnrichers(panicking, mk("computed", 200))
	dev := e.device(t, e.ta, "enrich")
	start := time.Now()
	r := e.ingest(t, "enrich", fix(fixedNow.Add(-time.Minute), 1, 1, 0, map[string]any{}))
	if time.Since(start) > 3*time.Second {
		t.Fatal("slow enricher not bounded")
	}
	if r.Accepted != 1 {
		t.Fatalf("enricher failure blocked ingestion: %+v", r)
	}
	want := []string{"failing", "panicking", "computed", "slow", "geo"}
	if len(calls) != len(want) {
		t.Fatalf("calls %v", calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("order %v want %v", calls, want)
		}
	}
	l := e.latest(t, e.ta, dev)
	if l.Attributes["geo"] != true || l.Attributes["computed"] != true || l.Attributes["late"] != nil || l.Attributes["failing"] != nil {
		t.Fatalf("attributes %v", l.Attributes)
	}
}

// TC-06-008: odometer and engine hours persisted across frames.
func TestDistanceOdometerHoursPersisted(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "odo")
	base := fixedNow.Add(-time.Hour)
	e.ingest(t, "odo", fix(base, 10, 10, 10, map[string]any{"ignition": true}))
	e.ingest(t, "odo", fix(base.Add(time.Minute), 10.01, 10, 10, map[string]any{"ignition": true}))
	e.ingest(t, "odo", fix(base.Add(2*time.Minute), 10.02, 10, 0, map[string]any{"ignition": false}))
	l := e.latest(t, e.ta, dev)
	want := Distance(10, 10, 10.01, 10) + Distance(10.01, 10, 10.02, 10)
	if math.Abs(l.TotalDistance-want) > 0.05 || l.Attributes["hours"] != 60000.0 || l.Attributes["motion"] != false {
		t.Fatalf("latest accumulators: total %v hours %v motion %v", l.TotalDistance, l.Attributes["hours"], l.Attributes["motion"])
	}
	// accumulator reset (PUT /positions/accumulators/{deviceId})
	td, hrs := 1000.0, 3600000.0
	np, err := e.svc.UpdateAccumulators(admin(e.ta), dev, Accumulators{TotalDistance: &td, Hours: &hrs})
	if err != nil || np.TotalDistance != 1000 {
		t.Fatalf("accumulators: %+v %v", np, err)
	}
	e.ingest(t, "odo", fix(base.Add(3*time.Minute), 10.03, 10, 10, map[string]any{"ignition": false}))
	l = e.latest(t, e.ta, dev)
	if math.Abs(l.TotalDistance-(1000+Distance(10.02, 10, 10.03, 10))) > 0.05 || l.Attributes["hours"] != hrs {
		t.Fatalf("after reset: %v %v", l.TotalDistance, l.Attributes["hours"])
	}
	// odometer from device when tracking.useDeviceOdometer
	e2 := newEnv(t, func(d *Deps) { d.Tracking.UseDeviceOdometer = true })
	d2 := e2.device(t, e2.ta, "devodo")
	e2.ingest(t, "devodo", fix(base, 1, 1, 0, map[string]any{"odometer": 123456.0}))
	if l := e2.latest(t, e2.ta, d2); l.TotalDistance != 123456 {
		t.Fatalf("device odometer: %v", l.TotalDistance)
	}
}

func TestLivePublishedOnlyForLatest(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "live")
	sub := e.bus.Subscribe(16, contracts.TopicPositionLive)
	defer sub.Close()
	e.ingest(t, "live", fix(fixedNow.Add(-2*time.Minute), 1, 1, 0, nil), fix(fixedNow.Add(-time.Minute), 1.1, 1, 0, nil))
	env := <-sub.C
	var pc contracts.PositionCreated
	if err := env.Decode(&pc); err != nil || !pc.Latest || pc.Position.DeviceID != dev || pc.Position.Latitude != 1.1 || pc.Position.ID == 0 {
		t.Fatalf("live: %+v %v", pc, err)
	}
	if env.TenantID != e.ta.String() {
		t.Fatal("tenant missing on live event")
	}
	e.ingest(t, "live", fix(fixedNow.Add(-90*time.Second), 1.05, 1, 0, nil)) // late
	select {
	case got := <-sub.C:
		t.Fatalf("late position published live: %s", got.Data)
	case <-time.After(100 * time.Millisecond):
	}
}

type fakeSink struct {
	mu      sync.Mutex
	results []protocol.CommandResult
	media   []*int64
	fail    bool
}

func (f *fakeSink) DeviceResult(_ context.Context, _ contracts.DeviceRef, r protocol.CommandResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = append(f.results, r)
	return errors.New("sink errors are logged only")
}

func (f *fakeSink) Ingest(_ context.Context, _ contracts.DeviceRef, _, _ string, r io.Reader, pid *int64, _ time.Time) (contracts.MediaInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return contracts.MediaInfo{}, errors.New("disk full")
	}
	_, _ = io.ReadAll(r)
	f.media = append(f.media, pid)
	return contracts.MediaInfo{ID: uuid.New()}, nil
}

func TestCommandResultsAndMediaForwarded(t *testing.T) {
	sink := &fakeSink{}
	e := newEnv(t, func(d *Deps) { d.CommandResults = sink; d.Media = sink })
	e.device(t, e.ta, "side")
	res, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "side", ReceivedAt: fixedNow, Result: &protocol.Result{
		Positions:      []protocol.Position{fix(fixedNow.Add(-time.Minute), 1, 1, 0, nil)},
		CommandResults: []protocol.CommandResult{{Result: "OK"}},
		Media:          []protocol.Media{{ContentType: "image/jpeg", Name: "a.jpg", Data: []byte{1, 2}, PositionIndex: 0}, {ContentType: "audio/amr", Data: []byte{3}, PositionIndex: -1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.results) != 1 || len(sink.media) != 2 || sink.media[0] == nil || *sink.media[0] != res.PositionIDs[0] || sink.media[1] != nil {
		t.Fatalf("side data: %+v %+v", sink.results, sink.media)
	}
	sink.fail = true
	if _, err := e.svc.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "side", Result: &protocol.Result{
		Media: []protocol.Media{{ContentType: "image/jpeg", Data: []byte{1}, PositionIndex: -1}}}}); err == nil {
		t.Fatal("media failure must not be ACKed")
	}
}

// TC-06-010: partition maintenance and retention.
func TestPartitionMaintenanceAndRetention(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "retention")
	rep, err := e.svc.MaintainPartitions(context.Background())
	if err != nil || len(rep.Ensured) != FuturePartitions+1 || rep.Ensured[0] != "positions_p202611" || rep.Ensured[2] != "positions_p202701" {
		t.Fatalf("ensure: %+v %v", rep, err)
	}
	// data in an old month creates its partition on the insert path
	old := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	if r := e.ingest(t, "retention", fix(old, 1, 1, 0, nil), fix(fixedNow.Add(-time.Hour), 2, 2, 0, nil)); r.Accepted != 2 {
		t.Fatalf("ingest: %+v", r)
	}
	parts, err := e.svc.Partitions(context.Background())
	if err != nil || parts[0].Name != "positions_p202608" || !parts[0].Start.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)) ||
		!parts[0].End.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("partitions: %+v %v", parts, err)
	}
	// enable retention of 30 days: August partition ends before the cutoff
	e.svc.d.Tracking.RetentionDays = 30
	rep, err = e.svc.MaintainPartitions(context.Background())
	if err != nil || len(rep.Dropped) != 1 || rep.Dropped[0] != "positions_p202608" {
		t.Fatalf("retention: %+v %v", rep, err)
	}
	if e.stored(t, dev) != 1 {
		t.Fatal("expired positions still present")
	}
	// October partition (partially inside the window) is kept; too-old data is refused
	if r := e.ingest(t, "retention", fix(old, 1, 1, 0, nil)); r.Filtered != 1 {
		t.Fatalf("too old accepted: %+v", r)
	}
	parts, _ = e.svc.Partitions(context.Background())
	for _, p := range parts {
		if p.Name == "positions_p202608" {
			t.Fatal("dropped partition re-created")
		}
	}
	// idempotent
	if rep, err = e.svc.MaintainPartitions(context.Background()); err != nil || len(rep.Dropped) != 0 {
		t.Fatalf("second run: %+v %v", rep, err)
	}
}

func TestUpdateAddress(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "addr")
	r := e.ingest(t, "addr", fix(fixedNow.Add(-time.Minute), 1, 1, 0, nil))
	l := e.latest(t, e.ta, dev)
	if err := e.svc.UpdateAddress(context.Background(), e.ta, r.PositionIDs[0], l.FixTime, " Main St 1 "); err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.Get(context.Background(), e.ta, r.PositionIDs[0])
	if err != nil || p.Address == nil || *p.Address != "Main St 1" {
		t.Fatalf("position address: %v %v", p.Address, err)
	}
	if l := e.latest(t, e.ta, dev); l.Address == nil || *l.Address != "Main St 1" {
		t.Fatal("latest address not updated")
	}
	// tenant B cannot update A's position
	_ = e.svc.UpdateAddress(context.Background(), e.tb, r.PositionIDs[0], l.FixTime, "evil")
	if p, _ := e.svc.Get(context.Background(), e.ta, r.PositionIDs[0]); *p.Address != "Main St 1" {
		t.Fatal("cross-tenant address update")
	}
	if _, err := e.svc.Get(context.Background(), e.tb, r.PositionIDs[0]); err == nil {
		t.Fatal("cross-tenant get")
	}
}

type fakeCalendars struct {
	mu    sync.Mutex
	calls int
	err   error
}

// active only during even hours
func (f *fakeCalendars) Active(_ context.Context, _ uuid.UUID, cal *uuid.UUID, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return cal != nil && at.Hour()%2 == 0, nil
}

// TC-06-004: filter.calendar with the device calendar.
func TestCalendarFilter(t *testing.T) {
	cals := &fakeCalendars{}
	e := newEnv(t, func(d *Deps) {
		d.Filter = config.FilterConfig{Enable: true, Calendar: true}
		d.Calendars = cals
	})
	cal := uuid.New()
	u, n := "cal-dev", "cal-dev"
	dev, err := e.dev.Create(admin(e.ta), devices.DeviceInput{UniqueID: devices.Optional[string]{Set: true, Value: &u},
		Name: devices.Optional[string]{Set: true, Value: &n}, CalendarID: devices.Optional[uuid.UUID]{Set: true, Value: &cal}})
	if err != nil {
		t.Fatal(err)
	}
	even := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	r := e.ingest(t, "cal-dev", fix(even, 1, 1, 0, nil), fix(even.Add(time.Hour), 1.1, 1, 0, nil))
	if r.Accepted != 1 || r.Filtered != 1 || e.stored(t, dev.ID) != 1 {
		t.Fatalf("calendar filter: %+v", r)
	}
	// device without calendar is never filtered
	e.device(t, e.ta, "nocal")
	if r := e.ingest(t, "nocal", fix(even.Add(time.Hour), 1, 1, 0, nil)); r.Accepted != 1 {
		t.Fatalf("no calendar: %+v", r)
	}
	// evaluator failure keeps the position
	cals.mu.Lock()
	cals.err = errors.New("calendar store down")
	cals.mu.Unlock()
	if r := e.ingest(t, "cal-dev", fix(even.Add(3*time.Hour), 1.2, 1, 0, nil)); r.Accepted != 1 {
		t.Fatalf("evaluator failure: %+v", r)
	}
}

func TestHemisphereAndCoordinatesInPipeline(t *testing.T) {
	e := newEnv(t, func(d *Deps) {
		d.Location = config.LocationConfig{LatitudeHemisphere: "S", LongitudeHemisphere: "W"}
		d.Coordinates = config.CoordinatesConfig{Filter: true, MinError: 50}
	})
	dev := e.device(t, e.ta, "hemi")
	e.ingest(t, "hemi", fix(fixedNow.Add(-2*time.Minute), 33.9, 18.4, 0, nil))
	e.ingest(t, "hemi", fix(fixedNow.Add(-time.Minute), 33.9001, 18.4, 0, nil)) // 11 m jitter
	l := e.latest(t, e.ta, dev)
	if l.Latitude != -33.9 || l.Longitude != -18.4 || l.Distance != 0 {
		t.Fatalf("hemisphere/coordinates: %+v", l)
	}
}
