package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
)

// fakeSettings is a contracts.Settings backed by a map of JSON values.
type fakeSettings map[string]any

func (f fakeSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	v, ok := f[key]
	if !ok {
		return false, nil
	}
	b, _ := json.Marshal(v)
	return true, json.Unmarshal(b, dst)
}

func (f fakeSettings) All(context.Context) (map[string]any, error) { return f, nil }

func withSettings(s fakeSettings) envOpt { return func(_ *config.Config, d *Deps) { d.Settings = s } }

// Admin settings (registration, registration.defaultRole/tenantId,
// limits.deviceLimit/userLimit) override the static configuration.
func TestRegistrationAndQuotaSettings(t *testing.T) {
	// registration enabled only through the admin setting
	st := fakeSettings{"registration": true, "registration.defaultRole": "viewer", "limits.deviceLimit": 3}
	e := newEnv(t, withSettings(st))
	ta := e.tenant("Only")
	e.user(ta, "existing@example.org")
	c := e.client()
	var info ServerInfo
	c.expect(http.MethodGet, "/server/info", nil, http.StatusOK).decode(t, &info)
	if !info.Registration {
		t.Fatal("registration setting not reflected in server info")
	}
	var u User
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "v@example.org", Name: "V", Password: testPassword}, http.StatusCreated).decode(t, &u)
	if u.Role != auth.RoleViewer || u.DeviceLimit != 3 || u.UserLimit != 0 {
		t.Fatalf("registered with %s deviceLimit=%d userLimit=%d", u.Role, u.DeviceLimit, u.UserLimit)
	}

	// a stored "admin" role is never granted by self-registration
	st["registration.defaultRole"] = "admin"
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "a@example.org", Name: "A", Password: testPassword}, http.StatusCreated).decode(t, &u)
	if u.Role != auth.RoleOperator {
		t.Fatalf("admin role leaked through registration: %s", u.Role)
	}

	// manager self-registration gets limits.userLimit
	st["registration.defaultRole"], st["limits.userLimit"] = "manager", 2
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "m@example.org", Name: "M", Password: testPassword}, http.StatusCreated).decode(t, &u)
	if u.Role != auth.RoleManager || u.UserLimit != 2 || u.DeviceLimit != 3 {
		t.Fatalf("manager registration: %+v", u)
	}

	// disabling via the setting closes registration
	st["registration"] = false
	c.expect(http.MethodPost, "/register", RegisterInput{Email: "x@example.org", Name: "X", Password: testPassword}, http.StatusForbidden)

	// admin-created accounts without explicit quotas use the defaults
	s := e.s
	admin := e.user(ta, "boss@example.org", role(auth.RoleAdmin)).Principal(auth.MethodSession)
	mgr, err := s.CreateUser(auth.WithPrincipal(context.Background(), admin), UserInput{
		Email: Some("mgr@example.org"), Name: Some("Mgr"), Role: Some(auth.RoleManager), Password: Some(testPassword)})
	if err != nil {
		t.Fatal(err)
	}
	if mgr.UserLimit != 2 || mgr.DeviceLimit != 3 {
		t.Fatalf("admin-created manager quotas: userLimit=%d deviceLimit=%d", mgr.UserLimit, mgr.DeviceLimit)
	}

	// GET /users/defaults exposes the defaults to tenant administrators (user form prefill)
	d, err := s.UserDefaults(auth.WithPrincipal(context.Background(), admin))
	if err != nil || d.DeviceLimit != 3 || d.UserLimit != 2 {
		t.Fatalf("user defaults: %+v %v", d, err)
	}
	ac := e.client()
	if r := ac.login("boss@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("admin login: %d", r.status)
	}
	var got UserDefaults
	ac.expect(http.MethodGet, "/users/defaults", nil, http.StatusOK).decode(t, &got)
	if got != (UserDefaults{DeviceLimit: 3, UserLimit: 2}) {
		t.Fatalf("GET /users/defaults: %+v", got)
	}
	// managers and other roles may not set quotas, so they do not read the defaults
	mc := e.client()
	e.user(ta, "mgr2@example.org", role(auth.RoleManager))
	if r := mc.login("mgr2@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("manager login: %d", r.status)
	}
	mc.expect(http.MethodGet, "/users/defaults", nil, http.StatusForbidden)
	e.client().expect(http.MethodGet, "/users/defaults", nil, http.StatusUnauthorized)
	if _, err := s.UserDefaults(context.Background()); err == nil {
		t.Fatal("unauthenticated user defaults")
	}
}

// Without a settings store the historical defaults apply.
func TestQuotaDefaultsWithoutSettings(t *testing.T) {
	e := newEnv(t)
	for _, tc := range []struct {
		role       auth.Role
		dev, users int
	}{{auth.RoleAdmin, -1, -1}, {auth.RoleManager, -1, -1}, {auth.RoleOperator, -1, 0}, {auth.RoleViewer, -1, 0}} {
		d, u := e.s.quotasFor(context.Background(), tc.role)
		if d != tc.dev || u != tc.users {
			t.Errorf("%s: got %d/%d want %d/%d", tc.role, d, u, tc.dev, tc.users)
		}
	}
	if r := e.s.registrationRole(context.Background()); r != auth.RoleOperator {
		t.Errorf("default registration role %s", r)
	}
}
