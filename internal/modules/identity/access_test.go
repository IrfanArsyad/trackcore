package identity

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// TC-02-010: tenant isolation and object-level permission graph.
func TestPermissionGraphVisibility(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	sub := e.user(ta, "sub@example.org", role(auth.RoleManager))
	leaf := e.user(ta, "leaf@example.org")
	peer := e.user(ta, "peer@example.org")
	foreignAdmin := e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))

	geo1, geo2, geo3 := uuid.New(), uuid.New(), uuid.New()
	e.link(ta, mgr.ID, auth.ObjUser, sub.ID)
	e.link(ta, sub.ID, auth.ObjUser, leaf.ID)
	e.link(ta, leaf.ID, auth.ObjUser, mgr.ID) // cycle: traversal must terminate
	e.link(ta, leaf.ID, auth.ObjGeofence, geo1)
	e.link(ta, sub.ID, auth.ObjGeofence, geo2)
	e.link(ta, peer.ID, auth.ObjGeofence, geo3)
	ctx := context.Background()

	// admins see all (within their tenant)
	if _, all, err := e.s.Visible(ctx, admin.Principal(auth.MethodSession), auth.ObjGeofence); err != nil || !all {
		t.Fatalf("admin visible: %v %v", all, err)
	}
	// manager sees transitively managed users' objects
	ids, all, err := e.s.Visible(ctx, mgr.Principal(auth.MethodSession), auth.ObjGeofence)
	if err != nil || all || !sameSet(ids, []uuid.UUID{geo1, geo2}) {
		t.Fatalf("manager visible: %v %v %v", ids, all, err)
	}
	users, _, _ := e.s.Visible(ctx, mgr.Principal(auth.MethodSession), auth.ObjUser)
	if !sameSet(users, []uuid.UUID{mgr.ID, sub.ID, leaf.ID}) {
		t.Fatalf("manager users: %v", users)
	}
	// non-managers only see their own links (even with leftover user links)
	ids, _, _ = e.s.Visible(ctx, leaf.Principal(auth.MethodSession), auth.ObjGeofence)
	if !sameSet(ids, []uuid.UUID{geo1}) {
		t.Fatalf("leaf visible: %v", ids)
	}
	if users, _, _ := e.s.Visible(ctx, leaf.Principal(auth.MethodSession), auth.ObjUser); !sameSet(users, []uuid.UUID{leaf.ID}) {
		t.Fatalf("operator users: %v", users)
	}
	if err := e.s.CanRead(ctx, peer.Principal(auth.MethodSession), auth.ObjGeofence, geo1); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("peer reads foreign link: %v", err)
	}
	if err := e.s.CanRead(ctx, mgr.Principal(auth.MethodSession), auth.ObjGeofence, geo3); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("manager reads unmanaged user's object: %v", err)
	}
	if err := e.s.CanRead(ctx, mgr.Principal(auth.MethodSession), auth.ObjUser, leaf.ID); err != nil {
		t.Fatalf("manager reads managed user: %v", err)
	}
	// cross-tenant: the foreign admin sees "all" of tenant B only
	if err := e.s.CanRead(ctx, foreignAdmin.Principal(auth.MethodSession), auth.ObjUser, leaf.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("foreign admin reads user: %v", err)
	}
	// CanWrite honours flags
	ro := leaf.Principal(auth.MethodSession)
	ro.Readonly = true
	if err := e.s.CanWrite(ctx, ro, auth.ObjGeofence, geo1); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly write: %v", err)
	}
	viewer := leaf.Principal(auth.MethodSession)
	viewer.Role = auth.RoleViewer
	if err := e.s.CanWrite(ctx, viewer, auth.ObjGeofence, geo1); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer write: %v", err)
	}
	if err := e.s.CanWrite(ctx, leaf.Principal(auth.MethodSession), auth.ObjGeofence, geo1); err != nil {
		t.Fatalf("operator write: %v", err)
	}
	if _, _, err := e.s.Visible(ctx, nil, auth.ObjDevice); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("nil principal: %v", err)
	}
	if err := e.s.CanRead(ctx, leaf.Principal(auth.MethodSession), auth.ObjectType("bogus"), geo1); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bogus type: %v", err)
	}
}

