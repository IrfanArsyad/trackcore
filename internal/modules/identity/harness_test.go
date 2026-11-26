package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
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
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/testutil/pgtest"
)

const testPassword = "correct-horse-battery"

// clock is a controllable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// fakeMailer records outbound mail.
type fakeMailer struct {
	mu    sync.Mutex
	mails []contracts.Mail
	err   error
}

func (m *fakeMailer) SendMail(_ context.Context, mail contracts.Mail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mails = append(m.mails, mail)
	return m.err
}

func (m *fakeMailer) last() (contracts.Mail, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.mails) == 0 {
		return contracts.Mail{}, 0
	}
	return m.mails[len(m.mails)-1], len(m.mails)
}

// fakeDevices is a minimal contracts.DeviceDirectory (devices + nested groups).
type fakeDevices struct {
	mu      sync.Mutex
	devices map[uuid.UUID]contracts.DeviceInfo
	parents map[uuid.UUID]*uuid.UUID // group -> parent
	groupT  map[uuid.UUID]uuid.UUID  // group -> tenant
}

func newFakeDevices() *fakeDevices {
	return &fakeDevices{devices: map[uuid.UUID]contracts.DeviceInfo{}, parents: map[uuid.UUID]*uuid.UUID{}, groupT: map[uuid.UUID]uuid.UUID{}}
}

func (f *fakeDevices) group(tenant uuid.UUID, parent *uuid.UUID) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.parents[id], f.groupT[id] = parent, tenant
	return id
}

func (f *fakeDevices) device(tenant uuid.UUID, group *uuid.UUID) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.devices[id] = contracts.DeviceInfo{ID: id, TenantID: tenant, Name: "dev", GroupID: group, Attributes: map[string]any{}}
	return id
}

var errFake = errors.New("not provided by fake")

func (f *fakeDevices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[id]
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return d, nil
}

func (f *fakeDevices) GroupAncestors(_ context.Context, tenant, id uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	cur := &id
	for cur != nil && !seen[*cur] {
		t, ok := f.groupT[*cur]
		if !ok || t != tenant {
			break
		}
		seen[*cur] = true
		out = append(out, *cur)
		cur = f.parents[*cur]
	}
	return out, nil
}

func (f *fakeDevices) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errFake
}
func (f *fakeDevices) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errFake
}
func (f *fakeDevices) ListAll(context.Context, uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errFake
}
func (f *fakeDevices) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
	return nil, errFake
}
func (f *fakeDevices) DevicesInGroups(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errFake
}
func (f *fakeDevices) SetStatus(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errFake
}
func (f *fakeDevices) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errFake
}
func (f *fakeDevices) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errFake
}

// deviceAccess is a DeviceAccess backed by the identity graph (the devices
// module does the same with nested groups).
type deviceAccess struct{ s *Service }

func (d deviceAccess) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return d.s.CanRead(ctx, p, auth.ObjDevice, id)
}
func (d deviceAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return d.s.CanWrite(ctx, p, auth.ObjDevice, id)
}
func (d deviceAccess) VisibleDevices(ctx context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	return d.s.Visible(ctx, p, auth.ObjDevice)
}

type env struct {
	t     *testing.T
	db    *pgtest.DB
	cfg   config.Config
	s     *Service
	m     *Module
	clock *clock
	bus   *eventbus.Bus
	sub   *eventbus.Subscription
	mail  *fakeMailer
	dev   *fakeDevices
	links *auth.Links
	srv   *httptest.Server
}

func testConfig(t *testing.T) config.Config {
	cfg := config.Default()
	cfg.Security.Argon2Memory, cfg.Security.Argon2Time, cfg.Security.Argon2Threads = 1024, 1, 1
	cfg.Security.SecureCookies = false
	cfg.Server.DataDir = t.TempDir()
	cfg.Egress.AllowPrivate = true
	return cfg
}

type envOpt func(*config.Config, *Deps)

func withConfig(f func(*config.Config)) envOpt { return func(c *config.Config, _ *Deps) { f(c) } }
func withoutMailer() envOpt                    { return func(_ *config.Config, d *Deps) { d.Mailer = nil } }

func newEnv(t *testing.T, opts ...envOpt) *env {
	t.Helper()
	db := pgtest.New(t)
	e := &env{t: t, db: db, clock: &clock{t: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}, bus: eventbus.NewBus(),
		mail: &fakeMailer{}, dev: newFakeDevices(), links: auth.NewLinks()}
	var handler http.Handler = http.NotFoundHandler()
	var hmu sync.RWMutex
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hmu.RLock()
		h := handler
		hmu.RUnlock()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(e.srv.Close)
	e.sub = e.bus.Subscribe(4096, "*")
	e.cfg = testConfig(t)
	d := Deps{DB: db.DB, Bus: e.bus, Links: e.links, Mailer: e.mail, Now: e.clock.Now, Version: "test"}
	for _, o := range opts {
		o(&e.cfg, &d)
	}
	d.Config = e.cfg
	e.m = New(d)
	e.s = e.m.Service
	// generous limiters for functional tests; limiter behaviour is tested separately
	e.s.limLogin = httpx.NewKeyedLimiter(1000, 1000, 1000, time.Minute)
	e.s.limPublic = httpx.NewKeyedLimiter(1000, 1000, 1000, time.Minute)
	e.s.limStrict = httpx.NewKeyedLimiter(1000, 1000, 1000, time.Minute)
	for k, h := range e.m.Links() {
		e.links.Register(k, h)
	}
	e.s.SetDeviceDirectory(e.dev)
	e.s.SetDeviceAccess(deviceAccess{e.s})
	hmu.Lock()
	handler = e.router()
	hmu.Unlock()
	return e
}

