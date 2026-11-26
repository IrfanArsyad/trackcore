package history

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"math"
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

var base = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)

// ---------------------------------------------------------------- unit

// TC-08-006
func TestSimplifyPreservesAnchorsAndTolerance(t *testing.T) {
	// a straight line with tiny jitter and one real corner
	var pts []Point
	for i := 0; i < 100; i++ {
		lat := 10 + float64(i)*0.0001
		lon := 20.0
		if i%2 == 1 {
			lon += 0.00000002 // ~2 mm jitter
		}
		if i >= 50 {
			lon = 20 + float64(i-50)*0.0001 // corner at 50
			lat = 10 + 49*0.0001
		}
		pts = append(pts, Point{Lat: lat, Lon: lon, T: base.Add(time.Duration(i) * time.Second)})
	}
	keep := map[int]bool{17: true, 63: true} // stop + event points on straight parts
	kept := simplify(pts, 5, keep)
	has := map[int]bool{}
	for _, i := range kept {
		has[i] = true
	}
	for _, i := range []int{0, 99, 17, 63} {
		if !has[i] {
			t.Fatalf("anchor %d dropped: %v", i, kept)
		}
	}
	if !has[49] && !has[50] {
		t.Fatalf("corner dropped: %v", kept)
	}
	if len(kept) > 10 {
		t.Fatalf("not simplified: %d points", len(kept))
	}
	// every dropped point lies within tolerance of the simplified polyline
	for i := range pts {
		if has[i] {
			continue
		}
		a, b := 0, 0
		for _, k := range kept {
			if k < i {
				a = k
			} else {
				b = k
				break
			}
		}
		if d := haversineToSegment(pts[i], pts[a], pts[b]); d > 5.01 {
			t.Fatalf("point %d deviates %.2f m", i, d)
		}
	}
	if got := simplify(pts[:2], 5, nil); len(got) != 2 {
		t.Fatal("two points must stay")
	}
	if got := simplify(pts, 0, nil); len(got) != 100 {
		t.Fatal("zero tolerance must keep everything")
	}
}

func haversineToSegment(p, a, b Point) float64 {
	kx := math.Cos(p.Lat*math.Pi/180) * earthRadius * math.Pi / 180
	ky := earthRadius * math.Pi / 180
	return segDist(p.Lon*kx, p.Lat*ky, a.Lon*kx, a.Lat*ky, b.Lon*kx, b.Lat*ky)
}

// TC-08-002
func TestSpeedBandsAndSegments(t *testing.T) {
	bands := buildBands(DefaultBands)
	if len(bands) != 4 || bands[0].Label != "0-20" || bands[3].Label != "90+" || bands[3].MaxKmh != nil {
		t.Fatalf("bands: %+v", bands)
	}
	kmh := func(v float64) float64 { return v / 3.6 }
	for v, want := range map[float64]int{0: 0, 19.9: 0, 20: 1, 59: 1, 60: 2, 89.9: 2, 90: 3, 200: 3} {
		if got := bandOf(kmh(v), DefaultBands); got != want {
			t.Fatalf("band of %v km/h: %d want %d", v, got, want)
		}
	}
	pts := []Point{{Speed: kmh(10)}, {Speed: kmh(10)}, {Speed: kmh(10)}, {Speed: kmh(70)}, {Speed: kmh(70)}, {Speed: kmh(100)}, {Speed: kmh(100)}}
	segs := segments(pts, DefaultBands, bands)
	if len(segs) != 4 || segs[0] != (Segment{0, 2, "0-20", 0}) || segs[1] != (Segment{2, 3, "20-60", 1}) ||
		segs[2] != (Segment{3, 5, "60-90", 2}) || segs[3] != (Segment{5, 6, "90+", 3}) {
		t.Fatalf("segments: %+v", segs)
	}
	for i := 1; i < len(segs); i++ {
		if segs[i].FromIndex != segs[i-1].ToIndex {
			t.Fatal("segments not contiguous")
		}
	}
	if err := ValidateBands([]float64{30, 10}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatal("descending bands accepted")
	}
	if err := ValidateBands([]float64{-1}); err == nil {
		t.Fatal("negative band accepted")
	}
}