func sameSet(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]uuid.UUID(nil), a...)
	y := append([]uuid.UUID(nil), b...)
	sort.Slice(x, func(i, j int) bool { return x[i].String() < x[j].String() })
	sort.Slice(y, func(i, j int) bool { return y[i].String() < y[j].String() })
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// TC-02-008: DeviceReadonly blocks device and group writes only.
func TestDeviceReadonlyFlag(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	op := e.user(ta, "op@example.org")
	g := e.dev.group(ta, nil)
	d := e.dev.device(ta, &g)
	geo := uuid.New()
	e.link(ta, op.ID, auth.ObjGroup, g)
	e.link(ta, op.ID, auth.ObjGeofence, geo)
	p := op.Principal(auth.MethodSession)
	p.DeviceReadonly = true
	ctx := context.Background()
	if err := e.s.CanWrite(ctx, p, auth.ObjDevice, d); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("device write: %v", err)
	}
	if err := e.s.CanWrite(ctx, p, auth.ObjGroup, g); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("group write: %v", err)
	}
	if err := e.s.CanWrite(ctx, p, auth.ObjGeofence, geo); err != nil {
		t.Fatalf("geofence write: %v", err)
	}
	if err := e.s.CanRead(ctx, p, auth.ObjDevice, d); err != nil {
		t.Fatalf("device read: %v", err)
	}
}

// TC-02-011: inheritance through groups and managers; revocation is immediate.
func TestPermissionInheritanceAndRevocation(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	op := e.user(ta, "op@example.org")
	root := e.dev.group(ta, nil)
	child := e.dev.group(ta, &root)
	dev := e.dev.device(ta, &child)
	lone := e.dev.device(ta, nil)
	ctx := context.Background()
	actx := ctxFor(admin)
	opP := op.Principal(auth.MethodSession)
	mgrP := mgr.Principal(auth.MethodSession)

	if err := e.s.CanRead(ctx, opP, auth.ObjDevice, dev); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("before link: %v", err)
	}
	e.drain()
	grant := []Link{{OwnerType: auth.ObjUser, OwnerID: op.ID, PropertyType: auth.ObjGroup, PropertyID: root},
		{OwnerType: auth.ObjUser, OwnerID: mgr.ID, PropertyType: auth.ObjUser, PropertyID: op.ID}}
	if err := e.s.ChangePermissions(actx, grant, true); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicPermissionsChanged, func(ev eventbus.Envelope) bool {
		var p contracts.PermissionsChanged
		_ = ev.Decode(&p)
		return contains(p.UserIDs, op.ID) && contains(p.UserIDs, mgr.ID) && ev.Tenant() == ta
	})
	// nested group link grants the sub-group and the device inside it
	if err := e.s.CanRead(ctx, opP, auth.ObjGroup, child); err != nil {
		t.Fatalf("nested group: %v", err)
	}
	if err := e.s.CanRead(ctx, opP, auth.ObjDevice, dev); err != nil {
		t.Fatalf("device via ancestor group: %v", err)
	}
	if err := e.s.CanRead(ctx, opP, auth.ObjDevice, lone); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unrelated device: %v", err)
	}
	// manager inherits the managed user's group
	if err := e.s.CanRead(ctx, mgrP, auth.ObjDevice, dev); err != nil {
		t.Fatalf("manager inherits: %v", err)
	}
	// revoking the group link removes derived access immediately
	e.drain()
	if err := e.s.ChangePermissions(actx, grant[:1], false); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicPermissionsChanged, nil)
	for _, p := range []*auth.Principal{opP, mgrP} {
		if err := e.s.CanRead(ctx, p, auth.ObjDevice, dev); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("after group revoke: %v", err)
		}
		if err := e.s.CanRead(ctx, p, auth.ObjGroup, child); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("after group revoke (group): %v", err)
		}
	}
	// revoking the manager link removes the manager's derived access
	e.link(ta, op.ID, auth.ObjDevice, lone)
	if err := e.s.CanRead(ctx, mgrP, auth.ObjDevice, lone); err != nil {
		t.Fatal(err)
	}
	if err := e.s.ChangePermissions(actx, grant[1:], false); err != nil {
		t.Fatal(err)
	}
	if err := e.s.CanRead(ctx, mgrP, auth.ObjDevice, lone); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after manager link revoke: %v", err)
	}
	// RevokeObject (deleted object) removes all links
	if err := e.db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		return e.s.RevokeObject(ctx, tx, ta, auth.ObjDevice, lone)
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.CanRead(ctx, opP, auth.ObjDevice, lone); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("after RevokeObject: %v", err)
	}
	if e.auditCount("permission.link", "success") != 2 || e.auditCount("permission.unlink", "success") != 2 {
		t.Fatal("permission changes not audited")
	}
}

