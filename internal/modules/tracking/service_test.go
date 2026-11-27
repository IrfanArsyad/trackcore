package tracking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/modules/devices"
	"trackcore/internal/modules/positions"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

// linkAccess is an in-memory auth.Access (pattern from devices tests).
type linkAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func (f *linkAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}
func (f *linkAccess) Visible(_ context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}
func (f *linkAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	ids, all, _ := f.Visible(ctx, p, t)
	if all {
		return nil
	}
	for _, x := range ids {
		if x == id {
			return nil
		}
	}
	return httpx.ErrNotFound
}
func (f *linkAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *linkAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *linkAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

type fakeSettings struct{ m map[string]any }

func (f fakeSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	v, ok := f.m[key]
	if !ok {
		return false, nil
	}
	b, _ := json.Marshal(v)
	return true, json.Unmarshal(b, dst)
}
func (f fakeSettings) All(context.Context) (map[string]any, error) { return f.m, nil }

type dbEnv struct {
	s      *Service
	mod    *Module
	acc    *linkAccess
	ta, tb uuid.UUID
	d1, d2 uuid.UUID
	d3     uuid.UUID
}

func ctxFor(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }

func newDBEnv(t *testing.T) *dbEnv {
	db := pgtest.New(t)
	acc := &linkAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}}
	dev := devices.NewService(devices.Deps{DB: db.DB, Access: acc})
	pos := positions.NewService(positions.Deps{DB: db.DB, Devices: dev.Directory(), DeviceAccess: dev,
		Tracking: config.TrackingConfig{InvalidFixPolicy: "store"}, MotionSpeedThreshold: 0.5})
	e := &dbEnv{acc: acc, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
	mk := func(tenant uuid.UUID, uid string) uuid.UUID {
		p := pgtest.Admin(tenant)
		p.DeviceLimit = -1
		u := uid
		d, err := dev.Create(ctxFor(p), devices.DeviceInput{UniqueID: devices.Optional[string]{Set: true, Value: &u},
			Name: devices.Optional[string]{Set: true, Value: &u}})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	e.d1, e.d2, e.d3 = mk(e.ta, "trk-1"), mk(e.ta, "trk-2"), mk(e.tb, "trk-3")
	now := time.Now().UTC().Add(-time.Minute)
	for _, uid := range []string{"trk-1", "trk-3"} {
		if _, err := pos.Ingest(context.Background(), contracts.IngestBatch{UniqueID: uid, Protocol: "test", ReceivedAt: now,
			Result: &protocol.Result{Positions: []protocol.Position{{FixTime: now, Valid: true, Latitude: 10, Longitude: 20,
				Speed: 0, Course: 270, Attributes: map[string]any{"ignition": true, "batteryLevel": 80.0}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	e.mod = New(Deps{DB: db.DB, DeviceAccess: dev, Devices: dev.Directory(), Positions: pos, MotionSpeedThreshold: 0.5,
		Map: config.Default().Map, Settings: fakeSettings{m: map[string]any{"map.defaultZoom": 5, "map.defaultLatitude": 999,
			"map.layers": []string{}}}})
	e.s = e.mod.Service
	return e
}

// TC-07-001 / TC-07-007 / TC-07-008
func TestSnapshotVisibilityAndLiveFields(t *testing.T) {
	e := newDBEnv(t)
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjDevice, e.d1)
	snap, err := e.s.GetSnapshot(ctxFor(op), SnapshotFilter{})
	if err != nil || len(snap.Devices) != 1 || snap.Devices[0].ID != e.d1 || len(snap.Positions) != 1 {
		t.Fatalf("operator snapshot: %+v %v", snap, err)
	}
	d := snap.Devices[0]
	if d.Connection != contracts.StatusUnknown || d.Motion != MotionIdle || d.Course == nil || *d.Course != 270 ||
		d.Sensors["batteryLevel"] != 80.0 || d.LastUpdate == nil || d.FixTime == nil {
		t.Fatalf("device entry: %+v", d)
	}
	snapA, _ := e.s.GetSnapshot(ctxFor(pgtest.Admin(e.ta)), SnapshotFilter{})
	if len(snapA.Devices) != 2 || len(snapA.Positions) != 1 {
		t.Fatalf("admin A: %d devices %d positions", len(snapA.Devices), len(snapA.Positions))
	}
	for _, x := range snapA.Devices {
		if x.ID == e.d2 && x.Motion != MotionUnknown {
			t.Fatalf("device without position: %+v", x)
		}
	}
	// search, status/motion filters and sorting (TC-07-004)
	adminCtx := ctxFor(pgtest.Admin(e.ta))
	if f, _ := e.s.GetSnapshot(adminCtx, SnapshotFilter{Query: "TRK-2"}); len(f.Devices) != 1 || f.Devices[0].ID != e.d2 || len(f.Positions) != 0 {
		t.Fatalf("search: %+v", f.Devices)
	}
	if f, _ := e.s.GetSnapshot(adminCtx, SnapshotFilter{Motion: MotionIdle}); len(f.Devices) != 1 || f.Devices[0].ID != e.d1 || len(f.Positions) != 1 {
		t.Fatalf("motion filter: %+v", f.Devices)
	}
	if f, _ := e.s.GetSnapshot(adminCtx, SnapshotFilter{Connection: contracts.StatusOnline}); len(f.Devices) != 0 {
		t.Fatalf("status filter: %+v", f.Devices)
	}
	if f, _ := e.s.GetSnapshot(adminCtx, SnapshotFilter{Sort: "lastUpdate"}); f.Devices[0].ID != e.d1 {
		t.Fatalf("lastUpdate sort: %+v", f.Devices)
	}
	if _, err := e.s.GetSnapshot(adminCtx, SnapshotFilter{Sort: "bogus"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid sort: %v", err)
	}
	snapB, _ := e.s.GetSnapshot(ctxFor(pgtest.Admin(e.tb)), SnapshotFilter{})
	if len(snapB.Devices) != 1 || snapB.Devices[0].ID != e.d3 || snapB.Positions[0].DeviceID != e.d3 {
		t.Fatalf("tenant B: %+v", snapB)
	}
	if _, err := e.s.GetSnapshot(context.Background(), SnapshotFilter{}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
}

// TC-07-004
func TestFavorites(t *testing.T) {
	e := newDBEnv(t)
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer, Readonly: true}
	e.acc.link(op.UserID, auth.ObjDevice, e.d1)
	ctx := ctxFor(op)
	if f, err := e.s.SetFavorites(ctx, Favorites{DeviceIDs: []uuid.UUID{e.d1, e.d1}}); err != nil || len(f.DeviceIDs) != 1 {
		t.Fatalf("set (viewer allowed, deduplicated): %+v %v", f, err)
	}
	if _, err := e.s.SetFavorites(ctx, Favorites{DeviceIDs: []uuid.UUID{e.d2}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	if _, err := e.s.SetFavorites(ctxFor(pgtest.Admin(e.ta)), Favorites{DeviceIDs: []uuid.UUID{e.d3}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device: %v", err)
	}
	if _, err := e.s.SetFavorites(ctx, Favorites{DeviceIDs: make([]uuid.UUID, MaxFavorites+1)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("limit: %v", err)
	}
	if _, err := e.s.SetFavorites(context.Background(), Favorites{}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	f, err := e.s.GetFavorites(ctx)
	if err != nil || len(f.DeviceIDs) != 1 || f.DeviceIDs[0] != e.d1 {
		t.Fatalf("get: %+v %v", f, err)
	}
	snap, _ := e.s.GetSnapshot(ctx, SnapshotFilter{})
	if !snap.Devices[0].Favorite {
		t.Fatal("snapshot favorite flag")
	}
	// favorites are per user
	other := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(other.UserID, auth.ObjDevice, e.d1)
	if f, _ := e.s.GetFavorites(ctxFor(other)); len(f.DeviceIDs) != 0 {
		t.Fatal("favorites leaked to another user")
	}
	if f, err := e.s.SetFavorites(ctx, Favorites{DeviceIDs: []uuid.UUID{}}); err != nil || len(f.DeviceIDs) != 0 {
		t.Fatalf("clear: %v", err)
	}
	if f, _ := e.s.GetFavorites(ctx); len(f.DeviceIDs) != 0 {
		t.Fatal("not cleared")
	}
}

// TC-07-006
func TestMapConfig(t *testing.T) {
	e := newDBEnv(t)
	ctx := ctxFor(pgtest.Admin(e.ta))
	c, err := e.s.GetMapConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.Defaults.Zoom != 5 || c.Defaults.Latitude != config.Default().Map.DefaultLatitude {
		t.Fatalf("defaults (invalid latitude setting must be ignored): %+v", c.Defaults)
	}
	// built-in basemap catalogue (the configured tileUrl is the "osm" entry,
	// so no duplicate "tiles" layer); empty map.layers offers all of it
	byID := map[string]MapLayer{}
	for _, l := range c.Layers {
		byID[l.ID] = l
	}
	if _, dup := byID["tiles"]; dup {
		t.Fatalf("tileUrl duplicated as a separate layer: %+v", c.Layers)
	}
	osm, vivid := byID["osm"], byID["vivid"]
	if !osm.Default || !osm.Basemap || vivid.Type != "vector" || vivid.URL != "/map-styles/vivid.json" || vivid.Preview == "" ||
		!byID["dark"].Dark || len(c.Layers) != len(config.DefaultBasemaps()) {
		t.Fatalf("layers: %+v", c.Layers)
	}
	defaults := 0
	for _, l := range c.Layers {
		if l.Default {
			defaults++
		}
	}
	if defaults != 1 {
		t.Fatalf("exactly one default base layer expected, got %d", defaults)
	}
	if !strings.Contains(c.Attribution, "OpenStreetMap") || !c.Clustering.Enabled {
		t.Fatalf("attribution/clustering: %+v", c)
	}
	if _, err := e.s.GetMapConfig(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatal("anonymous map config")
	}
}

func TestTrackingRoutes(t *testing.T) {
	e := newDBEnv(t)
	p := pgtest.Admin(e.ta)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("X-Anon") == "" {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	e.mod.Routes(r)
	do := func(method, target, body string, anon bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if anon {
			req.Header.Set("X-Anon", "1")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct {
		m, path, body string
		anon          bool
		code          int
	}{
		{"GET", "/tracking/snapshot", "", false, 200},
		{"GET", "/tracking/snapshot", "", true, 401},
		{"GET", "/tracking/snapshot?q=trk&status=unknown&sort=status&favorites=false", "", false, 200},
		{"GET", "/tracking/snapshot?motion=flying", "", false, 422},
		{"GET", "/tracking/map-config", "", false, 200},
		{"GET", "/tracking/favorites", "", false, 200},
		{"PUT", "/tracking/favorites", `{"deviceIds":["` + e.d1.String() + `"]}`, false, 200},
		{"PUT", "/tracking/favorites", `{"deviceIds":["nope"]}`, false, 400},
		{"PUT", "/tracking/favorites", `{"ids":[]}`, false, 422},
		{"PUT", "/tracking/favorites", `{"deviceIds":["` + e.d3.String() + `"]}`, false, 404},
	} {
		if w := do(tc.m, tc.path, tc.body, tc.anon); w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.m, tc.path, w.Code, w.Body)
		}
	}
	w := do("GET", "/tracking/snapshot", "", false)
	var snap Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil || len(snap.Devices) != 2 || snap.ServerTime.IsZero() {
		t.Fatalf("snapshot body: %v %s", err, w.Body)
	}
	var raw map[string][]map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	for _, d := range raw["devices"] {
		for _, k := range []string{"id", "name", "status", "connection", "motion", "favorite", "sensors"} {
			if _, ok := d[k]; !ok {
				t.Fatalf("device entry lacks %q: %v", k, d)
			}
		}
	}
}

type fakeOverlays struct {
	byTenant map[uuid.UUID][]Overlay
	err      error
}

func (f fakeOverlays) Overlays(_ context.Context, tenant uuid.UUID) ([]Overlay, error) {
	return f.byTenant[tenant], f.err
}

// TC-07-006: tenant overlay layers (poi module) merged into map-config.
func TestMapConfigOverlays(t *testing.T) {
	e := newDBEnv(t)
	e.s.d.Overlays = fakeOverlays{byTenant: map[uuid.UUID][]Overlay{e.ta: {
		{ID: "wms1", Name: "Parcels", URLTemplate: "https://wms.example/service?layers=p", Type: "wms", Opacity: 0.5, Position: 2},
		{ID: "x1", Name: "Traffic", URLTemplate: "https://t.example/{z}/{x}/{y}.png", Type: "xyz", MinZoom: 5, MaxZoom: 18, Position: 1, Attribution: "© T"},
		{ID: "bad", Name: "Bad", URLTemplate: "javascript:alert(1)", Type: "xyz"},
		{ID: "bad2", Name: "Bad", URLTemplate: "https://x.example", Type: "vector"},
	}}}
	c, err := e.s.GetMapConfig(ctxFor(pgtest.Admin(e.ta)))
	if err != nil {
		t.Fatal(err)
	}
	var ov []MapLayer
	for _, l := range c.Layers {
		if l.Overlay {
			ov = append(ov, l)
		}
	}
	if len(ov) != 2 || ov[0].ID != "overlay:x1" || ov[0].Source != "xyz" || ov[0].MinZoom != 5 || ov[0].Attribution != "© T" ||
		ov[1].ID != "overlay:wms1" || ov[1].Source != "wms" || ov[1].Opacity == nil || *ov[1].Opacity != 0.5 || ov[1].Default {
		t.Fatalf("overlays: %+v", ov)
	}
	if !c.Layers[0].Default || c.Layers[0].Overlay {
		t.Fatal("default base layer must stay a base layer")
	}
	cb, _ := e.s.GetMapConfig(ctxFor(pgtest.Admin(e.tb)))
	for _, l := range cb.Layers {
		if l.Overlay {
			t.Fatal("overlay of another tenant leaked")
		}
	}
	e.s.d.Overlays = fakeOverlays{err: errors.New("poi down")}
	if c, err := e.s.GetMapConfig(ctxFor(pgtest.Admin(e.ta))); err != nil || len(c.Layers) == 0 {
		t.Fatalf("overlay failure must not break map-config: %v", err)
	}
}