// TC-08-004 / TC-08-003
func TestDetectStopsAndSeek(t *testing.T) {
	var ps []contracts.Position
	add := func(min int, speed float64) {
		ps = append(ps, contracts.Position{ID: int64(len(ps) + 1), FixTime: base.Add(time.Duration(min) * time.Minute), Speed: speed, Latitude: 1, Longitude: float64(min)})
	}
	add(0, 10)
	add(1, 0) // stop start
	add(4, 0)
	add(8, 0)
	add(9, 10) // moving again → 8 min stop
	add(10, 0) // short stop (2 min)
	add(12, 5)
	stops := detectStops(ps, 0.5, 5*time.Minute)
	if len(stops) != 1 || stops[0].PositionID != 2 || stops[0].Duration != 480 || stops[0].PointIndex != 1 || stops[0].Source != "detected" {
		t.Fatalf("stops: %+v", stops)
	}
	pts := []Point{{T: base}, {T: base.Add(time.Minute)}, {T: base.Add(2 * time.Minute)}}
	if seekIndex(pts, base.Add(90*time.Second)) != 1 || seekIndex(pts, base.Add(-time.Second)) != -1 || seekIndex(pts, base.Add(time.Hour)) != 2 {
		t.Fatal("seek index")
	}
	if nearestIndex(pts, base.Add(100*time.Second)) != 2 || nearestIndex(pts, base.Add(20*time.Second)) != 0 {
		t.Fatal("nearest index")
	}
}

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{"=SUM(A1)": "'=SUM(A1)", "+1": "'+1", "-cmd": "'-cmd", "@x": "'@x", "\tx": "'\tx", "Main St": "Main St", "": ""} {
		if got := csvSafe(in); got != want {
			t.Fatalf("%q → %q", in, got)
		}
	}
}

// ---------------------------------------------------------------- service with fakes

type fakeAccess struct {
	vis map[uuid.UUID][]uuid.UUID
}

func (f fakeAccess) VisibleDevices(_ context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	return f.vis[p.UserID], false, nil
}
func (f fakeAccess) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	ids, all, _ := f.VisibleDevices(ctx, p)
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
func (f fakeAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}

type fakeDir struct {
	contracts.DeviceDirectory
	devs map[uuid.UUID]contracts.DeviceInfo
}

func (f fakeDir) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d, ok := f.devs[id]
	if !ok || d.TenantID != tenant {
		return d, httpx.NotFound("device")
	}
	return d, nil
}

type fakePositions struct {
	contracts.PositionReader
	ps []contracts.Position // sorted by fix time, id
}

func (f *fakePositions) Range(_ context.Context, tenant, dev uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	var out []contracts.Position
	for _, p := range f.ps {
		if p.TenantID != tenant || p.DeviceID != dev || p.FixTime.Before(from) || !p.FixTime.Before(to) {
			continue
		}
		if after != nil && (p.FixTime.Before(after.FixTime) || (p.FixTime.Equal(after.FixTime) && p.ID <= after.ID)) {
			continue
		}
		out = append(out, p)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

type fakeTrips struct{ stops []contracts.Stop }

func (f fakeTrips) Trips(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]contracts.Trip, error) {
	return nil, nil
}
func (f fakeTrips) Stops(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]contracts.Stop, error) {
	return f.stops, nil
}

type fakeEvents struct {
	contracts.EventReader
	evs []contracts.Event
}

func (f fakeEvents) Range(_ context.Context, _ uuid.UUID, _ []uuid.UUID, _ []string, _, _ time.Time, _, _ int) ([]contracts.Event, error) {
	return f.evs, nil
}

type fakeMatcher struct {
	mu   sync.Mutex
	fail bool
}

func (m *fakeMatcher) Provenance() string { return "osrm" }
func (m *fakeMatcher) MatchPositions(_ context.Context, ps []contracts.Position) ([]contracts.Position, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return nil, errors.New("osrm down")
	}
	out := make([]contracts.Position, len(ps))
	for i, p := range ps {
		p.Attributes = map[string]any{"matched": "osrm", "rawLatitude": p.Latitude}
		p.Latitude += 0.00001
		out[i] = p
	}
	return out, nil
}