// GrantOwner links creators (inside the caller's tx) and ignores system principals.
func TestGrantOwner(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	op := e.user(ta, "op@example.org")
	ctx := context.Background()
	obj := uuid.New()
	err := e.db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		if err := e.s.GrantOwner(ctx, tx, op.Principal(auth.MethodSession), auth.ObjNotification, obj); err != nil {
			return err
		}
		// idempotent
		if err := e.s.GrantOwner(ctx, tx, op.Principal(auth.MethodSession), auth.ObjNotification, obj); err != nil {
			return err
		}
		return e.s.GrantOwner(ctx, tx, auth.System(ta), auth.ObjNotification, uuid.New())
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.CanRead(ctx, op.Principal(auth.MethodSession), auth.ObjNotification, obj); err != nil {
		t.Fatalf("creator cannot read: %v", err)
	}
	// synthetic principals without a user row are ignored, not an error
	err = e.db.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		p := &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleOperator}
		return e.s.GrantOwner(ctx, tx, p, auth.ObjNotification, uuid.New())
	})
	if err != nil {
		t.Fatalf("synthetic principal: %v", err)
	}
}

// Generic permissions API: authorization rules for owner/property.
func TestPermissionsAPIAuthorization(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	managed := e.user(ta, "managed@example.org")
	stranger := e.user(ta, "stranger@example.org")
	e.link(ta, mgr.ID, auth.ObjUser, managed.ID)
	mine := e.dev.device(ta, nil)
	notMine := e.dev.device(ta, nil)
	foreign := e.dev.device(tb, nil)
	e.link(ta, mgr.ID, auth.ObjDevice, mine)

	// a module-owned link kind (device→geofence) dispatched through the registry
	var calls []string
	e.links.Register(auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}, auth.LinkHandler{
		Link: func(_ context.Context, _ pgx.Tx, tenant, owner, property uuid.UUID) error {
			calls = append(calls, "link:"+owner.String()+":"+property.String())
			return nil
		},
		Unlink: func(_ context.Context, _ pgx.Tx, tenant, owner, property uuid.UUID) error {
			calls = append(calls, "unlink")
			return nil
		},
	})
	geo := uuid.New()
	e.link(ta, mgr.ID, auth.ObjGeofence, geo)

	m := e.loggedIn("mgr@example.org")
	ok := func(l Link) {
		t.Helper()
		m.expect(http.MethodPost, "/permissions", l, http.StatusNoContent)
	}
	user := func(owner uuid.UUID, pt auth.ObjectType, pid uuid.UUID) Link {
		return Link{OwnerType: auth.ObjUser, OwnerID: owner, PropertyType: pt, PropertyID: pid}
	}
	ok(user(managed.ID, auth.ObjDevice, mine))
	// managers may not grant themselves anything
	m.expect(http.MethodPost, "/permissions", user(mgr.ID, auth.ObjDevice, notMine), http.StatusForbidden)
	// nor grant to users they do not manage
	m.expect(http.MethodPost, "/permissions", user(stranger.ID, auth.ObjDevice, mine), http.StatusNotFound)
	// nor hand out what they cannot see
	m.expect(http.MethodPost, "/permissions", user(managed.ID, auth.ObjDevice, notMine), http.StatusNotFound)
	m.expect(http.MethodPost, "/permissions", user(managed.ID, auth.ObjDevice, foreign), http.StatusNotFound)
	m.expect(http.MethodPost, "/permissions", user(managed.ID, auth.ObjDevice, uuid.New()), http.StatusNotFound)
	// nor delegate management of themselves
	m.expect(http.MethodPost, "/permissions", user(managed.ID, auth.ObjUser, mgr.ID), http.StatusForbidden)
	// invalid input
	m.expect(http.MethodPost, "/permissions", Link{OwnerType: "planet", OwnerID: managed.ID, PropertyType: auth.ObjDevice, PropertyID: mine}, http.StatusUnprocessableEntity)
	m.expect(http.MethodPost, "/permissions", Link{OwnerType: auth.ObjGeofence, OwnerID: geo, PropertyType: auth.ObjDevice, PropertyID: mine}, http.StatusUnprocessableEntity)
	m.expect(http.MethodPost, "/permissions", user(managed.ID, auth.ObjUser, managed.ID), http.StatusUnprocessableEntity)
	m.expect(http.MethodPost, "/permissions/bulk", []Link{}, http.StatusUnprocessableEntity)
	big := make([]Link, MaxBulkLinks+1)
	for i := range big {
		big[i] = user(managed.ID, auth.ObjDevice, mine)
	}
	m.expect(http.MethodPost, "/permissions/bulk", big, http.StatusUnprocessableEntity)

	// other owner types: write owner + read property
	ok(Link{OwnerType: auth.ObjDevice, OwnerID: mine, PropertyType: auth.ObjGeofence, PropertyID: geo})
	if len(calls) != 1 {
		t.Fatalf("registry handler not invoked: %v", calls)
	}
	m.expect(http.MethodPost, "/permissions", Link{OwnerType: auth.ObjDevice, OwnerID: notMine, PropertyType: auth.ObjGeofence, PropertyID: geo}, http.StatusNotFound)
	m.expect(http.MethodPost, "/permissions", Link{OwnerType: auth.ObjDevice, OwnerID: mine, PropertyType: auth.ObjGeofence, PropertyID: uuid.New()}, http.StatusNotFound)

	// bulk is atomic: one denied entry rolls back everything
	m.expect(http.MethodPost, "/permissions/bulk", []Link{user(managed.ID, auth.ObjGeofence, geo), user(stranger.ID, auth.ObjGeofence, geo)}, http.StatusNotFound)
	if err := e.s.CanRead(context.Background(), managed.Principal(auth.MethodSession), auth.ObjGeofence, geo); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("partial bulk applied: %v", err)
	}
	m.expect(http.MethodPost, "/permissions/bulk", []Link{user(managed.ID, auth.ObjGeofence, geo)}, http.StatusNoContent)

	// listing
	var list struct{ Items []Link }
	m.expect(http.MethodGet, "/permissions?ownerType=user&ownerId="+managed.ID.String(), nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 2 {
		t.Fatalf("list: %+v", list.Items)
	}
	m.expect(http.MethodGet, "/permissions?ownerType=user&ownerId="+managed.ID.String()+"&propertyType=device", nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 1 || list.Items[0].PropertyID != mine {
		t.Fatalf("filtered list: %+v", list.Items)
	}
	m.expect(http.MethodGet, "/permissions?ownerType=user&ownerId=nope", nil, http.StatusUnprocessableEntity)
	m.expect(http.MethodGet, "/permissions?ownerType=user&ownerId="+stranger.ID.String(), nil, http.StatusNotFound)

	// readonly accounts cannot change permissions
	e.db.Exec(t, `UPDATE users SET readonly=true WHERE id=$1`, mgr.ID)
	m.expect(http.MethodDelete, "/permissions", user(managed.ID, auth.ObjDevice, mine), http.StatusForbidden)
	e.db.Exec(t, `UPDATE users SET readonly=false WHERE id=$1`, mgr.ID)
	m.expect(http.MethodDelete, "/permissions", user(managed.ID, auth.ObjDevice, mine), http.StatusNoContent)
	m.expect(http.MethodDelete, "/permissions", user(managed.ID, auth.ObjDevice, mine), http.StatusNoContent) // idempotent
	if e.auditCount("permission.link", "denied") == 0 {
		t.Fatal("denied permission changes not audited")
	}

	// admins may link anything within the tenant, never across tenants
	a := e.loggedIn("admin@example.org")
	a.expect(http.MethodPost, "/permissions", user(stranger.ID, auth.ObjDevice, notMine), http.StatusNoContent)
	a.expect(http.MethodPost, "/permissions", user(stranger.ID, auth.ObjDevice, foreign), http.StatusNotFound)
	a.expect(http.MethodPost, "/permissions", user(stranger.ID, auth.ObjUser, managed.ID), http.StatusNoContent)
}

// TC-02-010: contracts.UserDirectory.
func TestUserDirectory(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	direct := e.user(ta, "direct@example.org")
	viaGroup := e.user(ta, "group@example.org")
	disabled := e.user(ta, "disabled@example.org")
	e.user(ta, "unrelated@example.org")
	e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))
	root := e.dev.group(ta, nil)
	child := e.dev.group(ta, &root)
	dev := e.dev.device(ta, &child)
	e.link(ta, direct.ID, auth.ObjDevice, dev)
	e.link(ta, viaGroup.ID, auth.ObjGroup, root)
	e.link(ta, disabled.ID, auth.ObjDevice, dev)
	e.db.Exec(t, `UPDATE users SET disabled=true WHERE id=$1`, disabled.ID)
	notif := uuid.New()
	e.link(ta, direct.ID, auth.ObjNotification, notif)
	e.link(ta, disabled.ID, auth.ObjNotification, notif)

	dir := e.s.Directory()
	ctx := context.Background()
	got, err := dir.UsersForDevice(ctx, ta, dev)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, 0, len(got))
	for _, u := range got {
		ids = append(ids, u.ID)
	}
	if !sameSet(ids, []uuid.UUID{admin.ID, direct.ID, viaGroup.ID}) {
		t.Fatalf("UsersForDevice: %v", got)
	}
	if got, err := dir.UsersForDevice(ctx, tb, dev); err != nil || len(got) != 1 || got[0].Email != "admin-b@example.org" {
		t.Fatalf("cross-tenant UsersForDevice: %+v %v", got, err)
	}
	linked, err := dir.LinkedUsers(ctx, ta, "notification", notif)
	if err != nil || len(linked) != 1 || linked[0].ID != direct.ID {
		t.Fatalf("LinkedUsers: %+v %v", linked, err)
	}
	if _, err := dir.LinkedUsers(ctx, ta, "spaceship", notif); err == nil {
		t.Fatal("bogus type accepted")
	}
	info, err := dir.GetUser(ctx, ta, direct.ID)
	if err != nil || info.Email != "direct@example.org" || info.Role != "operator" {
		t.Fatalf("GetUser: %+v %v", info, err)
	}
	if _, err := dir.GetUser(ctx, tb, direct.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant GetUser: %v", err)
	}
}

