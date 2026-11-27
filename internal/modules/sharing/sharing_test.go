package sharing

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
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/modules/devices"
	"trackcore/internal/modules/positions"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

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
func (f *linkAccess) unlinkAll(user uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.links, user)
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

type fakeUsers struct {
	contracts.UserDirectory
	mu    sync.Mutex
	users map[uuid.UUID]contracts.UserInfo
}

func (f *fakeUsers) GetUser(_ context.Context, tenant, id uuid.UUID) (contracts.UserInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok || u.TenantID != tenant {
		return u, httpx.NotFound("user")
	}
	return u, nil
}

type env struct {
	db     *pgtest.DB
	s      *Service
	mod    *Module
	acc    *linkAccess
	users  *fakeUsers
	ta, tb uuid.UUID
	d1, d2 uuid.UUID
	dB     uuid.UUID
	op     *auth.Principal
	dev    *devices.Service
	mu     sync.Mutex
	now    time.Time
}

func (e *env) clock() time.Time        { e.mu.Lock(); defer e.mu.Unlock(); return e.now }
func (e *env) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }

func ctxOf(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }

func newEnv(t *testing.T, cfg config.SharingConfig) *env {
	db := pgtest.New(t)
	e := &env{db: db, acc: &linkAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}},
		users: &fakeUsers{users: map[uuid.UUID]contracts.UserInfo{}}, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"),
		now: time.Now().UTC().Truncate(time.Second)}
	dev := devices.NewService(devices.Deps{DB: db.DB, Access: e.acc})
	pos := positions.NewService(positions.Deps{DB: db.DB, Devices: dev.Directory(), DeviceAccess: dev,
		Tracking: config.TrackingConfig{InvalidFixPolicy: "store"}})
	mk := func(tenant uuid.UUID, uid string) uuid.UUID {
		p := pgtest.Admin(tenant)
		p.DeviceLimit = -1
		u := uid
		d, err := dev.Create(ctxOf(p), devices.DeviceInput{UniqueID: devices.Optional[string]{Set: true, Value: &u},
			Name: devices.Optional[string]{Set: true, Value: &u}})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	e.d1, e.d2, e.dB = mk(e.ta, "share-1"), mk(e.ta, "share-2"), mk(e.tb, "share-b")
	fixAt := e.now.Add(-time.Minute)
	if _, err := pos.Ingest(context.Background(), contracts.IngestBatch{UniqueID: "share-1", ReceivedAt: fixAt,
		Result: &protocol.Result{Positions: []protocol.Position{{FixTime: fixAt, Valid: true, Latitude: 48.85, Longitude: 2.35, Speed: 12, Course: 90,
			Attributes: map[string]any{"driverUniqueId": "secret-driver", "fuel": 33.0}}}}}); err != nil {
		t.Fatal(err)
	}
	e.op = &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator, Method: auth.MethodSession}
	e.acc.link(e.op.UserID, auth.ObjDevice, e.d1)
	e.users.users[e.op.UserID] = contracts.UserInfo{ID: e.op.UserID, TenantID: e.ta, Role: string(auth.RoleOperator)}
	e.dev = dev
	e.mod = New(Deps{DB: db.DB, DeviceAccess: dev, Devices: dev.Directory(), Positions: pos, Users: e.users, Access: e.acc, Config: cfg,
		PublicURL: "https://track.example/", Now: e.clock})
	e.s = e.mod.Service
	return e
}

var defaultCfg = config.SharingConfig{Enabled: true, DefaultTTL: config.Duration{Duration: 24 * time.Hour},
	MaxTTL: config.Duration{Duration: 7 * 24 * time.Hour}, RateLimit: 100}

