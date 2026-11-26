package positions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

func userCtx(tenant uuid.UUID, role auth.Role, mod func(*auth.Principal)) (context.Context, *auth.Principal) {
	p := &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: role, Method: auth.MethodSession, DeviceLimit: -1}
	if mod != nil {
		mod(p)
	}
	return auth.WithPrincipal(context.Background(), p), p
}

// TC-06-011: bounded date range, keyset pagination and authorization.
func TestPositionQueriesBoundedPaginatedAuthorized(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "query")
	other := e.device(t, e.ta, "query-other")
	base := fixedNow.Add(-2 * time.Hour)
	var ps []protocol.Position
	for i := 0; i < 7; i++ {
		ps = append(ps, fix(base.Add(time.Duration(i)*time.Minute), 10+float64(i)*0.001, 10, 5, nil))
	}
	e.ingest(t, "query", ps...)
	e.ingest(t, "query-other", fix(base, 1, 1, 0, nil))
	ctx := admin(e.ta)
	from, to := base, base.Add(time.Hour)

	// keyset pagination 3 + 3 + 1 without gaps or overlap
	var all []contracts.Position
	var cursor *contracts.Cursor
	pages := 0
	for {
		items, next, err := e.svc.ListPositions(ctx, Query{DeviceID: &dev, From: from, To: to, Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		all = append(all, items...)
		if next == "" {
			break
		}
		if cursor, err = DecodeCursor(next); err != nil {
			t.Fatal(err)
		}
	}
	if len(all) != 7 || pages != 3 {
		t.Fatalf("pagination: %d items, %d pages", len(all), pages)
	}
	for i := 1; i < len(all); i++ {
		if !all[i].FixTime.After(all[i-1].FixTime) {
			t.Fatal("not ordered by fix time")
		}
	}
	// range bound and validation
	if _, _, err := e.svc.ListPositions(ctx, Query{DeviceID: &dev, From: from, To: from.Add(8 * 24 * time.Hour)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range bound: %v", err)
	}
	if _, _, err := e.svc.ListPositions(ctx, Query{DeviceID: &dev, From: to, To: from}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("inverted range: %v", err)
	}
	if _, _, err := e.svc.ListPositions(ctx, Query{DeviceID: &dev, From: from}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("half range: %v", err)
	}
	if _, _, err := e.svc.ListPositions(ctx, Query{From: from, To: to}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("range without device: %v", err)
	}
	// latest modes
	items, _, err := e.svc.ListPositions(ctx, Query{})
	if err != nil || len(items) != 2 {
		t.Fatalf("latest of all visible: %d %v", len(items), err)
	}
	items, _, _ = e.svc.ListPositions(ctx, Query{DeviceID: &dev})
	if len(items) != 1 || !items[0].FixTime.Equal(base.Add(6*time.Minute)) {
		t.Fatalf("latest of device: %+v", items)
	}
	items, _, err = e.svc.ListPositions(ctx, Query{IDs: []int64{all[0].ID, all[1].ID}})
	if err != nil || len(items) != 2 {
		t.Fatalf("by ids: %v", err)
	}

	// operator linked only to dev
	opCtx, op := userCtx(e.ta, auth.RoleOperator, nil)
	e.acc.link(op.UserID, auth.ObjDevice, dev)
	if items, _, err := e.svc.ListPositions(opCtx, Query{}); err != nil || len(items) != 1 || items[0].DeviceID != dev {
		t.Fatalf("operator latest: %v %v", items, err)
	}
	if _, _, err := e.svc.ListPositions(opCtx, Query{DeviceID: &other, From: from, To: to}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked device: %v", err)
	}
	otherPos, _ := e.svc.Latest(context.Background(), e.ta, []uuid.UUID{other})
	if _, _, err := e.svc.ListPositions(opCtx, Query{IDs: []int64{otherPos[0].ID}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked id: %v", err)
	}
	if _, err := e.svc.GetPosition(opCtx, otherPos[0].ID, nil); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked get: %v", err)
	}
	if p, err := e.svc.GetPosition(opCtx, all[0].ID, &all[0].FixTime); err != nil || p.ID != all[0].ID {
		t.Fatalf("get with fixTime: %v", err)
	}
	// cross tenant
	ctxB := admin(e.tb)
	if _, _, err := e.svc.ListPositions(ctxB, Query{DeviceID: &dev, From: from, To: to}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant range: %v", err)
	}
	if _, err := e.svc.GetPosition(ctxB, all[0].ID, nil); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if items, _, _ := e.svc.ListPositions(ctxB, Query{}); len(items) != 0 {
		t.Fatal("cross-tenant latest leak")
	}
	if _, _, err := e.svc.ListPositions(ctxB, Query{IDs: []int64{all[0].ID}}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant ids: %v", err)
	}
	// unauthenticated
	if _, _, err := e.svc.ListPositions(context.Background(), Query{}); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
}

func TestDeleteRangeAdminOnlyRecomputesLatest(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "delete")
	base := fixedNow.Add(-time.Hour)
	e.ingest(t, "delete", fix(base, 1, 1, 0, nil), fix(base.Add(time.Minute), 1.001, 1, 0, nil), fix(base.Add(2*time.Minute), 1.002, 1, 0, nil))
	opCtx, op := userCtx(e.ta, auth.RoleOperator, nil)
	e.acc.link(op.UserID, auth.ObjDevice, dev)
	if _, err := e.svc.DeleteRange(opCtx, dev, base, fixedNow); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("operator delete: %v", err)
	}
	if _, err := e.svc.DeleteRange(admin(e.tb), dev, base, fixedNow); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant delete: %v", err)
	}
	roCtx, _ := userCtx(e.ta, auth.RoleAdmin, func(p *auth.Principal) { p.Readonly = true })
	if _, err := e.svc.DeleteRange(roCtx, dev, base, fixedNow); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("readonly admin delete: %v", err)
	}
	n, err := e.svc.DeleteRange(admin(e.ta), dev, base.Add(90*time.Second), fixedNow)
	if err != nil || n != 1 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if l := e.latest(t, e.ta, dev); l == nil || !l.FixTime.Equal(base.Add(time.Minute)) {
		t.Fatalf("latest not recomputed: %+v", l)
	}
	if n, _ := e.svc.DeleteRange(admin(e.ta), dev, base, fixedNow); n != 2 {
		t.Fatalf("delete all: %d", n)
	}
	if e.latest(t, e.ta, dev) != nil {
		t.Fatal("latest kept after deleting all positions")
	}
	if e.count(t, `SELECT count(*) FROM audit_log WHERE action='positions.delete'`) != 2 {
		t.Fatal("audit missing")
	}
}