// GET /permissions?propertyType=&propertyId= lists owners of one property.
func TestPermissionsByProperty(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	mgr := e.user(ta, "mgr@example.org", role(auth.RoleManager))
	managed := e.user(ta, "managed@example.org")
	stranger := e.user(ta, "stranger@example.org")
	e.user(ta, "peer@example.org")
	e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))
	e.link(ta, mgr.ID, auth.ObjUser, managed.ID)
	d := e.dev.device(ta, nil)
	for _, u := range []*User{mgr, managed, stranger} {
		e.link(ta, u.ID, auth.ObjDevice, d)
	}
	// module-owned kinds: one with ListOwners, one without (skipped)
	geo, owner := uuid.New(), e.dev.device(ta, nil)
	e.link(ta, stranger.ID, auth.ObjGeofence, geo)
	noop := func(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, uuid.UUID) error { return nil }
	e.links.Register(auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjGeofence}, auth.LinkHandler{Link: noop, Unlink: noop,
		ListOwners: func(_ context.Context, _ pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
			if tenant == ta && property == geo {
				return []uuid.UUID{owner}, nil
			}
			return nil, nil
		}})
	e.links.Register(auth.LinkKey{Owner: auth.ObjGroup, Property: auth.ObjGeofence}, auth.LinkHandler{Link: noop, Unlink: noop})

	owners := func(c *client, query string, status int) []Link {
		t.Helper()
		var list struct{ Items []Link }
		r := c.expect(http.MethodGet, "/permissions?"+query, nil, status)
		if status == http.StatusOK {
			r.decode(t, &list)
		}
		return list.Items
	}
	ids := func(ls []Link) []uuid.UUID {
		out := []uuid.UUID{}
		for _, l := range ls {
			out = append(out, l.OwnerID)
		}
		return out
	}
	q := "propertyType=device&propertyId=" + d.String()
	if got := ids(owners(e.loggedIn("admin@example.org"), q, http.StatusOK)); !sameSet(got, []uuid.UUID{mgr.ID, managed.ID, stranger.ID}) {
		t.Fatalf("admin owners: %v", got)
	}
	if got := ids(owners(e.loggedIn("mgr@example.org"), q, http.StatusOK)); !sameSet(got, []uuid.UUID{mgr.ID, managed.ID}) {
		t.Fatalf("manager owners: %v", got)
	}
	s := e.loggedIn("stranger@example.org")
	if got := ids(owners(s, q, http.StatusOK)); !sameSet(got, []uuid.UUID{stranger.ID}) {
		t.Fatalf("operator owners: %v", got)
	}
	// geofence: user owner (stranger itself) + device owner via ListOwners; device owner not visible to stranger
	gq := "propertyType=geofence&propertyId=" + geo.String()
	if got := owners(e.loggedIn("admin@example.org"), gq, http.StatusOK); len(got) != 2 {
		t.Fatalf("admin geofence owners: %+v", got)
	}
	if got := owners(e.loggedIn("admin@example.org"), gq+"&ownerType=device", http.StatusOK); len(got) != 1 || got[0].OwnerID != owner || got[0].OwnerType != auth.ObjDevice {
		t.Fatalf("ownerType filter: %+v", got)
	}
	if got := ids(owners(s, gq, http.StatusOK)); !sameSet(got, []uuid.UUID{stranger.ID}) {
		t.Fatalf("stranger geofence owners: %v", got)
	}
	// property not readable / other tenant / invalid input
	owners(e.loggedIn("peer@example.org"), q, http.StatusNotFound)
	owners(e.loggedIn("admin-b@example.org"), q, http.StatusNotFound)
	owners(s, "propertyType=device&propertyId=nope", http.StatusUnprocessableEntity)
	owners(s, "propertyType=spaceship&propertyId="+d.String(), http.StatusUnprocessableEntity)
	owners(s, "propertyType=device&propertyId="+d.String()+"&ownerType=planet", http.StatusUnprocessableEntity)
	owners(s, "", http.StatusUnprocessableEntity)
	e.client().expect(http.MethodGet, "/permissions?"+q, nil, http.StatusUnauthorized)
}