func (e *env) router() http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.RequestIDMiddleware, httpx.ClientIPMiddleware([]string{"127.0.0.1", "::1"}))
	r.Route("/api/v1", func(r chi.Router) {
		r.Group(func(r chi.Router) { e.m.PublicRoutes(r) })
		r.Group(func(r chi.Router) {
			r.Use(e.s.Middleware)
			e.m.Routes(r)
			r.Get("/probe", probe)
			r.Post("/probe", probe)
		})
		r.Group(func(r chi.Router) {
			r.Use(e.s.Optional)
			r.Get("/optional", probe)
			r.Post("/optional", probe)
		})
	})
	return r
}

func probe(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		httpx.OK(w, map[string]any{"anonymous": true})
		return
	}
	httpx.OK(w, p)
}

// ------------------------------------------------------------ fixtures

func (e *env) tenant(name string) uuid.UUID { return e.db.Tenant(e.t, name) }

type userOpt func(*User)

func role(r auth.Role) userOpt { return func(u *User) { u.Role = r } }
func serverAdmin() userOpt     { return func(u *User) { u.ServerAdmin = true } }

// user inserts an account with testPassword.
func (e *env) user(tenant uuid.UUID, email string, opts ...userOpt) *User {
	e.t.Helper()
	hash, err := e.s.hasher.Hash(testPassword)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &User{TenantID: tenant, Email: email, Name: strings.Split(email, "@")[0], Role: auth.RoleOperator, DeviceLimit: -1,
		Attributes: map[string]any{}, passwordHash: hash}
	for _, o := range opts {
		o(u)
	}
	if u.Role == auth.RoleAdmin || u.Role == auth.RoleManager {
		u.UserLimit = -1
	}
	var created *User
	err = e.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		created, err = e.s.repo.insertUser(context.Background(), tx, u)
		return err
	})
	if err != nil {
		e.t.Fatalf("insert user: %v", err)
	}
	return created
}

// link inserts a raw user→object link.
func (e *env) link(tenant, user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	e.t.Helper()
	err := e.db.Tx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		_, err := e.s.repo.insertLink(context.Background(), tx, tenant, user, t, id)
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// ctx returns a request context for the user's principal.
func ctxFor(u *User) context.Context {
	p := u.Principal(auth.MethodSession)
	return auth.WithPrincipal(context.Background(), p)
}

// count runs a count query in system scope.
func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), q, args...).Scan(&n)
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) auditCount(action, outcome string) int {
	e.t.Helper()
	var n int
	err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action=$1 AND outcome=$2`, action, outcome).Scan(&n)
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// drain discards buffered bus events.
func (e *env) drain() {
	for {
		select {
		case <-e.sub.C:
		default:
			return
		}
	}
}

// expectEvent waits for an event of topic satisfying match.
func (e *env) expectEvent(topic string, match func(eventbus.Envelope) bool) eventbus.Envelope {
	e.t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case env := <-e.sub.C:
			if env.Type == topic && (match == nil || match(env)) {
				return env
			}
		case <-deadline:
			e.t.Fatalf("event %s not published", topic)
			return eventbus.Envelope{}
		}
	}
}

// ------------------------------------------------------------ HTTP client

type client struct {
	e      *env
	hc     *http.Client
	csrf   string
	bearer string
	header http.Header
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}, header: http.Header{}}
}

type resp struct {
	status int
	body   []byte
	h      http.Header
}

func (r resp) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
}

func (r resp) code() string {
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.body, &env)
	return env.Error.Code
}

func (c *client) do(method, path string, body any) resp {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		if s, ok := body.(string); ok {
			rd = strings.NewReader(s)
		} else {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
	}
	url := path
	if !strings.HasPrefix(path, "http") {
		url = c.e.srv.URL + "/api/v1" + path
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		c.e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" && isUnsafe(method) {
		req.Header.Set(CSRFHeader, c.csrf)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	for k, v := range c.header {
		req.Header[k] = v
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, body: b, h: res.Header}
}

// expect performs a request and asserts the status.
func (c *client) expect(method, path string, body any, status int) resp {
	c.e.t.Helper()
	r := c.do(method, path, body)
	if r.status != status {
		c.e.t.Fatalf("%s %s: want %d, got %d: %s", method, path, status, r.status, r.body)
	}
	return r
}

// login performs a password login and stores the CSRF token.
func (c *client) login(email, password string) resp {
	c.e.t.Helper()
	r := c.do(http.MethodPost, "/session", LoginInput{Email: email, Password: password})
	if r.status == http.StatusOK {
		var info SessionInfo
		r.decode(c.e.t, &info)
		c.csrf = info.CSRFToken
	}
	return r
}

func (e *env) loggedIn(email string) *client {
	e.t.Helper()
	c := e.client()
	if r := c.login(email, testPassword); r.status != http.StatusOK {
		e.t.Fatalf("login %s: %d %s", email, r.status, r.body)
	}
	return c
}

func (c *client) sessionCookie() string {
	for _, ck := range c.hc.Jar.Cookies(mustURL(c.e.srv.URL + "/")) {
		if ck.Name == CookieName {
			return ck.Value
		}
	}
	return ""
}