func TestAccumulatorsAuthorization(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "acc")
	empty := e.device(t, e.ta, "acc-empty")
	e.ingest(t, "acc", fix(fixedNow.Add(-time.Minute), 1, 1, 0, nil))
	v := 5.0
	neg := -1.0
	viewer, vp := userCtx(e.ta, auth.RoleViewer, nil)
	e.acc.link(vp.UserID, auth.ObjDevice, dev)
	if _, err := e.svc.UpdateAccumulators(viewer, dev, Accumulators{TotalDistance: &v}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	dro, dp := userCtx(e.ta, auth.RoleOperator, func(p *auth.Principal) { p.DeviceReadonly = true })
	e.acc.link(dp.UserID, auth.ObjDevice, dev)
	if _, err := e.svc.UpdateAccumulators(dro, dev, Accumulators{TotalDistance: &v}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("device readonly: %v", err)
	}
	if _, err := e.svc.UpdateAccumulators(admin(e.tb), dev, Accumulators{TotalDistance: &v}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross tenant: %v", err)
	}
	if _, err := e.svc.UpdateAccumulators(admin(e.ta), dev, Accumulators{}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("empty body: %v", err)
	}
	if _, err := e.svc.UpdateAccumulators(admin(e.ta), dev, Accumulators{Hours: &neg}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("negative: %v", err)
	}
	if _, err := e.svc.UpdateAccumulators(admin(e.ta), empty, Accumulators{TotalDistance: &v}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("no position: %v", err)
	}
	if e.outboxRows(t) != 1 {
		t.Fatal("accumulator reset must not emit position.created")
	}
}

func TestHandlers(t *testing.T) {
	e := newEnv(t, nil)
	dev := e.device(t, e.ta, "http")
	r := e.ingest(t, "http", fix(fixedNow.Add(-time.Minute), 1, 1, 0, nil))
	m := &Module{Service: e.svc}
	router := chi.NewRouter()
	p := pgtest.Admin(e.ta)
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m.Routes(router)
	do := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	from := fixedNow.Add(-time.Hour).Format(time.RFC3339)
	to := fixedNow.Format(time.RFC3339)
	w := do("GET", "/positions?deviceId="+dev.String()+"&from="+from+"&to="+to, "")
	var list httpx.List[contracts.Position]
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Items) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	for target, code := range map[string]int{
		"/positions?deviceId=nope":                              422,
		"/positions?id=abc":                                     422,
		"/positions?limit=0&deviceId=" + dev.String():           422,
		"/positions?cursor=@@":                                  422,
		"/positions/xyz":                                        404,
		"/positions/999999999":                                  404,
		"/positions/" + strconv.FormatInt(r.PositionIDs[0], 10): 200,
		"/positions/" + strconv.FormatInt(r.PositionIDs[0], 10) + "?fixTime=bad": 422,
	} {
		if w := do("GET", target, ""); w.Code != code {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	if w := do("PUT", "/positions/accumulators/"+dev.String(), `{"totalDistance":12.5}`); w.Code != 200 {
		t.Fatalf("accumulators: %d %s", w.Code, w.Body)
	}
	if w := do("PUT", "/positions/accumulators/"+dev.String(), `{"bogus":1}`); w.Code != 422 {
		t.Fatalf("unknown field: %d", w.Code)
	}
	if w := do("DELETE", "/positions?deviceId="+dev.String()+"&from="+from+"&to="+to, ""); w.Code != 204 || w.Header().Get("X-Deleted-Count") != "2" {
		t.Fatalf("delete: %d %v", w.Code, w.Header())
	}
	if w := do("DELETE", "/positions?from="+from+"&to="+to, ""); w.Code != 422 {
		t.Fatalf("delete without device: %d", w.Code)
	}
}