type fx struct {
	s       *Service
	tenant  uuid.UUID
	dev     uuid.UUID
	other   uuid.UUID
	op      *auth.Principal
	matcher *fakeMatcher
}

func newFx(t *testing.T, withTrips bool) *fx {
	tenant, tenantB := uuid.New(), uuid.New()
	dev, other := uuid.New(), uuid.New()
	op := &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleOperator}
	fp := &fakePositions{}
	// 60 points, 1/min: 0-19 driving 50 km/h, 20-39 stopped, 40-59 driving 100 km/h
	for i := 0; i < 60; i++ {
		speed := 50 / 3.6
		if i >= 20 && i < 40 {
			speed = 0
		} else if i >= 40 {
			speed = 100 / 3.6
		}
		lat := 10 + float64(i)*0.001
		if i >= 20 && i < 40 {
			lat = 10 + 19*0.001
		}
		fp.ps = append(fp.ps, contracts.Position{ID: int64(i + 1), TenantID: tenant, DeviceID: dev, FixTime: base.Add(time.Duration(i) * time.Minute),
			Latitude: lat, Longitude: 20, Speed: speed, Attributes: map[string]any{}})
	}
	fp.ps = append(fp.ps, contracts.Position{ID: 999, TenantID: tenantB, DeviceID: other, FixTime: base, Latitude: 1, Longitude: 1})
	pid := int64(45)
	d := Deps{DeviceAccess: fakeAccess{vis: map[uuid.UUID][]uuid.UUID{op.UserID: {dev}}},
		Devices: fakeDir{devs: map[uuid.UUID]contracts.DeviceInfo{dev: {ID: dev, TenantID: tenant, Name: "=Truck", UniqueID: "u/1"},
			other: {ID: other, TenantID: tenantB, Name: "B"}}},
		Positions:   fp,
		Events:      fakeEvents{evs: []contracts.Event{{ID: uuid.New(), DeviceID: dev, Type: "overspeed", EventTime: base.Add(44 * time.Minute), PositionID: &pid}}},
		Tracking:    config.TrackingConfig{MaxPageSize: 1000, MaxQueryRange: config.Duration{Duration: 48 * time.Hour}},
		TripsConfig: config.TripsConfig{SpeedThreshold: 0.5, MinimalParkingDuration: config.Duration{Duration: 5 * time.Minute}},
	}
	m := &fakeMatcher{}
	d.Matcher = m
	if withTrips {
		d.Trips = fakeTrips{stops: []contracts.Stop{{PositionID: 25, StartTime: base.Add(24 * time.Minute), EndTime: base.Add(39 * time.Minute),
			Duration: 900, Latitude: 10.019, Longitude: 20}}}
	}
	return &fx{s: NewService(d), tenant: tenant, dev: dev, other: other, op: op, matcher: m}
}

func (f *fx) ctx() context.Context { return auth.WithPrincipal(context.Background(), f.op) }

