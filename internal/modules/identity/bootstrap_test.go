package identity

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func withLog(buf *syncBuffer) envOpt {
	return func(_ *config.Config, d *Deps) {
		d.Log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
}

// TC-02-001: generated setup token, one-time setup, 409 afterwards.
func TestBootstrapWithGeneratedSetupToken(t *testing.T) {
	var logs syncBuffer
	e := newEnv(t, withLog(&logs))
	if err := e.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.cfg.Server.DataDir, SetupTokenFile)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("setup token file: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("setup token mode %v", st.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	token := strings.TrimSpace(string(raw))
	if len(token) < 24 {
		t.Fatalf("weak token %q", token)
	}
	if n := strings.Count(logs.String(), "initial setup required"); n != 1 {
		t.Fatalf("setup warning logged %d times", n)
	}
	// the log names the token file but never contains the token value
	if strings.Contains(logs.String(), token) {
		t.Fatal("generated setup token logged")
	}
	if !strings.Contains(logs.String(), "setupTokenFile="+path) {
		t.Fatalf("setup token file path not logged: %s", logs.String())
	}
	// restart: same token, no second log line
	if err := e.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Count(logs.String(), "initial setup required") != 1 {
		t.Fatal("setup token logged twice")
	}

	c := e.client()
	var info ServerInfo
	c.expect(http.MethodGet, "/server/info", nil, http.StatusOK).decode(t, &info)
	if !info.SetupRequired || info.Version != "test" || len(info.Languages) != 2 || info.Map["defaultZoom"] == nil {
		t.Fatalf("server info: %+v", info)
	}
	in := SetupInput{SetupToken: "wrong", Email: "root@example.org", Name: "Root", Password: testPassword, TenantName: "Main"}
	c.expect(http.MethodPost, "/setup", in, http.StatusForbidden)
	if e.auditCount("setup.complete", "denied") != 1 {
		t.Fatal("bad setup token not audited")
	}
	in.SetupToken = token
	in.Password = "short"
	c.expect(http.MethodPost, "/setup", in, http.StatusUnprocessableEntity)
	in.Password = testPassword
	var admin User
	c.expect(http.MethodPost, "/setup", in, http.StatusCreated).decode(t, &admin)
	if admin.Role != auth.RoleAdmin || !admin.ServerAdmin || admin.UserLimit != -1 {
		t.Fatalf("first admin: %+v", admin)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("setup token file not removed")
	}
	c.expect(http.MethodPost, "/setup", in, http.StatusConflict)
	c.expect(http.MethodGet, "/server/info", nil, http.StatusOK).decode(t, &info)
	if info.SetupRequired {
		t.Fatal("setup still required")
	}
	if r := c.login("root@example.org", testPassword); r.status != http.StatusOK {
		t.Fatal("first admin cannot log in")
	}
	if e.auditCount("setup.complete", "success") != 1 {
		t.Fatal("setup not audited")
	}
	if err := e.s.BootstrapAdmin(context.Background(), "x@example.org", "x", testPassword, "t"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("CLI bootstrap after setup: %v", err)
	}
	if strings.Contains(logs.String(), testPassword) {
		t.Fatal("password logged")
	}
}

func TestBootstrapConfiguredTokenAndCLI(t *testing.T) {
	var logs syncBuffer
	e := newEnv(t, withLog(&logs), withConfig(func(c *config.Config) {
		c.Security.SetupToken = config.SecretRef{Value: config.Secret("configured-setup-token-value"), Env: "TRACKCORE_SETUP_TOKEN"}
	}))
	if err := e.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.Server.DataDir, SetupTokenFile)); !os.IsNotExist(err) {
		t.Fatal("token file written although a token is configured")
	}
	if strings.Contains(logs.String(), "configured-setup-token-value") {
		t.Fatal("configured token logged")
	}
	if !strings.Contains(logs.String(), "setupTokenEnv=TRACKCORE_SETUP_TOKEN") {
		t.Fatalf("configured token source not logged: %s", logs.String())
	}
	if err := e.s.BootstrapAdmin(context.Background(), "bad", "x", testPassword, "Main"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid CLI bootstrap: %v", err)
	}
	if err := e.s.BootstrapAdmin(context.Background(), "cli@example.org", "CLI Admin", testPassword, "Main"); err != nil {
		t.Fatal(err)
	}
	e.client().expect(http.MethodPost, "/setup", SetupInput{SetupToken: "configured-setup-token-value", Email: "a@example.org",
		Name: "a", Password: testPassword, TenantName: "x"}, http.StatusConflict)
	if r := e.client().login("cli@example.org", testPassword); r.status != http.StatusOK {
		t.Fatal("CLI admin cannot log in")
	}
}

