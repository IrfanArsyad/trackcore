package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

func TestAuditTenantScopingAndFilters(t *testing.T) {
	actor := uuid.New()
	var ta uuid.UUID
	e := newEnv(t, func(d *Deps) {
		d.Users = fakeUsers{users: map[uuid.UUID]contracts.UserInfo{}}
	})
	ta = e.ta
	e.m.Audit.users = fakeUsers{users: map[uuid.UUID]contracts.UserInfo{actor: {ID: actor, TenantID: ta, Email: "ops@example.test"}}}
	ctx := context.Background()
	rec := func(tenant uuid.UUID, action, outcome string, actorID uuid.UUID) {
		err := e.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			return audit.Record(ctx, tx, audit.Entry{TenantID: tenant, ActorType: "user", ActorID: actorID, Action: action,
				ObjectType: "device", ObjectID: "d1", Outcome: outcome})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	rec(e.ta, "device.create", audit.Success, actor)
	rec(e.ta, "device.delete", audit.Denied, actor)
	rec(e.tb, "device.create", audit.Success, uuid.New())
	rec(uuid.Nil, "backup.create", audit.Success, uuid.New())

	now := time.Now().UTC()
	q := AuditQuery{From: now.Add(-time.Hour), To: now.Add(time.Hour), Limit: 50}

	items, _, err := e.m.Audit.Query(tenantAdmin(e.ta), q)
	if err != nil || len(items) != 2 {
		t.Fatalf("tenant admin A: %d %v", len(items), err)
	}
	for _, it := range items {
		if it.TenantID == nil || *it.TenantID != e.ta {
			t.Fatalf("leaked row: %+v", it)
		}
		if it.ActorEmail != "ops@example.test" {
			t.Fatalf("actor email not enriched: %+v", it)
		}
	}
	// tenant admin cannot widen the scope with tenantId
	qb := q
	qb.TenantID = &e.tb
	if items, _, _ = e.m.Audit.Query(tenantAdmin(e.ta), qb); len(items) != 0 {
		t.Fatalf("tenant admin read other tenant: %d", len(items))
	}
	// server admin sees everything incl. server-level rows, and may filter
	if items, _, _ = e.m.Audit.Query(serverAdmin(e.ta), q); len(items) != 4 {
		t.Fatalf("server admin: %d", len(items))
	}
	if items, _, _ = e.m.Audit.Query(serverAdmin(e.ta), qb); len(items) != 1 || *items[0].TenantID != e.tb {
		t.Fatalf("server admin tenant filter: %+v", items)
	}
	qa := q
	qa.Action = "device.*"
	if items, _, _ = e.m.Audit.Query(serverAdmin(e.ta), qa); len(items) != 3 {
		t.Fatalf("action prefix: %d", len(items))
	}
	qa.Action, qa.Outcome = "device.delete", audit.Denied
	if items, _, _ = e.m.Audit.Query(serverAdmin(e.ta), qa); len(items) != 1 {
		t.Fatalf("action+outcome: %d", len(items))
	}
	qa = q
	qa.ActorID = &actor
	if items, _, _ = e.m.Audit.Query(serverAdmin(e.ta), qa); len(items) != 2 {
		t.Fatalf("actor filter: %d", len(items))
	}
	// pagination
	qp := q
	qp.Limit = 3
	items, next, err := e.m.Audit.Query(serverAdmin(e.ta), qp)
	if err != nil || len(items) != 3 || next == "" {
		t.Fatalf("page 1: %d %q %v", len(items), next, err)
	}
	if qp.BeforeID, err = ParseAuditCursor(next); err != nil {
		t.Fatal(err)
	}
	if items, next, _ = e.m.Audit.Query(serverAdmin(e.ta), qp); len(items) != 1 || next != "" {
		t.Fatalf("page 2: %d %q", len(items), next)
	}
	// validation & authorization
	bad := q
	bad.Outcome = "maybe"
	if _, _, err := e.m.Audit.Query(serverAdmin(e.ta), bad); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad outcome: %v", err)
	}
	bad = q
	bad.From = now.Add(-400 * 24 * time.Hour)
	if _, _, err := e.m.Audit.Query(serverAdmin(e.ta), bad); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range too large: %v", err)
	}
	if _, _, err := e.m.Audit.Query(operator(e.ta), q); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("operator: %v", err)
	}
	if _, _, err := e.m.Audit.Query(context.Background(), q); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
}

// Share-link actors (share.access) are labelled from the share's own
// share.create entry: creator e-mail and recorded name; no cross-tenant
// lookups and no enrichment without a matching create entry.
func TestAuditShareActorEnrichment(t *testing.T) {
	creator := uuid.New()
	e := newEnv(t, nil)
	e.m.Audit.users = fakeUsers{users: map[uuid.UUID]contracts.UserInfo{creator: {ID: creator, TenantID: e.ta, Email: "owner@example.test"}}}
	ctx := context.Background()
	share, orphan := uuid.New(), uuid.New()
	rec := func(en audit.Entry) {
		if err := e.db.Tx(ctx, database.System(), func(tx pgx.Tx) error { return audit.Record(ctx, tx, en) }); err != nil {
			t.Fatal(err)
		}
	}
	rec(audit.Entry{TenantID: e.ta, ActorType: "user", ActorID: creator, Action: "share.create", ObjectType: "share",
		ObjectID: share.String(), Details: map[string]any{"name": "Pengiriman Jakarta"}})
	rec(audit.Entry{TenantID: e.ta, ActorType: "share", ActorID: share, Action: "share.access", ObjectType: "share", ObjectID: share.String()})
	rec(audit.Entry{TenantID: e.ta, ActorType: "share", ActorID: orphan, Action: "share.access", ObjectType: "share", ObjectID: orphan.String()})
	// same share id in another tenant must not borrow tenant A's create entry
	rec(audit.Entry{TenantID: e.tb, ActorType: "share", ActorID: share, Action: "share.access", ObjectType: "share", ObjectID: share.String()})

	now := time.Now().UTC()
	q := AuditQuery{From: now.Add(-time.Hour), To: now.Add(time.Hour), Action: "share.access", Limit: 50}
	items, _, err := e.m.Audit.Query(serverAdmin(e.ta), q)
	if err != nil || len(items) != 3 {
		t.Fatalf("query: %d %v", len(items), err)
	}
	for _, it := range items {
		switch {
		case *it.TenantID == e.ta && *it.ActorID == share:
			if it.ActorName != "Pengiriman Jakarta" || it.ActorOwnerEmail != "owner@example.test" || it.ActorOwnerID == nil || *it.ActorOwnerID != creator {
				t.Fatalf("share actor not enriched: %+v", it)
			}
		default:
			if it.ActorName != "" || it.ActorOwnerEmail != "" || it.ActorOwnerID != nil {
				t.Fatalf("unexpected enrichment: %+v", it)
			}
		}
	}
	// tenant admins get the same labels within their tenant only
	items, _, err = e.m.Audit.Query(tenantAdmin(e.tb), q)
	if err != nil || len(items) != 1 || items[0].ActorOwnerEmail != "" {
		t.Fatalf("tenant B: %+v %v", items, err)
	}
}