// TC-08-001 / 002 / 003 / 004 / 006
func TestRouteMarkersSimplificationTimeline(t *testing.T) {
	f := newFx(t, false)
	seek := base.Add(30*time.Minute + 30*time.Second)
	r, err := f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(2 * time.Hour), Seek: &seek})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Points) != 60 || r.Stats.Points != 60 || r.NextCursor != "" || r.Stats.Partial {
		t.Fatalf("points: %d next %q", len(r.Points), r.NextCursor)
	}
	if len(r.Stops) != 1 || r.Stops[0].PointIndex != 20 || !r.Points[20].Stop || r.Stops[0].Source != "detected" {
		t.Fatalf("detected stop: %+v", r.Stops)
	}
	if len(r.Events) != 1 || r.Events[0].PointIndex != 44 || r.Points[44].Event != "overspeed" || r.Events[0].Latitude == nil {
		t.Fatalf("event marker: %+v", r.Events)
	}
	if *r.Timeline.SeekIndex != 30 || r.Timeline.Duration != 59*60 {
		t.Fatalf("timeline: %+v", r.Timeline)
	}
	bandsSeen := map[string]bool{}
	for _, s := range r.Segments {
		bandsSeen[s.SpeedBand] = true
	}
	if !bandsSeen["20-60"] || !bandsSeen["0-20"] || !bandsSeen["90+"] {
		t.Fatalf("segments: %+v", r.Segments)
	}
	if r.Stats.MaxSpeed < 27.7 || r.Stats.Distance < 5000 || r.Stats.Duration != 3540 {
		t.Fatalf("stats: %+v", r.Stats)
	}

	// simplification keeps first/last, stop and event points
	rs, err := f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(2 * time.Hour), Simplify: true, Tolerance: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !rs.Simplified || len(rs.Points) >= 60 || rs.Stats.SimplifiedPoints != len(rs.Points) || rs.Stats.Points != 60 {
		t.Fatalf("simplified: %d", len(rs.Points))
	}
	if rs.Points[0].ID != 1 || rs.Points[len(rs.Points)-1].ID != 60 {
		t.Fatal("first/last not preserved")
	}
	if p := rs.Points[rs.Stops[0].PointIndex]; p.ID != 21 || !p.Stop {
		t.Fatalf("stop point not preserved/remapped: %+v", p)
	}
	if p := rs.Points[rs.Events[0].PointIndex]; p.ID != 45 || p.Event != "overspeed" {
		t.Fatalf("event point not preserved/remapped: %+v", p)
	}
	// custom bands
	rb, _ := f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(2 * time.Hour), Bands: []float64{75}})
	if len(rb.Bands) != 2 || rb.Bands[1].Label != "75+" {
		t.Fatalf("custom bands: %+v", rb.Bands)
	}
}

func TestRoutePaginationAndTripStops(t *testing.T) {
	f := newFx(t, true)
	var ids []int64
	var cursor *contracts.Cursor
	pages := 0
	for {
		r, err := f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(2 * time.Hour), Limit: 25, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, p := range r.Points {
			ids = append(ids, p.ID)
		}
		if pages == 1 && (!r.Stats.Partial || r.Stops[0].Source != "trips" || r.Stops[0].PointIndex != 24) {
			t.Fatalf("page 1: partial=%v stops=%+v", r.Stats.Partial, r.Stops)
		}
		if r.NextCursor == "" {
			break
		}
		if cursor, err = DecodeCursor(r.NextCursor); err != nil {
			t.Fatal(err)
		}
	}
	if pages != 3 || len(ids) != 60 {
		t.Fatalf("pages %d ids %d", pages, len(ids))
	}
	for i := range ids {
		if ids[i] != int64(i+1) {
			t.Fatal("gap or overlap in pagination")
		}
	}
}

