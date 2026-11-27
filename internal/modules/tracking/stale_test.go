package tracking

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
)

// TC-07-008: an offline device or an outdated fix is never reported as
// moving/idle; the last known speed and position are kept.
func TestStalePositionsAreNotMoving(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	e := newWSEnv(t, func(d *Deps) {
		d.Now = func() time.Time { return now }
		d.Tracking.OfflineTimeout = config.Duration{Duration: 10 * time.Minute}
	})
	ta := e.ta
	dev := e.dir.add(ta, "truck")
	info := e.dir.devs[dev]
	pos := func(age time.Duration, speed float64) *contracts.Position {
		return &contracts.Position{ID: 1, TenantID: ta, DeviceID: dev, FixTime: now.Add(-age), ServerTime: now.Add(-age), Speed: speed,
			Attributes: map[string]any{"ignition": true}}
	}
	for _, tc := range []struct {
		name   string
		status string
		p      *contracts.Position
		stale  bool
		motion string
	}{
		{"fresh online moving", contracts.StatusOnline, pos(time.Minute, 20), false, MotionMoving},
		{"fresh unknown idle", contracts.StatusUnknown, pos(time.Minute, 0), false, MotionIdle},
		{"offline at speed", contracts.StatusOffline, pos(time.Minute, 20), true, MotionUnknown},
		{"online but fix older than offlineTimeout", contracts.StatusOnline, pos(3*time.Hour, 20), true, MotionUnknown},
		{"exactly at the limit is current", contracts.StatusOnline, pos(10*time.Minute, 20), false, MotionMoving},
		{"no position", contracts.StatusOffline, nil, false, MotionUnknown},
	} {
		info.Status = tc.status
		td := e.s.tracked(info, tc.p, false)
		if td.Stale != tc.stale || td.Motion != tc.motion {
			t.Fatalf("%s: stale=%v motion=%s, want %v %s", tc.name, td.Stale, td.Motion, tc.stale, tc.motion)
		}
		if tc.p != nil && (td.Speed == nil || *td.Speed != tc.p.Speed) {
			t.Fatalf("%s: last known speed must be kept: %+v", tc.name, td.Speed)
		}
	}
	if !IsStale(contracts.StatusOffline, now, now, time.Hour) || IsStale(contracts.StatusOffline, time.Time{}, now, time.Hour) {
		t.Fatal("IsStale: offline with fix is stale, without fix is not")
	}

	// live stream: a device going offline loses its motion; back online with a
	// fresh fix it moves again (motion of the last fix is kept internally)
	admin := e.users["admin"]
	c := &wsClient{s: e.s, p: admin, all: true, devices: map[uuid.UUID]*TrackedDevice{}, unknown: map[uuid.UUID]bool{}, queue: newPending()}
	info.Status = contracts.StatusOnline
	td := e.s.tracked(info, nil, false)
	c.devices[dev] = &td
	env := func(topic string, v any) eventbus.Envelope {
		x, _ := eventbus.New(topic, 1, ta, now, v)
		return x
	}
	ctx := context.Background()
	_ = c.handle(ctx, env(contracts.TopicPositionLive, livePos(ta, dev, now.Add(-time.Minute), 20)))
	if d := c.queue.devices[dev]; d.Motion != MotionMoving || d.Stale {
		t.Fatalf("fresh position: %+v", d)
	}
	_ = c.handle(ctx, env(contracts.TopicDeviceStatus, contracts.DeviceStatusChanged{DeviceID: dev, Status: contracts.StatusOffline, At: now}))
	if d := c.queue.devices[dev]; d.Motion != MotionUnknown || !d.Stale || d.Speed == nil || *d.Speed != 20 {
		t.Fatalf("offline: %+v", d)
	}
	_ = c.handle(ctx, env(contracts.TopicDeviceStatus, contracts.DeviceStatusChanged{DeviceID: dev, Status: contracts.StatusOnline, At: now}))
	if d := c.queue.devices[dev]; d.Motion != MotionMoving || d.Stale {
		t.Fatalf("online again with a current fix: %+v", d)
	}
	// device edits keep the live state and re-derive staleness from the
	// directory's connection status
	e.dir.mu.Lock()
	stored := e.dir.devs[dev]
	stored.Status = contracts.StatusOffline
	e.dir.devs[dev] = stored
	e.dir.mu.Unlock()
	_ = c.handle(ctx, env(contracts.TopicDeviceChanged, contracts.DeviceChanged{DeviceID: dev, Op: "update"}))
	if d := c.queue.devices[dev]; d.FixTime == nil || d.Motion != MotionUnknown || !d.Stale {
		t.Fatalf("device change while offline: %+v", d)
	}

	// the snapshot tells clients the limit so they can age positions themselves
	snap, _, err := e.s.buildSnapshot(ctxFor(admin), admin)
	if err != nil || snap.StaleAfter != 600 {
		t.Fatalf("snapshot staleAfter: %d %v", snap.StaleAfter, err)
	}
	if got := NewService(Deps{}).StaleAfter(); got != DefaultStaleAfter {
		t.Fatalf("default stale limit: %v", got)
	}
}