// Self-registration (security.registration) into the default tenant.
func TestSelfRegistration(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "new@example.org", Name: "New", Password: testPassword}, http.StatusForbidden)

	e2 := newEnv(t, withConfig(func(c *config.Config) { c.Security.Registration = true }))
	c = e2.client()
	in := RegisterInput{Email: "new@example.org", Name: "New", Password: testPassword}
	c.expect(http.MethodPost, "/register", in, http.StatusConflict) // setup not done
	ta := e2.tenant("Only")
	e2.user(ta, "existing@example.org")
	var u User
	c.expect(http.MethodPost, "/register", in, http.StatusCreated).decode(t, &u)
	if u.TenantID != ta || u.Role != auth.RoleOperator || u.ServerAdmin {
		t.Fatalf("registered: %+v", u)
	}
	c.expect(http.MethodPost, "/register", in, http.StatusConflict)
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "x", Name: "", Password: "s"}, http.StatusUnprocessableEntity)
	e2.tenant("Second")
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "two@example.org", Name: "Two", Password: testPassword}, http.StatusServiceUnavailable)
	var info ServerInfo
	c.expect(http.MethodGet, "/server/info", nil, http.StatusOK).decode(t, &info)
	if !info.Registration {
		t.Fatal("registration flag")
	}
	// registered users see nothing but themselves
	if ids, all, err := e2.s.Visible(context.Background(), u.Principal(auth.MethodSession), auth.ObjDevice); err != nil || all || len(ids) != 0 {
		t.Fatalf("registered visibility: %v %v %v", ids, all, err)
	}
}

// TC-02-010: tenant administration by server admins; suspension blocks logins.
func TestTenantAdministration(t *testing.T) {
	e := newEnv(t)
	home := e.tenant("Home")
	e.user(home, "root@example.org", role(auth.RoleAdmin), serverAdmin())
	e.user(home, "admin@example.org", role(auth.RoleAdmin))
	sa := e.loggedIn("root@example.org")

	sa.expect(http.MethodPost, "/tenants", map[string]any{"name": ""}, http.StatusUnprocessableEntity)
	sa.expect(http.MethodPost, "/tenants", map[string]any{"name": "X", "status": "deleted"}, http.StatusUnprocessableEntity)
	var tn Tenant
	sa.expect(http.MethodPost, "/tenants", map[string]any{"name": "Customer", "attributes": map[string]any{"plan": "pro"},
		"admin": map[string]any{"email": "boss@example.org", "name": "Boss", "password": testPassword}}, http.StatusCreated).decode(t, &tn)
	if tn.Status != TenantActive || tn.Attributes["plan"] != "pro" {
		t.Fatalf("tenant: %+v", tn)
	}
	boss := e.loggedIn("boss@example.org")
	var me SessionInfo
	boss.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &me)
	if me.User.TenantID != tn.ID || me.User.Role != auth.RoleAdmin {
		t.Fatalf("tenant admin: %+v", me.User)
	}
	var list struct{ Items []Tenant }
	sa.expect(http.MethodGet, "/tenants?q=cust", nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 1 {
		t.Fatalf("tenant search: %d", len(list.Items))
	}
	sa.expect(http.MethodGet, "/tenants/"+tn.ID.String(), nil, http.StatusOK)
	sa.expect(http.MethodGet, "/tenants/"+uuid.NewString(), nil, http.StatusNotFound)

	e.drain()
	sa.expect(http.MethodPut, "/tenants/"+tn.ID.String(), map[string]any{"status": "suspended"}, http.StatusOK)
	e.expectEvent(contracts.TopicSessionRevoked, nil)
	boss.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if r := e.client().login("boss@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatalf("login into suspended tenant: %d", r.status)
	}
	sa.expect(http.MethodPut, "/tenants/"+tn.ID.String(), map[string]any{"status": "active", "name": "Customer Inc"}, http.StatusOK)
	e.loggedIn("boss@example.org")
	sa.expect(http.MethodPut, "/tenants/"+home.String(), map[string]any{"status": "suspended"}, http.StatusForbidden)
	sa.expect(http.MethodDelete, "/tenants/"+home.String(), nil, http.StatusForbidden)
	sa.expect(http.MethodPut, "/tenants/"+tn.ID.String(), map[string]any{"admin": map[string]any{}}, http.StatusUnprocessableEntity)

	// non-server-admins are refused
	a := e.loggedIn("admin@example.org")
	a.expect(http.MethodGet, "/tenants", nil, http.StatusForbidden)
	a.expect(http.MethodPost, "/tenants", map[string]any{"name": "evil"}, http.StatusForbidden)

	sa.expect(http.MethodDelete, "/tenants/"+tn.ID.String(), nil, http.StatusNoContent)
	sa.expect(http.MethodDelete, "/tenants/"+tn.ID.String(), nil, http.StatusNotFound)
	if r := e.client().login("boss@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatal("deleted tenant user can log in")
	}
	for _, a := range []string{"tenant.create", "tenant.update", "tenant.delete"} {
		if e.auditCount(a, "success") == 0 {
			t.Fatalf("%s not audited", a)
		}
	}
}