func TestRouteValidationAndAuthorization(t *testing.T) {
	f := newFx(t, false)
	ctx := f.ctx()
	to := base.Add(time.Hour)
	for name, q := range map[string]RouteQuery{
		"range":     {DeviceID: f.dev, From: base, To: base.Add(49 * time.Hour)},
		"inverted":  {DeviceID: f.dev, From: to, To: base},
		"tolerance": {DeviceID: f.dev, From: base, To: to, Tolerance: 99999},
		"bands":     {DeviceID: f.dev, From: base, To: to, Bands: []float64{50, 10}},
	} {
		if _, err := f.s.Route(ctx, q); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := f.s.Route(ctx, RouteQuery{DeviceID: uuid.New(), From: base, To: to}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	adminB := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleAdmin}
	if _, err := f.s.Route(auth.WithPrincipal(context.Background(), adminB), RouteQuery{DeviceID: f.dev, From: base, To: to}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant admin: %v", err)
	}
	if _, err := f.s.Export(auth.WithPrincipal(context.Background(), adminB), f.dev, base, to, "csv"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant export: %v", err)
	}
	if _, err := f.s.Route(context.Background(), RouteQuery{DeviceID: f.dev, From: base, To: to}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	f.s.d.Matcher = nil
	if _, err := f.s.Route(ctx, RouteQuery{DeviceID: f.dev, From: base, To: to, Matched: true}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("matching disabled: %v", err)
	}
	empty, err := f.s.Route(ctx, RouteQuery{DeviceID: f.dev, From: base.Add(-10 * time.Hour), To: base.Add(-9 * time.Hour)})
	if err != nil || len(empty.Points) != 0 || empty.Segments == nil || empty.Stops == nil {
		t.Fatalf("empty route: %+v %v", empty, err)
	}
}

// TC-08 map matching provenance (via location matcher interface)
func TestRouteMatchedProvenance(t *testing.T) {
	f := newFx(t, false)
	r, err := f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(time.Hour), Matched: true})
	if err != nil || r.Matched != "osrm" || !r.Points[0].Matched || r.MatchError != "" {
		t.Fatalf("matched: %q %v %v", r.Matched, r.Points[0], err)
	}
	f.matcher.mu.Lock()
	f.matcher.fail = true
	f.matcher.mu.Unlock()
	r, err = f.s.Route(f.ctx(), RouteQuery{DeviceID: f.dev, From: base, To: base.Add(time.Hour), Matched: true})
	if err != nil || r.Matched != "" || r.MatchError == "" || r.Points[0].Matched {
		t.Fatalf("matcher failure must fall back to raw: %q %q %v", r.Matched, r.MatchError, err)
	}
}

// TC-08-005
func TestExportFormats(t *testing.T) {
	f := newFx(t, false)
	addr := "=HYPERLINK(\"http://evil\")"
	f.s.d.Positions.(*fakePositions).ps[0].Address = &addr
	for _, format := range []string{"gpx", "kml", "csv", "geojson"} {
		ef, err := f.s.Export(f.ctx(), f.dev, base, base.Add(2*time.Hour), format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		var buf bytes.Buffer
		if err := ef.Render(&buf); err != nil {
			t.Fatal(err)
		}
		if ef.Points != 60 || !strings.HasSuffix(ef.FileName, "."+format) || strings.Contains(ef.FileName, "/") {
			t.Fatalf("%s: file %q points %d", format, ef.FileName, ef.Points)
		}
		switch format {
		case "gpx", "kml":
			dec := xml.NewDecoder(&buf)
			n := 0
			for {
				tok, err := dec.Token()
				if err != nil {
					if err.Error() != "EOF" {
						t.Fatalf("%s invalid XML: %v", format, err)
					}
					break
				}
				if se, ok := tok.(xml.StartElement); ok && (se.Name.Local == "trkpt" || se.Name.Local == "when") {
					n++
				}
			}
			if n != 60 {
				t.Fatalf("%s points: %d", format, n)
			}
		case "csv":
			recs, err := csv.NewReader(&buf).ReadAll()
			if err != nil || len(recs) != 61 {
				t.Fatalf("csv: %d %v", len(recs), err)
			}
			if recs[1][1] != "'=Truck" || !strings.HasPrefix(recs[1][14], "'=") {
				t.Fatalf("formula injection not neutralised: %q %q", recs[1][1], recs[1][14])
			}
		case "geojson":
			var fc struct {
				Type     string
				Features []struct {
					Geometry struct {
						Type        string
						Coordinates [][]float64
					}
				}
			}
			if err := json.Unmarshal(buf.Bytes(), &fc); err != nil || fc.Features[0].Geometry.Type != "LineString" || len(fc.Features[0].Geometry.Coordinates) != 60 {
				t.Fatalf("geojson: %v", err)
			}
		}
	}
	if _, err := f.s.Export(f.ctx(), f.dev, base, base.Add(time.Hour), "shp"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatal("unknown format accepted")
	}
	f.s.d.MaxExportPoints = 10
	if _, err := f.s.Export(f.ctx(), f.dev, base, base.Add(2*time.Hour), "csv"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatal("export bound not enforced")
	}
}

func TestHandlers(t *testing.T) {
	f := newFx(t, false)
	m := &Module{Service: f.s}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), f.op)))
		})
	})
	m.Routes(r)
	q := "deviceId=" + f.dev.String() + "&from=" + base.Format(time.RFC3339) + "&to=" + base.Add(2*time.Hour).Format(time.RFC3339)
	for target, code := range map[string]int{
		"/history/route?" + q:                      200,
		"/history/route?" + q + "&simplify=true":   200,
		"/history/route?" + q + "&tolerance=abc":   422,
		"/history/route?" + q + "&bands=a,b":       422,
		"/history/route?" + q + "&limit=0":         422,
		"/history/route?" + q + "&cursor=xx":       422,
		"/history/route?" + q + "&seek=bad":        422,
		"/history/route?from=2026-01-01T00:00:00Z": 422,
		"/history/export?" + q + "&format=csv":     200,
		"/history/export?" + q + "&format=doc":     422,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
		if w.Code != code {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
		if strings.Contains(target, "export") && code == 200 && !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
			t.Fatal("content disposition")
		}
	}
}

