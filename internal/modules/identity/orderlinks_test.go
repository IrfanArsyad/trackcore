package identity

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// Upstream Traccar 6.17 links users to orders (tc_user_order, Permission
// allows Order.class). The user→order link goes through the generic
// permissions API, grants visibility to the linked user only and is
// tenant-scoped.
func TestUserOrderLinks(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	op := e.user(ta, "op@example.org")
	peer := e.user(ta, "peer@example.org")
	e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))
	if _, ok := e.links.Get(auth.LinkKey{Owner: auth.ObjUser, Property: auth.ObjOrder}); !ok {
		t.Fatal("user→order link handler not registered")
	}
	order := uuid.New()
	link := Link{OwnerType: auth.ObjUser, OwnerID: op.ID, PropertyType: auth.ObjOrder, PropertyID: order}

	admin := e.loggedIn("admin@example.org")
	admin.expect(http.MethodPost, "/permissions", link, http.StatusNoContent)
	ctx := context.Background()
	if err := e.s.CanRead(ctx, op.Principal(auth.MethodSession), auth.ObjOrder, order); err != nil {
		t.Fatalf("linked user cannot read order: %v", err)
	}
	if err := e.s.CanRead(ctx, peer.Principal(auth.MethodSession), auth.ObjOrder, order); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user reads order: %v", err)
	}
	if ids, all, err := e.s.Visible(ctx, op.Principal(auth.MethodSession), auth.ObjOrder); err != nil || all || len(ids) != 1 || ids[0] != order {
		t.Fatalf("visible orders: %v %v %v", ids, all, err)
	}
	// operators cannot hand out orders to users they do not manage; foreign
	// tenants cannot touch the link
	e.loggedIn("op@example.org").expect(http.MethodPost, "/permissions",
		Link{OwnerType: auth.ObjUser, OwnerID: peer.ID, PropertyType: auth.ObjOrder, PropertyID: order}, http.StatusNotFound)
	e.loggedIn("admin-b@example.org").expect(http.MethodDelete, "/permissions", link, http.StatusNotFound)

	admin.expect(http.MethodDelete, "/permissions", link, http.StatusNoContent)
	if err := e.s.CanRead(ctx, op.Principal(auth.MethodSession), auth.ObjOrder, order); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked order still readable: %v", err)
	}
}
