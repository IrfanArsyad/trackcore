package poi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

type fakeAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func newFakeAccess() *fakeAccess {
	return &fakeAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}}
}

func (f *fakeAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}

func (f *fakeAccess) Visible(_ context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}
func (f *fakeAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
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
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *fakeAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

func setup(t *testing.T) (*Service, *fakeAccess, uuid.UUID, uuid.UUID) {
	db := pgtest.New(t)
	acc := newFakeAccess()
	return NewService(Deps{DB: db.DB, Access: acc}), acc, db.Tenant(t, "A"), db.Tenant(t, "B")
}

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func TestPOICRUDAndValidation(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	for name, in := range map[string]POIInput{
		"missing name":  {Latitude: Some(1.0), Longitude: Some(1.0)},
		"missing lat":   {Name: Some("x"), Longitude: Some(1.0)},
		"lat range":     {Name: Some("x"), Latitude: Some(91.0), Longitude: Some(1.0)},
		"lon range":     {Name: Some("x"), Latitude: Some(1.0), Longitude: Some(-181.0)},
		"bad category":  {Name: Some("x"), Latitude: Some(1.0), Longitude: Some(1.0), Category: Some("<script>")},
		"control chars": {Name: Some("a\x07b"), Latitude: Some(1.0), Longitude: Some(1.0)},
	} {
		if _, err := s.Create(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	p, err := s.Create(ctx, POIInput{Name: Some("Monas"), Category: Some("landmark"), Description: Some("National monument"),
		Latitude: Some(-6.1754), Longitude: Some(106.8272), Attributes: Some(map[string]any{"icon": "star"})})
	if err != nil {
		t.Fatal(err)
	}
	if p.LegacyID == 0 || p.Attributes["icon"] != "star" {
		t.Fatalf("unexpected POI %+v", p)
	}
	up, err := s.Update(ctx, p.ID, POIInput{Latitude: Some(-6.18)})
	if err != nil || up.Latitude != -6.18 || up.Longitude != 106.8272 || up.Name != "Monas" {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := s.Update(ctx, p.ID, POIInput{Latitude: Optional[float64]{Set: true}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("null latitude: %v", err)
	}
	if err := s.Delete(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, p.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestPOISearchAndPermissions(t *testing.T) {
	s, acc, ta, tb := setup(t)
	admin := asAdmin(ta)
	mk := func(ctx context.Context, name, cat string, lat, lon float64) *POI {
		p, err := s.Create(ctx, POIInput{Name: Some(name), Category: Some(cat), Latitude: Some(lat), Longitude: Some(lon)})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	monas := mk(admin, "Monas", "landmark", -6.1754, 106.8272)
	mk(admin, "Kota Tua Museum", "museum", -6.1352, 106.8133)
	mk(admin, "Bandung Station", "station", -6.9147, 107.6098)
	mk(admin, "Fuel 100%_off", "fuel", -6.2, 106.8)

	jakarta := &BBox{MinLon: 106.6, MinLat: -6.4, MaxLon: 107.0, MaxLat: -6.0}
	items, _, err := s.Search(admin, SearchFilter{BBox: jakarta, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 3 {
		t.Fatalf("bbox search: %d %v", len(items), err)
	}
	items, _, _ = s.Search(admin, SearchFilter{Query: "mon", Page: httpx.Page{Limit: 10}})
	if len(items) != 1 || items[0].ID != monas.ID {
		t.Fatalf("text search: %+v", items)
	}
	// LIKE wildcards are matched literally
	items, _, _ = s.Search(admin, SearchFilter{Query: "%", Page: httpx.Page{Limit: 10}})
	if len(items) != 1 {
		t.Fatalf("wildcard escape: %d", len(items))
	}
	items, _, _ = s.Search(admin, SearchFilter{Category: "station", Page: httpx.Page{Limit: 10}})
	if len(items) != 1 {
		t.Fatalf("category filter: %d", len(items))
	}
	items, next, _ := s.Search(admin, SearchFilter{Page: httpx.Page{Limit: 2}})
	if len(items) != 2 || next == "" {
		t.Fatalf("pagination: %d %q", len(items), next)
	}
	if _, err := ParseBBox("1,2,3"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bbox arity: %v", err)
	}
	if _, err := ParseBBox("10,0,5,1"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bbox order: %v", err)
	}
	if _, _, err := s.Search(admin, SearchFilter{Query: strings.Repeat("x", 101), Page: httpx.Page{Limit: 1}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("long query: %v", err)
	}

	// unlinked operator sees nothing; linked sees only linked
	op := &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if items, _, _ := s.Search(opCtx, SearchFilter{Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("unlinked operator sees %d", len(items))
	}
	if _, err := s.Get(opCtx, monas.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked get: %v", err)
	}
	if err := s.Delete(opCtx, monas.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	acc.link(op.UserID, auth.ObjPOI, monas.ID)
	if items, _, _ := s.Search(opCtx, SearchFilter{Page: httpx.Page{Limit: 10}}); len(items) != 1 {
		t.Fatalf("linked operator sees %d", len(items))
	}
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: ta, Role: auth.RoleViewer})
	if _, err := s.Update(viewer, monas.ID, POIInput{Name: Some("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer update: %v", err)
	}
	if _, err := s.Get(context.Background(), monas.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	// cross tenant
	bAdmin := asAdmin(tb)
	if _, err := s.Get(bAdmin, monas.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := s.Update(bAdmin, monas.ID, POIInput{Name: Some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if items, _, _ := s.Search(bAdmin, SearchFilter{BBox: jakarta, Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatalf("cross-tenant search returned %d", len(items))
	}
	fc, _ := s.Export(bAdmin)
	if len(fc.Features) != 0 {
		t.Fatalf("cross-tenant export returned %d", len(fc.Features))
	}
}

func TestGeoJSONImportExport(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	body := `{"type":"FeatureCollection","features":[
	 {"type":"Feature","geometry":{"type":"Point","coordinates":[106.8272,-6.1754]},"properties":{"name":"Monas","category":"landmark","height":132}},
	 {"type":"Feature","geometry":{"type":"Point","coordinates":[106.8,-6.2]},"properties":{"category":"x"}},
	 {"type":"Feature","geometry":{"type":"LineString","coordinates":[[0,0],[1,1]]},"properties":{"name":"line"}},
	 {"type":"Feature","geometry":{"type":"Point","coordinates":[200,0]},"properties":{"name":"far"}},
	 {"type":"Feature","geometry":{"type":"Point","coordinates":[1,1]},"properties":{"name":5}}
	]}`
	fc, err := ParseCollection([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.Import(ctx, fc, true)
	if err != nil || rep.Created != 1 || rep.Errors != 4 || !rep.DryRun {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	if items, _, _ := s.Search(ctx, SearchFilter{Page: httpx.Page{Limit: 10}}); len(items) != 0 {
		t.Fatal("dry run wrote data")
	}
	rep, err = s.Import(ctx, fc, false)
	if err != nil || rep.Created != 1 || rep.Rows[0].ID == "" {
		t.Fatalf("import: %+v %v", rep, err)
	}
	out, err := s.Export(ctx)
	if err != nil || len(out.Features) != 1 {
		t.Fatalf("export: %+v %v", out, err)
	}
	f := out.Features[0]
	if f.Properties["name"] != "Monas" || f.Properties["attributes"].(map[string]any)["height"] != 132.0 {
		t.Fatalf("export feature: %+v", f)
	}
	// round trip: re-import the export
	b, _ := json.Marshal(out)
	fc2, err := ParseCollection(b)
	if err != nil {
		t.Fatal(err)
	}
	rep, err = s.Import(ctx, fc2, false)
	if err != nil || rep.Created != 1 || rep.Errors != 0 {
		t.Fatalf("round trip: %+v %v", rep, err)
	}
	// envelope validation and limits
	if _, err := ParseCollection([]byte(`{"type":"Feature"}`)); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("wrong type: %v", err)
	}
	if _, err := ParseCollection([]byte(`{nope`)); !errors.Is(err, httpx.ErrBadRequest) {
		t.Fatalf("malformed: %v", err)
	}
	var sb strings.Builder
	sb.WriteString(`{"type":"FeatureCollection","features":[`)
	for i := 0; i <= MaxImportFeatures; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"type":"Feature","geometry":{"type":"Point","coordinates":[0,0]},"properties":{"name":"p"}}`)
	}
	sb.WriteString(`]}`)
	if _, err := ParseCollection([]byte(sb.String())); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("feature limit: %v", err)
	}
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleViewer})
	if _, err := s.Import(viewer, fc, false); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer import: %v", err)
	}
}

func TestMapLayers(t *testing.T) {
	s, _, ta, tb := setup(t)
	admin := asAdmin(ta)
	i := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	good := []LayerInput{
		{Name: "OpenSeaMap", URLTemplate: "https://tiles.openseamap.org/seamark/{z}/{x}/{y}.png", Attribution: "© OpenSeaMap", MinZoom: i(3), MaxZoom: i(18), Opacity: f(0.8)},
		{Name: "Weather WMS", Type: "wms", URLTemplate: "https://{s}.weather.example.com/wms?bbox={bbox-epsg-3857}&width={width}&height={height}"},
	}
	ls, err := s.SetLayers(admin, good)
	if err != nil || len(ls) != 2 || ls[0].Name != "OpenSeaMap" || ls[0].Opacity != 0.8 || ls[1].MaxZoom != 22 {
		t.Fatalf("set layers: %+v %v", ls, err)
	}
	bad := map[string]LayerInput{
		"loopback":         {Name: "x", URLTemplate: "https://127.0.0.1/{z}/{x}/{y}.png"},
		"metadata":         {Name: "x", URLTemplate: "https://169.254.169.254/{z}/{x}/{y}"},
		"localhost":        {Name: "x", URLTemplate: "https://localhost/{z}/{x}/{y}"},
		"internal":         {Name: "x", URLTemplate: "https://tiles.corp.internal/{z}/{x}/{y}"},
		"http":             {Name: "x", URLTemplate: "http://tiles.example.com/{z}/{x}/{y}"},
		"javascript":       {Name: "x", URLTemplate: "javascript:alert(1)//{z}{x}{y}"},
		"missing z":        {Name: "x", URLTemplate: "https://tiles.example.com/{x}/{y}"},
		"unknown ph":       {Name: "x", URLTemplate: "https://tiles.example.com/{z}/{x}/{y}/{token}"},
		"host placeholder": {Name: "x", URLTemplate: "https://{z}.example.com/{z}/{x}/{y}"},
		"credentials":      {Name: "x", URLTemplate: "https://user:pw@tiles.example.com/{z}/{x}/{y}"},
		"html attribution": {Name: "x", URLTemplate: "https://tiles.example.com/{z}/{x}/{y}", Attribution: `<img src=x onerror=alert(1)>`},
		"zoom order":       {Name: "x", URLTemplate: "https://tiles.example.com/{z}/{x}/{y}", MinZoom: i(10), MaxZoom: i(5)},
		"opacity":          {Name: "x", URLTemplate: "https://tiles.example.com/{z}/{x}/{y}", Opacity: f(1.5)},
		"wms bbox":         {Name: "x", Type: "wms", URLTemplate: "https://wms.example.com/wms"},
		"type":             {Name: "x", Type: "vector", URLTemplate: "https://tiles.example.com/{z}/{x}/{y}"},
	}
	for name, l := range bad {
		if _, err := s.SetLayers(admin, []LayerInput{l}); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	if _, err := s.SetLayers(admin, []LayerInput{good[0], good[0]}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("duplicate names: %v", err)
	}
	many := make([]LayerInput, MaxLayers+1)
	for k := range many {
		many[k] = LayerInput{Name: fmt.Sprint("l", k), URLTemplate: good[0].URLTemplate}
	}
	if _, err := s.SetLayers(admin, many); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("layer limit: %v", err)
	}
	// rejected updates keep the previous configuration
	if ls, _ := s.Layers(admin); len(ls) != 2 {
		t.Fatalf("layers changed by rejected update: %d", len(ls))
	}
	// private destinations are allowed only when the egress policy allows them
	sp := NewService(Deps{DB: s.d.DB, Access: s.d.Access, Egress: egress.Policy{AllowPrivate: true}, AllowHTTPLayers: true})
	if _, err := sp.SetLayers(admin, []LayerInput{{Name: "lan", URLTemplate: "http://10.0.0.5/{z}/{x}/{y}.png"}}); err != nil {
		t.Fatalf("allowPrivate policy: %v", err)
	}
	// permissions
	op := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleManager})
	if _, err := s.SetLayers(op, good); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("non-admin set: %v", err)
	}
	if ls, err := s.Layers(op); err != nil || len(ls) != 1 {
		t.Fatalf("non-admin read: %d %v", len(ls), err)
	}
	if ls, _ := s.Layers(asAdmin(tb)); len(ls) != 0 {
		t.Fatalf("cross-tenant layers: %d", len(ls))
	}
	if _, err := s.Layers(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous layers: %v", err)
	}
}

func TestPOIHTTP(t *testing.T) {
	s, _, ta, _ := setup(t)
	r := chi.NewRouter()
	p := pgtest.Admin(ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	(&Module{Service: s}).Routes(r)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("POST", "/poi", `{"name":"A","latitude":1,"longitude":2}`); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/poi/search", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("search without criteria: %d", rec.Code)
	}
	if rec := do("GET", "/poi/search?bbox=0,0,5,5", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"A"`) {
		t.Fatalf("search bbox: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/poi/search?bbox=a,b,c,d", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad bbox: %d", rec.Code)
	}
	if rec := do("POST", "/poi/import?dryRun=true", `{"type":"FeatureCollection","features":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	big := `{"type":"FeatureCollection","features":[],"pad":"` + strings.Repeat("x", MaxImportBytes) + `"}`
	if rec := do("POST", "/poi/import", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("import size limit: %d", rec.Code)
	}
	rec := do("GET", "/poi/export", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/geo+json" {
		t.Fatalf("export: %d %s", rec.Code, rec.Header())
	}
	if rec := do("PUT", "/map/layers", `{"layers":[{"name":"OSM","urlTemplate":"https://tile.example.org/{z}/{x}/{y}.png"}]}`); rec.Code != http.StatusOK {
		t.Fatalf("set layers: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/map/layers", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"OSM"`) {
		t.Fatalf("get layers: %d %s", rec.Code, rec.Body)
	}
}

// Regression: the GET /map/layers response must be accepted unchanged by PUT
// (read-only id/position/updatedAt fields), position orders the list and
// TenantLayers returns enabled layers for tracking's map-config.
func TestMapLayersRoundTrip(t *testing.T) {
	s, _, ta, tb := setup(t)
	r := chi.NewRouter()
	p := pgtest.Admin(ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	(&Module{Service: s}).Routes(r)
	do := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/map/layers", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	put := `{"layers":[{"name":"A","urlTemplate":"https://a.example.org/{z}/{x}/{y}.png","position":1},
		{"name":"B","urlTemplate":"https://b.example.org/{z}/{x}/{y}.png","position":0,"enabled":false}]}`
	if rec := do("PUT", put); rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	got := do("GET", "")
	var view struct {
		Layers []Layer `json:"layers"`
	}
	_ = json.Unmarshal(got.Body.Bytes(), &view)
	if len(view.Layers) != 2 || view.Layers[0].Name != "B" || view.Layers[1].Name != "A" {
		t.Fatalf("position ordering: %+v", view.Layers)
	}
	if rec := do("PUT", got.Body.String()); rec.Code != http.StatusOK {
		t.Fatalf("round trip of GET response rejected: %d %s", rec.Code, rec.Body)
	}
	if rec := do("PUT", `{"layers":[{"name":"A","urlTemplate":"https://a.example.org/{z}/{x}/{y}.png","bogus":1}]}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown fields still rejected: %d", rec.Code)
	}
	ls, err := s.TenantLayers(context.Background(), ta)
	if err != nil || len(ls) != 1 || ls[0].Name != "A" {
		t.Fatalf("TenantLayers: %+v %v", ls, err)
	}
	if ls, _ := s.TenantLayers(context.Background(), tb); len(ls) != 0 {
		t.Fatalf("TenantLayers cross-tenant: %+v", ls)
	}
}
