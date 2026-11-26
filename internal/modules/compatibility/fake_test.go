package compatibility

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/httpx"
)

// ---------------------------------------------------------------- in-memory legacy ids

type memResolver struct {
	mu  sync.Mutex
	fwd map[uuid.UUID]map[Kind]map[int64]uuid.UUID
	rev map[uuid.UUID]map[Kind]map[uuid.UUID]int64
}

func newMemResolver() *memResolver {
	return &memResolver{fwd: map[uuid.UUID]map[Kind]map[int64]uuid.UUID{}, rev: map[uuid.UUID]map[Kind]map[uuid.UUID]int64{}}
}

func (m *memResolver) add(tenant uuid.UUID, k Kind, legacy int64, id uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fwd[tenant] == nil {
		m.fwd[tenant] = map[Kind]map[int64]uuid.UUID{}
		m.rev[tenant] = map[Kind]map[uuid.UUID]int64{}
	}
	if m.fwd[tenant][k] == nil {
		m.fwd[tenant][k] = map[int64]uuid.UUID{}
		m.rev[tenant][k] = map[uuid.UUID]int64{}
	}
	m.fwd[tenant][k][legacy] = id
	m.rev[tenant][k][id] = legacy
}

func (m *memResolver) uuidOf(_ context.Context, tenant uuid.UUID, k Kind, legacy int64) (uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.fwd[tenant][k][legacy]; ok {
		return id, nil
	}
	return uuid.Nil, errUnknownID
}

func (m *memResolver) legacyOf(_ context.Context, tenant uuid.UUID, k Kind, ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uuid.UUID]int64{}
	for _, id := range ids {
		if l, ok := m.rev[tenant][k][id]; ok {
			out[id] = l
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- authenticator

type fakeUser struct {
	p        *auth.Principal
	password string
	totp     string
}

type fakeAuth struct {
	mu       sync.Mutex
	users    map[string]*fakeUser // email
	sessions map[string]*auth.Principal
	tokens   map[string]*auth.Principal
	n        int
	logins   int
}

func newFakeAuth() *fakeAuth {
	return &fakeAuth{users: map[string]*fakeUser{}, sessions: map[string]*auth.Principal{}, tokens: map[string]*auth.Principal{}}
}

func (a *fakeAuth) Authenticate(r *http.Request) (*auth.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := r.Header.Get("Authorization"); h != "" {
		s, tok, _ := strings.Cut(h, " ")
		if !strings.EqualFold(s, "bearer") {
			return nil, httpx.ErrUnauthenticated
		}
		if p, ok := a.tokens[tok]; ok {
			return p, nil
		}
		return nil, httpx.ErrUnauthenticated
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if p, ok := a.sessions[c.Value]; ok {
			return p, nil
		}
		return nil, httpx.ErrUnauthenticated
	}
	if t := r.URL.Query().Get("token"); t != "" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if p, ok := a.tokens[t]; ok {
			return p, nil
		}
	}
	return nil, httpx.ErrUnauthenticated
}

func (a *fakeAuth) Middleware(next http.Handler) http.Handler { return next }
func (a *fakeAuth) Optional(next http.Handler) http.Handler   { return next }

func (a *fakeAuth) newSession(w http.ResponseWriter, p *auth.Principal) {
	a.n++
	id := fmt.Sprintf("sess-%d", a.n)
	cp := *p
	cp.Method, cp.SessionID = auth.MethodSession, id
	a.sessions[id] = &cp
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: id, Path: "/", HttpOnly: true})
}

func (a *fakeAuth) Login(w http.ResponseWriter, _ *http.Request, email, password, totp string) (*auth.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logins++
	u, ok := a.users[strings.ToLower(email)]
	if !ok || u.password != password {
		return nil, &httpx.Error{Status: 401, Code: "invalid_credentials", Message: "invalid email or password"}
	}
	if u.totp != "" && totp != u.totp {
		return nil, &httpx.Error{Status: 401, Code: "totp_required", Message: "one-time code required"}
	}
	a.newSession(w, u.p)
	return a.sessions[fmt.Sprintf("sess-%d", a.n)], nil
}

func (a *fakeAuth) LoginToken(w http.ResponseWriter, _ *http.Request, token string) (*auth.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.tokens[token]
	if !ok {
		return nil, httpx.ErrUnauthenticated
	}
	a.newSession(w, p)
	return a.sessions[fmt.Sprintf("sess-%d", a.n)], nil
}