// Module manifest, link provider and job wiring.
func TestModuleManifestAndProviders(t *testing.T) {
	e := newEnv(t)
	man := e.m.Manifest()
	if man.ID != "identity" || !man.Required || len(man.Dependencies) != 1 || man.Dependencies[0] != "platform" || len(man.OwnedTables) == 0 {
		t.Fatalf("manifest: %+v", man)
	}
	links := e.m.Links()
	if len(links) != len(auth.AllObjectTypes) {
		t.Fatalf("links: %d", len(links))
	}
	for _, typ := range auth.AllObjectTypes {
		h, ok := links[auth.LinkKey{Owner: auth.ObjUser, Property: typ}]
		if !ok || h.List == nil || h.ListOwners == nil {
			t.Fatalf("missing or incomplete user->%s", typ)
		}
	}
	jobs := e.m.Jobs()
	if len(jobs) != 1 || jobs[0].Name != "identity.cleanup" {
		t.Fatalf("jobs: %+v", jobs)
	}
	if err := jobs[0].Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Default tenant resolution for self-registration / OIDC auto-provisioning.
func TestDefaultTenantResolution(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) { c.Security.Registration = true }))
	first := e.tenant("First")
	e.user(first, "existing@example.org")
	second := e.tenant("Customer")
	c := e.client()
	reg := func(email string, status int) User {
		t.Helper()
		var u User
		r := c.expect(http.MethodPost, "/register", RegisterInput{Email: email, Name: "N", Password: testPassword}, status)
		if status == http.StatusCreated {
			r.decode(t, &u)
		}
		return u
	}
	// two tenants and nothing configured: no default
	reg("a@example.org", http.StatusServiceUnavailable)
	// by (case-insensitive) name via tracking.defaultTenant
	e.s.cfg.Tracking.DefaultTenant = "customer"
	if u := reg("b@example.org", http.StatusCreated); u.TenantID != second {
		t.Fatalf("by name: %v", u.TenantID)
	}
	// oidc.defaultTenant (UUID) takes precedence
	e.s.cfg.OIDC.DefaultTenant = first.String()
	if u := reg("c@example.org", http.StatusCreated); u.TenantID != first {
		t.Fatalf("by id: %v", u.TenantID)
	}
	e.s.cfg.OIDC.DefaultTenant = uuid.NewString()
	reg("d@example.org", http.StatusServiceUnavailable)
	// security.registrationTenant takes precedence over everything
	e.s.cfg.Security.RegistrationTenant = "Customer"
	if u := reg("r@example.org", http.StatusCreated); u.TenantID != second {
		t.Fatalf("registrationTenant: %v", u.TenantID)
	}
	e.s.cfg.Security.RegistrationTenant = ""
	e.s.cfg.OIDC.DefaultTenant = ""
	e.db.Exec(t, `UPDATE tenants SET status='suspended' WHERE id=$1`, second)
	reg("e@example.org", http.StatusServiceUnavailable)
}