// TC-24-001 / TC-24-002
func TestCreateShareAuthorizationAndToken(t *testing.T) {
	e := newEnv(t, defaultCfg)
	ctx := ctxOf(e.op)
	sh, err := e.s.Create(ctx, CreateInput{Name: "Trip to Paris", DeviceIDs: []uuid.UUID{e.d1, e.d1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Token) != 43 || !validTokenFormat(sh.Token) || sh.URL != "https://track.example/share/"+sh.Token ||
		!sh.ExpiresAt.Equal(e.now.Add(24*time.Hour)) || len(sh.DeviceIDs) != 1 || sh.Status != "active" {
		t.Fatalf("created: %+v", sh)
	}
	// only the hash is stored; token never appears in the database
	var stored []byte
	var auditHits int
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		_ = tx.QueryRow(context.Background(), `SELECT token_hash FROM shares WHERE id=$1`, sh.ID).Scan(&stored)
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE details::text LIKE '%'||$1||'%'`, sh.Token).Scan(&auditHits)
	})
	if string(stored) == sh.Token || len(stored) != 32 || string(stored) != string(hashToken(sh.Token)) || auditHits != 0 {
		t.Fatal("token stored or audited in clear")
	}
	// the share name is audited (admin audit view labels share.access actors with it)
	var auditedName string
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT details->>'name' FROM audit_log WHERE action='share.create' AND object_id=$1`, sh.ID.String()).Scan(&auditedName)
	})
	if auditedName != "Trip to Paris" {
		t.Fatalf("share.create audit name: %q", auditedName)
	}
	other, _ := e.s.Create(ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}})
	if other.Token == sh.Token {
		t.Fatal("tokens not random")
	}

	viewer := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer}
	e.acc.link(viewer.UserID, auth.ObjDevice, e.d1)
	ro := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator, Readonly: true}
	e.acc.link(ro.UserID, auth.ObjDevice, e.d1)
	for name, c := range map[string]struct {
		ctx  context.Context
		in   CreateInput
		want error
	}{
		"viewer":           {ctxOf(viewer), CreateInput{DeviceIDs: []uuid.UUID{e.d1}}, httpx.ErrForbidden},
		"readonly":         {ctxOf(ro), CreateInput{DeviceIDs: []uuid.UUID{e.d1}}, httpx.ErrForbidden},
		"unlinked device":  {ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1, e.d2}}, httpx.ErrNotFound},
		"cross tenant":     {ctxOf(pgtest.Admin(e.ta)), CreateInput{DeviceIDs: []uuid.UUID{e.dB}}, httpx.ErrNotFound},
		"no devices":       {ctx, CreateInput{}, httpx.ErrValidation},
		"too many groups":  {ctx, CreateInput{GroupIDs: make([]uuid.UUID, MaxGroupsPerShare+1)}, httpx.ErrValidation},
		"too long ttl":     {ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}, ExpiresAt: ptr(e.now.Add(8 * 24 * time.Hour))}, httpx.ErrValidation},
		"expiry in past":   {ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}, ExpiresAt: ptr(e.now.Add(-time.Hour))}, httpx.ErrValidation},
		"too many devices": {ctx, CreateInput{DeviceIDs: make([]uuid.UUID, MaxDevicesPerShare+1)}, httpx.ErrValidation},
		"anonymous":        {context.Background(), CreateInput{DeviceIDs: []uuid.UUID{e.d1}}, httpx.ErrUnauthenticated},
	} {
		if _, err := e.s.Create(c.ctx, c.in); !errors.Is(err, c.want) {
			t.Fatalf("%s: got %v want %v", name, err, c.want)
		}
	}
	exp := e.now.Add(2 * time.Hour)
	if sh, err := e.s.Create(ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}, ExpiresAt: &exp}); err != nil || !sh.ExpiresAt.Equal(exp) {
		t.Fatalf("explicit expiry: %v", err)
	}
	off := newEnv(t, config.SharingConfig{Enabled: false})
	if _, err := off.s.Create(ctxOf(off.op), CreateInput{DeviceIDs: []uuid.UUID{off.d1}}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("disabled: %v", err)
	}
}

func ptr(t time.Time) *time.Time { return &t }

