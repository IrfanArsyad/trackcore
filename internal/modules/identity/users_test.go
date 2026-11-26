package identity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// TC-02-007: user CRUD, unique email, preferences validation.
func TestUserCRUDAndValidation(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	c := e.loggedIn("admin@example.org")

	c.expect(http.MethodPost, "/users", map[string]any{"email": "bad", "name": "x"}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/users", map[string]any{"email": "u@example.org", "name": "U", "password": "short"}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/users", map[string]any{"email": "u@example.org", "name": "U", "preferences": map[string]any{"speedUnit": "mps"}}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/users", map[string]any{"email": "u@example.org", "name": "U", "preferences": map[string]any{"unknown": 1}}, http.StatusUnprocessableEntity)

	var u User
	c.expect(http.MethodPost, "/users", map[string]any{"email": "Driver@Example.org", "name": "Driver", "password": "driver-password",
		"phone": "+62000", "role": "viewer", "readonly": true, "deviceLimit": 5, "attributes": map[string]any{"badge": "7"},
		"preferences": map[string]any{"language": "id", "timezone": "Asia/Jakarta", "distanceUnit": "km", "volumeUnit": "ltr",
			"coordinateFormat": "dd", "mapLayer": "osm", "theme": "system", "speedUnit": "kmh"}}, http.StatusCreated).decode(t, &u)
	if u.Email != "driver@example.org" || u.Role != auth.RoleViewer || !u.Readonly || u.DeviceLimit != 5 || !u.HasPassword ||
		u.Attributes["badge"] != "7" || u.Preferences.Timezone != "Asia/Jakarta" || u.LegacyID == 0 {
		t.Fatalf("created user: %+v", u)
	}
	if r := c.do(http.MethodPost, "/users", map[string]any{"email": "DRIVER@example.org", "name": "dup"}); r.status != http.StatusConflict {
		t.Fatalf("duplicate email (case-insensitive): %d", r.status)
	}
	if r := e.client().login("driver@example.org", "driver-password"); r.status != http.StatusOK {
		t.Fatal("created user cannot log in")
	}

	var got User
	c.expect(http.MethodGet, "/users/"+u.ID.String(), nil, http.StatusOK).decode(t, &got)
	if got.ID != u.ID {
		t.Fatal("get user")
	}
	var up User
	c.expect(http.MethodPut, "/users/"+u.ID.String(), map[string]any{"name": "Driver Two", "limitCommands": true,
		"expirationTime": "2027-01-01T00:00:00Z", "userLimit": 3}, http.StatusOK).decode(t, &up)
	if up.Name != "Driver Two" || !up.LimitCommands || up.ExpirationTime == nil || up.UserLimit != 3 || up.Role != auth.RoleViewer {
		t.Fatalf("update: %+v", up)
	}
	var list struct {
		Items      []User
		NextCursor string
	}
	c.expect(http.MethodGet, "/users?q=driver", nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 1 {
		t.Fatalf("search: %d", len(list.Items))
	}
	c.expect(http.MethodGet, "/users?limit=1", nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 1 || list.NextCursor == "" {
		t.Fatalf("pagination: %+v", list)
	}
	c.expect(http.MethodGet, "/users?limit=0", nil, http.StatusUnprocessableEntity)
	c.expect(http.MethodDelete, "/users/"+u.ID.String(), nil, http.StatusNoContent)
	c.expect(http.MethodGet, "/users/"+u.ID.String(), nil, http.StatusNotFound)
	c.expect(http.MethodDelete, "/users/"+u.ID.String(), nil, http.StatusNotFound)
	for _, a := range []string{"user.create", "user.update", "user.delete"} {
		if e.auditCount(a, "success") != 1 {
			t.Fatalf("%s not audited", a)
		}
	}
}

// Role rank rules and server-admin grants (escalation attempts).
func TestRoleEscalationPrevented(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	sa := e.user(ta, "root@example.org", role(auth.RoleAdmin), serverAdmin())
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	op := e.user(ta, "op@example.org")

	mctx := ctxFor(mgr)
	if _, err := e.s.CreateUser(mctx, UserInput{Email: Some("x@example.org"), Name: Some("x"), Role: Some(auth.RoleAdmin)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("manager creates admin: %v", err)
	}
	if _, err := e.s.CreateUser(ctxFor(op), UserInput{Email: Some("x@example.org"), Name: Some("x")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("operator creates user: %v", err)
	}
	if _, err := e.s.CreateUser(ctxFor(admin), UserInput{Email: Some("x@example.org"), Name: Some("x"), ServerAdmin: Some(true)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin grants serverAdmin: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{ServerAdmin: Some(true)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin elevates to serverAdmin: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(op), op.ID, UserInput{Role: Some(auth.RoleAdmin)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self elevation: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(op), op.ID, UserInput{Readonly: Some(false), DeviceReadonly: Some(true)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self flags: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(op), op.ID, UserInput{DeviceLimit: Some(5)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self quota: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(op), op.ID, UserInput{Password: Some("brand-new-password")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self password via /users: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(op), admin.ID, UserInput{Name: Some("pwn")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("operator edits admin: %v", err)
	}
	// self profile edits are allowed
	if u, err := e.s.UpdateUser(ctxFor(op), op.ID, UserInput{Name: Some("Op")}); err != nil || u.Name != "Op" {
		t.Fatalf("self profile: %v", err)
	}
	// manager-created users: rank <= manager, quotas inherited, link created
	created, err := e.s.CreateUser(mctx, UserInput{Email: Some("sub@example.org"), Name: Some("sub"), Role: Some(auth.RoleManager)})
	if err != nil || created.UserLimit != 0 || created.DeviceLimit != -1 {
		t.Fatalf("manager create: %+v %v", created, err)
	}
	if _, err := e.s.CreateUser(mctx, UserInput{Email: Some("sub2@example.org"), Name: Some("s"), DeviceLimit: Some(10)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("manager sets quota: %v", err)
	}
	if _, err := e.s.UpdateUser(mctx, created.ID, UserInput{Role: Some(auth.RoleAdmin)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("manager elevates managed user: %v", err)
	}
	if _, err := e.s.UpdateUser(mctx, created.ID, UserInput{UserLimit: Some(5)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("manager changes quota: %v", err)
	}
	// TC-02-008: managers may set restriction flags on managed users
	if u, err := e.s.UpdateUser(mctx, created.ID, UserInput{Readonly: Some(true), DeviceReadonly: Some(true), LimitCommands: Some(true)}); err != nil ||
		!u.Readonly || !u.DeviceReadonly || !u.LimitCommands {
		t.Fatalf("manager sets flags: %+v %v", u, err)
	}
	// server admins grant serverAdmin
	if u, err := e.s.UpdateUser(ctxFor(sa), admin.ID, UserInput{ServerAdmin: Some(true)}); err != nil || !u.ServerAdmin {
		t.Fatalf("server admin grant: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(sa), sa.ID, UserInput{ServerAdmin: Some(false)}); err != nil {
		t.Fatalf("drop own serverAdmin with another present: %v", err)
	}
	// readonly principals cannot write
	ro := admin.Principal(auth.MethodSession)
	ro.Readonly = true
	if _, err := e.s.CreateUser(auth.WithPrincipal(context.Background(), ro), UserInput{Email: Some("r@example.org"), Name: Some("r")}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly admin creates: %v", err)
	}
	if _, _, err := e.s.ListUsers(context.Background(), "", httpx.Page{Limit: 10}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous list: %v", err)
	}
}

// TC-02-008/009: manager scope, user limit, expiration bound.
func TestManagerScopeQuotaAndExpiration(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	e.db.Exec(t, `UPDATE users SET user_limit=2, expiration_time=$1 WHERE id=$2`, e.clock.Now().Add(30*24*time.Hour), mgr.ID)
	mgr.UserLimit = 2
	unrelated := e.user(ta, "other@example.org")
	mctx := ctxFor(mgr)

	a, err := e.s.CreateUser(mctx, UserInput{Email: Some("a@example.org"), Name: Some("a")})
	if err != nil {
		t.Fatal(err)
	}
	if a.ExpirationTime == nil || a.ExpirationTime.After(e.clock.Now().Add(30*24*time.Hour)) {
		t.Fatalf("managed user must inherit manager expiration: %v", a.ExpirationTime)
	}
	late := e.clock.Now().Add(60 * 24 * time.Hour)
	if _, err := e.s.CreateUser(mctx, UserInput{Email: Some("b@example.org"), Name: Some("b"), ExpirationTime: Some(late)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("expiration beyond manager: %v", err)
	}
	if _, err := e.s.UpdateUser(mctx, a.ID, UserInput{ExpirationTime: Optional[time.Time]{Set: true}}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("clearing expiration beyond manager: %v", err)
	}
	if _, err := e.s.CreateUser(mctx, UserInput{Email: Some("b@example.org"), Name: Some("b")}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateUser(mctx, UserInput{Email: Some("c@example.org"), Name: Some("c")}); !errors.Is(err, httpx.ErrQuotaExceeded) {
		t.Fatalf("user limit: %v", err)
	}
	users, _, err := e.s.ListUsers(mctx, "", httpx.Page{Limit: 50})
	if err != nil || len(users) != 2 {
		t.Fatalf("manager list: %d %v", len(users), err)
	}
	if _, err := e.s.GetUser(mctx, unrelated.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("manager reads unmanaged user: %v", err)
	}
	if _, err := e.s.UpdateUser(mctx, unrelated.ID, UserInput{Name: Some("x")}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("manager updates unmanaged user: %v", err)
	}
	if err := e.s.DeleteUser(mctx, unrelated.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("manager deletes unmanaged user: %v", err)
	}
	if err := e.s.DeleteUser(mctx, a.ID); err != nil {
		t.Fatalf("manager deletes managed user: %v", err)
	}
	// operators see nobody but themselves
	ops, _, err := e.s.ListUsers(ctxFor(unrelated), "", httpx.Page{Limit: 50})
	if err != nil || len(ops) != 0 {
		t.Fatalf("operator list: %d %v", len(ops), err)
	}
	if u, err := e.s.GetUser(ctxFor(unrelated), unrelated.ID); err != nil || u.ID != unrelated.ID {
		t.Fatalf("self read: %v", err)
	}
	// zero user limit: no creation
	e.db.Exec(t, `UPDATE users SET user_limit=0 WHERE id=$1`, mgr.ID)
	mgr.UserLimit = 0
	if _, err := e.s.CreateUser(ctxFor(mgr), UserInput{Email: Some("d@example.org"), Name: Some("d")}); !errors.Is(err, httpx.ErrQuotaExceeded) {
		t.Fatalf("zero user limit: %v", err)
	}
}

// Self deletion and last-admin invariants.
func TestSelfDeleteAndLastAdmin(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	actx := ctxFor(admin)
	if err := e.s.DeleteUser(actx, admin.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self delete: %v", err)
	}
	if _, err := e.s.UpdateUser(actx, admin.ID, UserInput{Role: Some(auth.RoleOperator)}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("demote last admin: %v", err)
	}
	if _, err := e.s.UpdateUser(actx, admin.ID, UserInput{Disabled: Some(true)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self disable: %v", err)
	}
	second := e.user(ta, "admin2@example.org", role(auth.RoleAdmin))
	if _, err := e.s.UpdateUser(ctxFor(second), admin.ID, UserInput{Disabled: Some(true)}); err != nil {
		t.Fatalf("disable other admin: %v", err)
	}
	// admin (disabled now) no longer counts: second is the last active admin
	if _, err := e.s.UpdateUser(ctxFor(second), second.ID, UserInput{Role: Some(auth.RoleManager)}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("demote last active admin: %v", err)
	}
	past := e.clock.Now().Add(-time.Hour)
	if _, err := e.s.UpdateUser(ctxFor(second), second.ID, UserInput{ExpirationTime: Some(past)}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("expire last active admin: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(second), admin.ID, UserInput{Disabled: Some(false)}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteUser(ctxFor(second), admin.ID); err != nil {
		t.Fatalf("delete other admin: %v", err)
	}
	// last server admin protection
	sa := e.user(ta, "root@example.org", role(auth.RoleAdmin), serverAdmin())
	if _, err := e.s.UpdateUser(ctxFor(sa), sa.ID, UserInput{ServerAdmin: Some(false)}); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("drop last server admin: %v", err)
	}
	if err := e.s.DeleteUser(ctxFor(second), sa.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin deletes server admin: %v", err)
	}
}

// Disable/delete/role change revoke sessions and publish events.
func TestUserChangesRevokeSessionsAndPublish(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	op := e.user(ta, "op@example.org")
	c := e.loggedIn("op@example.org")

	e.drain()
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Role: Some(auth.RoleViewer)}); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicSessionRevoked, nil)
	e.expectEvent(contracts.TopicPermissionsChanged, func(ev eventbus.Envelope) bool {
		var p contracts.PermissionsChanged
		_ = ev.Decode(&p)
		return contains(p.UserIDs, op.ID)
	})
	e.expectEvent(contracts.TopicUserChanged, nil)
	c.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)

	c = e.loggedIn("op@example.org")
	// administrative password reset revokes sessions too
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Password: Some("admin-set-password")}); err != nil {
		t.Fatal(err)
	}
	c.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	c = e.client()
	if r := c.login("op@example.org", "admin-set-password"); r.status != http.StatusOK {
		t.Fatal("admin-set password rejected")
	}
	e.drain()
	if err := e.s.DeleteUser(ctxFor(admin), op.ID); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicSessionRevoked, nil)
	e.expectEvent(contracts.TopicUserChanged, func(ev eventbus.Envelope) bool {
		var x contracts.UserChanged
		_ = ev.Decode(&x)
		return x.Op == "delete" && x.UserID == op.ID
	})
	c.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
}

// Cross-tenant and same-tenant denial for every identity endpoint.
func TestCrossTenantDenialForEveryEndpoint(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	e.user(ta, "admin-a@example.org", role(auth.RoleAdmin))
	victim := e.user(ta, "victim@example.org")
	e.user(ta, "peer@example.org")
	e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))

	vc := e.loggedIn("victim@example.org")
	var tok CreatedToken
	vc.expect(http.MethodPost, "/tokens", TokenInput{Name: "x"}, http.StatusCreated).decode(t, &tok)
	var sessions struct{ Items []Session }
	vc.expect(http.MethodGet, "/sessions", nil, http.StatusOK).decode(t, &sessions)
	sessID := sessions.Items[0].ID
	device := e.dev.device(ta, nil)
	e.link(ta, victim.ID, auth.ObjDevice, device)

	vid := victim.ID.String()
	linkBody := Link{OwnerType: auth.ObjUser, OwnerID: victim.ID, PropertyType: auth.ObjDevice, PropertyID: device}
	type call struct {
		method, path string
		body         any
	}
	calls := []call{
		{http.MethodGet, "/users/" + vid, nil},
		{http.MethodPut, "/users/" + vid, map[string]any{"name": "pwned"}},
		{http.MethodDelete, "/users/" + vid, nil},
		{http.MethodGet, "/permissions?ownerType=user&ownerId=" + vid, nil},
		{http.MethodPost, "/permissions", linkBody},
		{http.MethodDelete, "/permissions", linkBody},
		{http.MethodPost, "/permissions/bulk", []Link{linkBody}},
		{http.MethodDelete, "/permissions/bulk", []Link{linkBody}},
		{http.MethodDelete, "/sessions/" + sessID.String(), nil},
		{http.MethodDelete, "/tokens/" + tok.ID.String(), nil},
	}
	for _, who := range []string{"admin-b@example.org", "peer@example.org"} {
		c := e.loggedIn(who)
		for _, k := range calls {
			if r := c.do(k.method, k.path, k.body); r.status != http.StatusNotFound {
				t.Fatalf("%s %s %s: want 404, got %d %s", who, k.method, k.path, r.status, r.body)
			}
		}
		// tenant administration is server-admin only
		for _, k := range []call{{http.MethodGet, "/tenants", nil}, {http.MethodGet, "/tenants/" + ta.String(), nil},
			{http.MethodPut, "/tenants/" + ta.String(), map[string]any{"status": "suspended"}}, {http.MethodDelete, "/tenants/" + ta.String(), nil},
			{http.MethodPost, "/tenants", map[string]any{"name": "evil"}}} {
			if r := c.do(k.method, k.path, k.body); r.status != http.StatusForbidden {
				t.Fatalf("%s %s %s: want 403, got %d", who, k.method, k.path, r.status)
			}
		}
		var list struct{ Items []User }
		c.expect(http.MethodGet, "/users", nil, http.StatusOK).decode(t, &list)
		for _, u := range list.Items {
			if u.ID == victim.ID && who == "admin-b@example.org" {
				t.Fatal("foreign tenant admin lists victim")
			}
		}
	}
	// nothing changed for the victim
	vc.expect(http.MethodGet, "/session", nil, http.StatusOK)
	vb := e.client()
	vb.bearer = tok.Token
	vb.expect(http.MethodGet, "/session", nil, http.StatusOK)
	var links struct{ Items []Link }
	e.loggedIn("admin-a@example.org").expect(http.MethodGet, "/permissions?ownerType=user&ownerId="+vid, nil, http.StatusOK).decode(t, &links)
	if len(links.Items) != 1 {
		t.Fatalf("victim links changed: %+v", links.Items)
	}
	// unauthenticated access to every authenticated route
	anon := e.client()
	for _, k := range append(calls, call{http.MethodGet, "/users", nil}, call{http.MethodGet, "/account", nil},
		call{http.MethodGet, "/tokens", nil}, call{http.MethodGet, "/sessions", nil}, call{http.MethodGet, "/tenants", nil},
		call{http.MethodPut, "/account/password", PasswordChange{}}, call{http.MethodPost, "/account/totp", nil}) {
		if r := anon.do(k.method, k.path, k.body); r.status != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s: %d", k.method, k.path, r.status)
		}
	}
	if !strings.Contains(string(anon.do(http.MethodGet, "/users", nil).body), "unauthenticated") {
		t.Fatal("error envelope")
	}
	_ = uuid.Nil
}