func (a *fakeAuth) Logout(w http.ResponseWriter, r *http.Request) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, err := r.Cookie(sessionCookieName); err == nil {
		delete(a.sessions, c.Value)
	}
	return nil
}

func (a *fakeAuth) Revalidate(_ context.Context, p *auth.Principal) (*auth.Principal, error) {
	return p, nil
}

// ---------------------------------------------------------------- fake native API

type nativeCall struct {
	Method, Path string
	Query        map[string][]string
	Body         []byte
	Header       http.Header
	Principal    *auth.Principal
}

// fakeNative emulates the native /api/v1 handler: generic collections with
// legacy ids registered in the resolver, plus per-route overrides.
type fakeNative struct {
	t      *testing.T
	tenant uuid.UUID
	res    *memResolver
	mu     sync.Mutex
	calls  []nativeCall
	colls  map[string]map[uuid.UUID]obj
	next   int64
	router chi.Router
	kinds  map[string]Kind
}

func newFakeNative(t *testing.T, tenant uuid.UUID, res *memResolver) *fakeNative {
	f := &fakeNative{t: t, tenant: tenant, res: res, colls: map[string]map[uuid.UUID]obj{}, next: 100,
		kinds: map[string]Kind{"/devices": KindDevice, "/groups": KindGroup, "/users": KindUser, "/geofences": KindGeofence,
			"/calendars": KindCalendar, "/attributes/computed": KindAttribute, "/drivers": KindDriver,
			"/maintenance": KindMaintenance, "/orders": KindOrder, "/notifications": KindNotification,
			"/commands/saved": KindCommand}}
	f.router = chi.NewRouter()
	return f
}

// on registers an override route.
func (f *fakeNative) on(method, pattern string, h func(r *http.Request, body obj) (int, any)) {
	f.router.MethodFunc(method, pattern, func(w http.ResponseWriter, r *http.Request) {
		var body obj
		b, _ := io.ReadAll(r.Body)
		if len(b) > 0 {
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.UseNumber()
			_ = dec.Decode(&body)
		}
		st, v := h(r, body)
		if st == http.StatusNoContent {
			w.WriteHeader(st)
			return
		}
		if e, ok := v.(error); ok {
			httpx.WriteError(w, r, e)
			return
		}
		if raw, ok := v.(rawBody); ok {
			w.Header().Set("Content-Type", raw.contentType)
			w.WriteHeader(st)
			_, _ = w.Write(raw.data)
			return
		}
		httpx.JSON(w, st, v)
	})
}

// put stores an object in a collection (and registers its legacy id).
func (f *fakeNative) put(coll string, legacy int64, o obj) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuidOf(o["id"])
	if id == uuid.Nil {
		id = uuid.New()
	}
	o["id"], o["legacyId"] = id.String(), legacy
	if f.colls[coll] == nil {
		f.colls[coll] = map[uuid.UUID]obj{}
	}
	f.colls[coll][id] = o
	if k, ok := f.kinds[coll]; ok {
		f.res.add(f.tenant, k, legacy, id)
	}
	return id
}

func (f *fakeNative) get(coll string, id uuid.UUID) obj {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.colls[coll][id]
}

func (f *fakeNative) last(method, prefix string) *nativeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		c := f.calls[i]
		if c.Method == method && strings.HasPrefix(c.Path, prefix) {
			return &c
		}
	}
	return nil
}

func (f *fakeNative) reset() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

func (f *fakeNative) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	p, _ := auth.FromContext(r.Context())
	f.mu.Lock()
	f.calls = append(f.calls, nativeCall{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: b, Header: r.Header.Clone(), Principal: p})
	f.mu.Unlock()
	// overrides first
	rctx := chi.NewRouteContext()
	if f.router.Match(rctx, r.Method, r.URL.Path) {
		f.router.ServeHTTP(w, r)
		return
	}
	if p == nil && !strings.HasPrefix(r.URL.Path, "/server/info") {
		httpx.WriteError(w, r, httpx.ErrUnauthenticated)
		return
	}
	f.generic(w, r, b)
}

func (f *fakeNative) collection(path string) (string, string) {
	for c := range f.kinds {
		if path == c {
			return c, ""
		}
		if strings.HasPrefix(path, c+"/") {
			return c, strings.TrimPrefix(path, c+"/")
		}
	}
	return "", ""
}