// TC-07-006: map.layers is a list of basemap ids (schema type stringList):
// it narrows and orders the catalogue, the first id is the default; unknown
// ids are ignored and an all-unknown list keeps the full catalogue.
// map.clustering (bool) overrides config map.clustering.
func TestMapConfigOfferedLayersAndClustering(t *testing.T) {
	admin := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleAdmin}
	get := func(m config.MapConfig, settings map[string]any) MapConfig {
		t.Helper()
		var st contracts.Settings
		if settings != nil {
			st = fakeSettings{m: settings}
		}
		c, err := NewService(Deps{Map: m, Settings: st}).GetMapConfig(ctxFor(admin))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	ids := func(c MapConfig) (out []string, def string) {
		for _, l := range c.Layers {
			out = append(out, l.ID)
			if l.Default {
				def = l.ID
			}
		}
		return out, def
	}
	cat := config.Default().Map
	if got, def := ids(get(cat, map[string]any{"map.layers": []string{" vivid ", "osm", "nope", "osm"}, "map.clustering": false})); len(got) != 2 ||
		got[0] != "vivid" || got[1] != "osm" || def != "vivid" {
		t.Fatalf("offered layers: %v default %s", got, def)
	}
	c := get(cat, map[string]any{"map.clustering": false})
	if c.Clustering.Enabled {
		t.Fatal("map.clustering=false must disable clustering")
	}
	if got, def := ids(c); len(got) != len(config.DefaultBasemaps()) || def != "osm" {
		t.Fatalf("no map.layers → whole catalogue: %v %s", got, def)
	}
	if got, _ := ids(get(cat, map[string]any{"map.layers": []string{"nope"}})); len(got) != len(config.DefaultBasemaps()) {
		t.Fatalf("all-unknown ids keep the catalogue: %v", got)
	}
	// legacy object values (old parser format) are rejected by the schema;
	// an undecodable value must not break the map
	if got, _ := ids(get(cat, map[string]any{"map.layers": []map[string]any{{"id": "x"}}})); len(got) != len(config.DefaultBasemaps()) {
		t.Fatalf("undecodable map.layers: %v", got)
	}
	if !get(cat, nil).Clustering.Enabled {
		t.Fatal("clustering on by default")
	}
	off := cat
	off.Clustering = false
	if get(off, nil).Clustering.Enabled {
		t.Fatal("config map.clustering=false")
	}

	// fully offline: no catalogue, local tile server only
	local := cat
	local.Basemaps = []config.Basemap{}
	local.TileURL = "http://tiles.lan/{z}/{x}/{y}.png"
	got, def := ids(get(local, nil))
	if len(got) != 1 || got[0] != "tiles" || def != "tiles" {
		t.Fatalf("offline layers: %v %s", got, def)
	}
	if l := get(local, nil).Layers[0]; l.URL != local.TileURL {
		t.Fatalf("offline tile URL: %+v", l)
	}
	// "tiles"/"style" ids address map.tileUrl/map.styleUrl in map.layers
	withStyle := local
	withStyle.StyleURL = "http://tiles.lan/style.json"
	if got, def := ids(get(withStyle, map[string]any{"map.layers": []string{"tiles", "style"}})); len(got) != 2 || def != "tiles" {
		t.Fatalf("tiles/style ids: %v %s", got, def)
	}
}