// ---------------------------------------------------------------- integration with real positions

type linkAccess struct{}

func (linkAccess) Visible(_ context.Context, p *auth.Principal, _ auth.ObjectType) ([]uuid.UUID, bool, error) {
	return nil, p.IsAdmin(), nil
}
func (linkAccess) CanRead(context.Context, *auth.Principal, auth.ObjectType, uuid.UUID) error {
	return nil
}
func (linkAccess) CanWrite(context.Context, *auth.Principal, auth.ObjectType, uuid.UUID) error {
	return nil
}
func (linkAccess) GrantOwner(context.Context, pgx.Tx, *auth.Principal, auth.ObjectType, uuid.UUID) error {
	return nil
}
func (linkAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

func TestRouteWithStoredPositions(t *testing.T) {
	db := pgtest.New(t)
	dev := devices.NewService(devices.Deps{DB: db.DB, Access: linkAccess{}})
	pos := positions.NewService(positions.Deps{DB: db.DB, Devices: dev.Directory(), DeviceAccess: dev,
		Tracking: config.TrackingConfig{InvalidFixPolicy: "store"}})
	ta, tb := db.Tenant(t, "A"), db.Tenant(t, "B")
	adminA := pgtest.Admin(ta)
	adminA.DeviceLimit = -1
	u := "hist-1"
	d, err := dev.Create(auth.WithPrincipal(context.Background(), adminA), devices.DeviceInput{UniqueID: devices.Optional[string]{Set: true, Value: &u},
		Name: devices.Optional[string]{Set: true, Value: &u}})
	if err != nil {
		t.Fatal(err)
	}
	var ps []protocol.Position
	for i := 0; i < 30; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		ps = append(ps, protocol.Position{FixTime: at, Valid: true, Latitude: 10 + float64(i)*0.001, Longitude: 20, Speed: 10})
	}
	if r, err := pos.Ingest(context.Background(), contracts.IngestBatch{UniqueID: u, ReceivedAt: base.Add(time.Hour), Result: &protocol.Result{Positions: ps}}); err != nil || r.Accepted != 30 {
		t.Fatalf("ingest: %+v %v", r, err)
	}
	s := NewService(Deps{DeviceAccess: dev, Devices: dev.Directory(), Positions: pos,
		Tracking: config.TrackingConfig{MaxPageSize: 10, MaxQueryRange: config.Duration{Duration: 24 * time.Hour}}})
	r, err := s.Route(auth.WithPrincipal(context.Background(), adminA), RouteQuery{DeviceID: d.ID, From: base, To: base.Add(time.Hour)})
	if err != nil || len(r.Points) != 10 || r.NextCursor == "" || math.Abs(r.Stats.Distance-9*haversine(10, 20, 10.001, 20)) > 1 {
		t.Fatalf("route: %d %q %+v %v", len(r.Points), r.NextCursor, r.Stats, err)
	}
	if _, err := s.Route(auth.WithPrincipal(context.Background(), pgtest.Admin(tb)), RouteQuery{DeviceID: d.ID, From: base, To: base.Add(time.Hour)}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross tenant: %v", err)
	}
}