func (f *fakeNative) generic(w http.ResponseWriter, r *http.Request, b []byte) {
	coll, rest := f.collection(r.URL.Path)
	if coll == "" {
		httpx.WriteError(w, r, httpx.NotFound("route"))
		return
	}
	var body obj
	if len(b) > 0 {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			httpx.WriteError(w, r, httpx.BadRequest("malformed JSON"))
			return
		}
	}
	switch {
	case rest == "" && r.Method == http.MethodGet:
		f.mu.Lock()
		items := []obj{}
		ids := map[string]bool{}
		for _, v := range r.URL.Query()["id"] {
			ids[v] = true
		}
		for _, o := range f.colls[coll] {
			if len(ids) > 0 && !ids[strOf(o["id"])] {
				continue
			}
			items = append(items, copyMap(o))
		}
		f.mu.Unlock()
		httpx.OK(w, httpx.NewList(items, ""))
	case rest == "" && r.Method == http.MethodPost:
		if body == nil {
			body = obj{}
		}
		f.mu.Lock()
		f.next++
		leg := f.next
		f.mu.Unlock()
		if _, ok := body["attributes"]; !ok {
			body["attributes"] = obj{}
		}
		f.put(coll, leg, body)
		httpx.Created(w, body)
	default:
		id, err := uuid.Parse(rest)
		if err != nil {
			httpx.WriteError(w, r, httpx.NotFound("object"))
			return
		}
		o := f.get(coll, id)
		if o == nil {
			httpx.WriteError(w, r, httpx.NotFound("object"))
			return
		}
		switch r.Method {
		case http.MethodGet:
			httpx.OK(w, o)
		case http.MethodPut, http.MethodPatch:
			f.mu.Lock()
			for k, v := range body {
				o[k] = v
			}
			f.mu.Unlock()
			httpx.OK(w, o)
		case http.MethodDelete:
			f.mu.Lock()
			delete(f.colls[coll], id)
			f.mu.Unlock()
			httpx.NoContent(w)
		}
	}
}

// ---------------------------------------------------------------- harness

type harness struct {
	t      *testing.T
	m      *Module
	srv    *httptest.Server
	nat    *fakeNative
	auth   *fakeAuth
	res    *memResolver
	tenant uuid.UUID
	admin  *auth.Principal
	user   *auth.Principal
	// fixture ids
	dev, grp, cal, geo, drv, mnt, cmd, ntf, ord, attr, evt uuid.UUID
	uAdmin, uUser                                          uuid.UUID
}

const (
	adminToken = "tct_admin"
	userToken  = "tct_user"
)

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, tenant: uuid.New(), res: newMemResolver(), auth: newFakeAuth()}
	h.uAdmin, h.uUser = uuid.New(), uuid.New()
	h.admin = &auth.Principal{UserID: h.uAdmin, TenantID: h.tenant, Email: "admin@example.com", Name: "Admin", Role: auth.RoleAdmin,
		ServerAdmin: true, DeviceLimit: -1, UserLimit: -1, Method: auth.MethodToken, TokenID: uuid.New()}
	h.user = &auth.Principal{UserID: h.uUser, TenantID: h.tenant, Email: "user@example.com", Name: "User", Role: auth.RoleOperator,
		DeviceLimit: -1, Method: auth.MethodToken, TokenID: uuid.New()}
	h.auth.users["admin@example.com"] = &fakeUser{p: h.admin, password: "secret-pass"}
	h.auth.users["user@example.com"] = &fakeUser{p: h.user, password: "user-pass", totp: "123456"}
	h.auth.tokens[adminToken] = h.admin
	h.auth.tokens[userToken] = h.user
	h.nat = newFakeNative(t, h.tenant, h.res)
	cfg := config.Default()
	cfg.Server.EnableTraccarAPI = true
	h.m = New(Deps{Auth: h.auth, Config: cfg, Version: "test", KeepAlive: time.Hour,
		CSRFToken: func(_ context.Context, p *auth.Principal) (string, error) { return "csrf-" + p.SessionID, nil }})
	h.m.ids = h.res
	h.m.SetNative(h.nat)
	r := chi.NewRouter()
	h.m.RootRoutes(r)
	h.srv = httptest.NewServer(r)
	t.Cleanup(h.srv.Close)
	h.seed()
	return h
}