// TC-24-004
func TestPublicViewMinimalDataAndAudit(t *testing.T) {
	e := newEnv(t, defaultCfg)
	sh, err := e.s.Create(ctxOf(e.op), CreateInput{DeviceIDs: []uuid.UUID{e.d1}})
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	e.mod.PublicRoutes(r)
	req := httptest.NewRequest("GET", "/public/share/"+sh.Token, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 test")
	req.RemoteAddr = "203.0.113.7:1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("public: %d %v", w.Code, w.Header())
	}
	var raw []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil || len(raw) != 1 {
		t.Fatalf("body: %s", w.Body)
	}
	allowed := map[string]bool{"name": true, "latitude": true, "longitude": true, "speed": true, "course": true, "fixTime": true, "status": true}
	for k := range raw[0] {
		if !allowed[k] {
			t.Fatalf("public view exposes %q", k)
		}
	}
	if raw[0]["latitude"] != 48.85 || raw[0]["name"] != "share-1" || strings.Contains(w.Body.String(), "secret-driver") {
		t.Fatalf("public data: %s", w.Body)
	}
	log, _, err := e.s.AccessLog(ctxOf(e.op), sh.ID, httpx.Page{Limit: 10})
	if err != nil || len(log) != 1 || log[0].IP != "203.0.113.7" || log[0].UserAgent != "Mozilla/5.0 test" || log[0].Outcome != "ok" {
		t.Fatalf("access log: %+v %v", log, err)
	}
	got, _ := e.s.Get(ctxOf(e.op), sh.ID)
	if got.AccessCount != 1 || got.LastAccessAt == nil {
		t.Fatalf("counters: %+v", got)
	}
	var audits int
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action='share.access' AND actor_type='share' AND actor_id=$1`, sh.ID).Scan(&audits)
	})
	if audits != 1 {
		t.Fatalf("audit entries: %d", audits)
	}
	// creator loses device access → device no longer exposed
	e.acc.unlinkAll(e.op.UserID)
	devs, err := e.s.PublicView(context.Background(), sh.Token, "198.51.100.1", "x")
	if err != nil || len(devs) != 0 {
		t.Fatalf("revoked device access still exposed: %+v %v", devs, err)
	}
	// creator disabled → share inactive
	e.users.mu.Lock()
	u := e.users.users[e.op.UserID]
	u.Disabled = true
	e.users.users[e.op.UserID] = u
	e.users.mu.Unlock()
	if _, err := e.s.PublicView(context.Background(), sh.Token, "198.51.100.1", "x"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("disabled creator: %v", err)
	}
}

// TC-24-002 / TC-24-003: expiry, revocation, constant 404, management visibility.
func TestExpiryRevocationAndManagement(t *testing.T) {
	e := newEnv(t, defaultCfg)
	ctx := ctxOf(e.op)
	exp := e.now.Add(time.Hour)
	shExp, _ := e.s.Create(ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}, ExpiresAt: &exp})
	shRev, _ := e.s.Create(ctx, CreateInput{DeviceIDs: []uuid.UUID{e.d1}})
	if _, err := e.s.PublicView(context.Background(), shRev.Token, "1.1.1.1", ""); err != nil {
		t.Fatal(err)
	}
	// another operator cannot see, revoke or read the log of op's share
	other := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	if err := e.s.Revoke(ctxOf(other), shRev.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("foreign revoke: %v", err)
	}
	if _, _, err := e.s.AccessLog(ctxOf(other), shRev.ID, httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("foreign log: %v", err)
	}
	if items, _, _ := e.s.List(ctxOf(other), httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatal("foreign list")
	}
	if err := e.s.Revoke(ctxOf(pgtest.Admin(e.tb)), shRev.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant revoke: %v", err)
	}
	if items, _, _ := e.s.List(ctxOf(pgtest.Admin(e.tb)), httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatal("cross-tenant list")
	}
	// the creator may revoke even after becoming read-only (revocation only
	// reduces exposure); the UI offers Revoke to read-only users as well
	roCreator := *e.op
	roCreator.Readonly = true
	if err := e.s.Revoke(ctxOf(&roCreator), shRev.ID); err != nil {
		t.Fatalf("read-only creator revoke: %v", err)
	}
	if err := e.s.Revoke(ctx, shRev.ID); err != nil {
		t.Fatalf("idempotent revoke: %v", err)
	}
	_, errRevoked := e.s.PublicView(context.Background(), shRev.Token, "1.1.1.2", "")
	e.advance(2 * time.Hour)
	_, errExpired := e.s.PublicView(context.Background(), shExp.Token, "1.1.1.3", "")
	_, errUnknown := e.s.PublicView(context.Background(), strings.Repeat("A", 43), "1.1.1.4", "")
	_, errMalformed := e.s.PublicView(context.Background(), "short", "1.1.1.5", "")
	for _, err := range []error{errRevoked, errExpired, errUnknown, errMalformed} {
		he := httpx.AsError(err)
		if he.Status != 404 || he.Message != "share not found" {
			t.Fatalf("non-constant response: %v", err)
		}
	}
	items, _, _ := e.s.List(ctx, httpx.Page{Limit: 10})
	st := map[uuid.UUID]string{}
	for _, it := range items {
		st[it.ID] = it.Status
	}
	if st[shRev.ID] != "revoked" || st[shExp.ID] != "expired" {
		t.Fatalf("statuses: %v", st)
	}
	if items, _, _ := e.s.List(ctxOf(pgtest.Admin(e.ta)), httpx.Page{Limit: 10}); len(items) != 2 {
		t.Fatalf("admin list: %d", len(items))
	}
	logs, _, _ := e.s.AccessLog(ctx, shRev.ID, httpx.Page{Limit: 10})
	if len(logs) != 2 || logs[0].Outcome != "revoked" {
		t.Fatalf("revoked access logged: %+v", logs)
	}
	logs, _, _ = e.s.AccessLog(ctx, shExp.ID, httpx.Page{Limit: 10})
	if len(logs) != 1 || logs[0].Outcome != "expired" {
		t.Fatalf("expired access logged: %+v", logs)
	}
	// purge after 90 days
	e.advance(91 * 24 * time.Hour)
	if n, err := e.s.Purge(context.Background()); err != nil || n != 2 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

// TC-24-003: per-IP and per-token rate limiting.
func TestPublicRateLimits(t *testing.T) {
	e := newEnv(t, config.SharingConfig{Enabled: true, RateLimit: 1}) // burst 5
	sh, _ := e.s.Create(ctxOf(e.op), CreateInput{DeviceIDs: []uuid.UUID{e.d1}})
	for i := 0; i < 5; i++ {
		if _, err := e.s.PublicView(context.Background(), sh.Token, "10.0.0.1", ""); err != nil {
			t.Fatalf("within burst %d: %v", i, err)
		}
	}
	if _, err := e.s.PublicView(context.Background(), sh.Token, "10.0.0.1", ""); !errors.Is(err, httpx.ErrRateLimited) {
		t.Fatalf("ip limit: %v", err)
	}
	// rotating IPs does not bypass the per-token limit
	if _, err := e.s.PublicView(context.Background(), sh.Token, "10.0.0.2", ""); !errors.Is(err, httpx.ErrRateLimited) {
		t.Fatalf("token limit: %v", err)
	}
	// garbage tokens burn the IP budget too (enumeration resistance)
	for i := 0; i < 5; i++ {
		_, _ = e.s.PublicView(context.Background(), "x", "10.0.0.3", "")
	}
	if _, err := e.s.PublicView(context.Background(), "x", "10.0.0.3", ""); !errors.Is(err, httpx.ErrRateLimited) {
		t.Fatalf("enumeration limit: %v", err)
	}
	r := chi.NewRouter()
	e.mod.PublicRoutes(r)
	req := httptest.NewRequest("GET", "/public/share/"+sh.Token, nil)
	req.RemoteAddr = "10.0.0.9:1"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("http 429: %d", w.Code)
	}
	off := newEnv(t, config.SharingConfig{Enabled: false})
	if _, err := off.s.PublicView(context.Background(), sh.Token, "10.0.0.10", ""); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("disabled sharing: %v", err)
	}
}

func TestShareRoutes(t *testing.T) {
	e := newEnv(t, defaultCfg)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), e.op)))
		})
	})
	e.mod.Routes(r)
	do := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	w := do("POST", "/shares", `{"name":"x","deviceIds":["`+e.d1.String()+`"]}`)
	var created CreatedShare
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.Token == "" {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	w = do("GET", "/shares", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), created.Token) {
		t.Fatalf("list must never return tokens: %s", w.Body)
	}
	for _, tc := range []struct {
		m, path, body string
		code          int
	}{
		{"GET", "/shares/" + created.ID.String(), "", 200},
		{"GET", "/shares/not-a-uuid", "", 404},
		{"GET", "/shares/" + created.ID.String() + "/access-log", "", 200},
		{"POST", "/shares", `{"deviceIds":[],"extra":1}`, 422},
		{"DELETE", "/shares/" + uuid.NewString(), "", 404},
		{"DELETE", "/shares/" + created.ID.String(), "", 204},
	} {
		if w := do(tc.m, tc.path, tc.body); w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.m, tc.path, w.Code, w.Body)
		}
	}
	if len(e.mod.Jobs()) != 1 {
		t.Fatal("purge job")
	}
}

// TC-24-001 group shares (upstream POST /api/share/group).
func TestGroupShares(t *testing.T) {
	e := newEnv(t, defaultCfg)
	adm := pgtest.Admin(e.ta)
	adm.DeviceLimit = -1
	actx := ctxOf(adm)
	sp := func(s string) devices.Optional[string] { return devices.Optional[string]{Set: true, Value: &s} }
	root, err := e.dev.CreateGroup(actx, devices.GroupInput{Name: sp("Fleet")})
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := e.dev.CreateGroup(actx, devices.GroupInput{Name: sp("Vans"), ParentID: devices.Optional[uuid.UUID]{Set: true, Value: &root.ID}})
	other, _ := e.dev.CreateGroup(actx, devices.GroupInput{Name: sp("Other")})
	van, _ := e.dev.Create(actx, devices.DeviceInput{UniqueID: sp("van-1"), Name: sp("Van 1"), GroupID: devices.Optional[uuid.UUID]{Set: true, Value: &sub.ID}})
	adminB := pgtest.Admin(e.tb)
	adminB.DeviceLimit = -1
	groupB, _ := e.dev.CreateGroup(ctxOf(adminB), devices.GroupInput{Name: sp("B")})

	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	e.acc.link(op.UserID, auth.ObjGroup, root.ID) // sub is visible through its ancestor
	e.users.mu.Lock()
	e.users.users[op.UserID] = contracts.UserInfo{ID: op.UserID, TenantID: e.ta, Role: string(auth.RoleOperator)}
	e.users.mu.Unlock()
	sh, err := e.s.Create(ctxOf(op), CreateInput{GroupIDs: []uuid.UUID{sub.ID, sub.ID}})
	if err != nil || len(sh.GroupIDs) != 1 || len(sh.DeviceIDs) != 0 {
		t.Fatalf("group share: %+v %v", sh, err)
	}
	for name, gid := range map[string]uuid.UUID{"unlinked": other.ID, "unknown": uuid.New(), "cross-tenant": groupB.ID} {
		if _, err := e.s.Create(ctxOf(op), CreateInput{GroupIDs: []uuid.UUID{gid}}); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("%s group: %v", name, err)
		}
	}
	if _, err := e.s.Create(ctxOf(pgtest.Admin(e.ta)), CreateInput{GroupIDs: []uuid.UUID{groupB.ID}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatal("admin shared another tenant's group")
	}
	d := e.s.d
	d.Access = nil
	if _, err := NewService(d).Create(ctxOf(op), CreateInput{GroupIDs: []uuid.UUID{sub.ID}}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("no access graph: %v", err)
	}
	devs, err := e.s.PublicView(context.Background(), sh.Token, "192.0.2.10", "")
	if err != nil || len(devs) != 1 || devs[0].Name != "Van 1" {
		t.Fatalf("expanded group: %+v %v", devs, err)
	}
	// membership is resolved at access time
	if _, err := e.dev.Create(actx, devices.DeviceInput{UniqueID: sp("van-2"), Name: sp("Van 2"), GroupID: devices.Optional[uuid.UUID]{Set: true, Value: &sub.ID}}); err != nil {
		t.Fatal(err)
	}
	if devs, _ := e.s.PublicView(context.Background(), sh.Token, "192.0.2.10", ""); len(devs) != 2 {
		t.Fatalf("new member not shared: %+v", devs)
	}
	got, _ := e.s.Get(ctxOf(op), sh.ID)
	if len(got.GroupIDs) != 1 || got.GroupIDs[0] != sub.ID {
		t.Fatalf("group ids not listed: %+v", got)
	}
	// moving the device out of the group stops sharing it
	nogroup := devices.Optional[uuid.UUID]{Set: true}
	if _, err := e.dev.Update(actx, van.ID, devices.DeviceInput{GroupID: nogroup}); err != nil {
		t.Fatal(err)
	}
	if devs, _ := e.s.PublicView(context.Background(), sh.Token, "192.0.2.10", ""); len(devs) != 1 || devs[0].Name != "Van 2" {
		t.Fatalf("removed member still shared: %+v", devs)
	}
}