func (h *harness) seed() {
	n := h.nat
	h.nat.put("/users", 1, obj{"id": h.uAdmin.String(), "email": "admin@example.com", "name": "Admin", "role": "admin",
		"serverAdmin": true, "deviceLimit": -1, "userLimit": -1, "attributes": obj{"traccar.zoom": 12}, "preferences": obj{"speedUnit": "kn", "mapLayer": "osm"}})
	h.nat.put("/users", 2, obj{"id": h.uUser.String(), "email": "user@example.com", "name": "User", "role": "operator", "attributes": obj{}, "preferences": obj{}})
	h.grp = n.put("/groups", 20, obj{"name": "Fleet", "parentId": nil, "attributes": obj{}})
	h.cal = n.put("/calendars", 30, obj{"name": "Work", "data": "BEGIN:VCALENDAR\r\nEND:VCALENDAR", "attributes": obj{}})
	h.dev = n.put("/devices", 10, obj{"uniqueId": "123456789012345", "name": "Truck", "groupId": h.grp.String(), "calendarId": nil,
		"status": "online", "lastUpdate": "2026-01-02T03:04:05.678Z", "phone": "", "model": "FMB920", "contact": "", "category": "truck",
		"disabled": false, "attributes": obj{"speedLimit": 25.0}})
	h.geo = n.put("/geofences", 40, obj{"name": "Depot", "description": "", "type": "circle", "area": "CIRCLE (52.1 13.4, 500)",
		"calendarId": h.cal.String(), "speedLimit": 10.0, "attributes": obj{}})
	h.drv = n.put("/drivers", 50, obj{"name": "Alice", "uniqueId": "RFID1", "attributes": obj{}})
	h.mnt = n.put("/maintenance", 60, obj{"name": "Oil", "type": "totalDistance", "start": 0, "period": 10000, "attributes": obj{}})
	h.cmd = n.put("/commands/saved", 70, obj{"description": "Reboot", "type": "custom", "textChannel": false, "attributes": obj{"data": "RESET"}})
	h.ntf = n.put("/notifications", 80, obj{"type": "geofenceEnter", "always": true, "description": "", "calendarId": nil,
		"channels": []any{"web", "mail"}, "commandId": nil, "attributes": obj{}})
	h.ord = n.put("/orders", 90, obj{"uniqueId": "ORD-1", "description": "Parcel", "fromAddress": "A", "toAddress": "B", "attributes": obj{}})
	h.attr = n.put("/attributes/computed", 95, obj{"description": "Fast", "attribute": "fast", "expression": "speed > 10.0", "type": "boolean", "priority": 0})
	h.evt = uuid.New()
	h.res.add(h.tenant, KindEvent, 500, h.evt)
	h.nat.reset()
}

// do performs an upstream request with the admin token (or as given).
func (h *harness) do(method, path string, body any, hdr ...string) (*http.Response, []byte) {
	h.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case string:
		rd, ct = strings.NewReader(b), "application/x-www-form-urlencoded"
	default:
		enc, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(enc), "application/json"
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	tok := adminToken
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "token" {
			tok = hdr[i+1]
			continue
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	if tok != "" && req.Header.Get("Authorization") == "" && req.Header.Get("Cookie") == "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func decodeJSON(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return v
}

func asObj(t *testing.T, b []byte) obj {
	t.Helper()
	o, ok := decodeJSON(t, b).(map[string]any)
	if !ok {
		t.Fatalf("not an object: %s", b)
	}
	return o
}

func asList(t *testing.T, b []byte) []obj {
	t.Helper()
	l, ok := decodeJSON(t, b).([]any)
	if !ok {
		t.Fatalf("not a list: %s", b)
	}
	out := make([]obj, 0, len(l))
	for _, e := range l {
		out = append(out, mapOf(e))
	}
	return out
}

func bodyOf(t *testing.T, c *nativeCall) obj {
	t.Helper()
	if c == nil {
		t.Fatal("native call not made")
	}
	var o obj
	dec := json.NewDecoder(bytes.NewReader(c.Body))
	dec.UseNumber()
	if err := dec.Decode(&o); err != nil {
		t.Fatalf("native body %q: %v", c.Body, err)
	}
	return o
}
