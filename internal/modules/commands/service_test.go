package commands

import (
	"context"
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
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

type env struct {
	db     *pgtest.DB
	s      *Service
	acc    *fakeAccess
	devs   *fakeDevices
	router *fakeRouter
	sms    *fakeSMS
	pos    *fakePositions
	em     *fakeEmitter
	bus    *eventbus.Bus
	ta, tb uuid.UUID
	mu     sync.Mutex
	now    time.Time
}

var catalogFake = fakeCatalog{"gt06": {TypeCustom, TypeEngineStop, TypeEngineResume, TypePositionSingle, TypeAlarmDismiss, TypeRebootDevice}}

func setupWith(t *testing.T, opt Options, mutate func(*Deps)) *env {
	db := pgtest.New(t)
	acc := newFakeAccess()
	e := &env{db: db, acc: acc, devs: &fakeDevices{acc: acc, devs: map[uuid.UUID]contracts.DeviceInfo{}}, router: &fakeRouter{},
		sms: &fakeSMS{}, pos: &fakePositions{}, em: &fakeEmitter{}, bus: eventbus.NewBus(),
		ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"), now: time.Now().UTC()}
	d := Deps{DB: db.DB, Access: acc, Devices: e.devs, Directory: e.devs, Catalog: catalogFake, Router: e.router, SMS: e.sms,
		Positions: e.pos, Events: e.em, Bus: e.bus, Options: opt,
		Now: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }}
	if mutate != nil {
		mutate(&d)
	}
	e.s = NewService(d)
	t.Cleanup(func() { _ = e.s.Stop(context.Background()) })
	return e
}

func setup(t *testing.T) *env {
	return setupWith(t, Options{RiskyRequireApproval: true, MaxRetries: 2, SafeMaxSpeed: 1.5, SafeMaxPositionAge: 2 * time.Minute,
		DefaultTimeout: time.Minute, QueueExpiry: time.Hour, RetryBackoff: 10 * time.Second}, nil)
}

func (e *env) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }
func (e *env) clock() time.Time        { e.mu.Lock(); defer e.mu.Unlock(); return e.now }

func (e *env) device(t *testing.T, tenant uuid.UUID, proto, phone string) uuid.UUID {
	id := uuid.New()
	e.db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name) VALUES ($1,$2,$3,$3)`, tenant, id, "IMEI"+id.String()[:8])
	e.devs.mu.Lock()
	e.devs.devs[id] = contracts.DeviceInfo{ID: id, TenantID: tenant, UniqueID: "IMEI" + id.String()[:8], Protocol: proto, Phone: phone,
		Attributes: map[string]any{}}
	e.devs.mu.Unlock()
	return id
}

func (e *env) safePosition(tenant, dev uuid.UUID) {
	e.pos.set(contracts.Position{TenantID: tenant, DeviceID: dev, FixTime: e.clock().Add(-10 * time.Second), Valid: true, Speed: 0})
}

func ctxFor(p *auth.Principal) context.Context { return auth.WithPrincipal(context.Background(), p) }

func admin(tenant uuid.UUID) *auth.Principal { return pgtest.Admin(tenant) }

func operator(tenant uuid.UUID) *auth.Principal {
	return &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleOperator, Method: auth.MethodSession}
}

func (e *env) auditCount(t *testing.T, action string) int {
	var n int
	if err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action=$1`, action).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCatalogCoversUpstreamAndValidates(t *testing.T) {
	if n := len(AllTypes()); n != 46 {
		t.Fatalf("catalog has %d types, upstream Command.TYPE_* has 46", n)
	}
	if AllTypes()[0].Type != TypeCustom || !Info(TypeEngineStop).Risky || !Info(TypePositionSingle).Retryable {
		t.Fatal("catalog metadata")
	}
	bad := []struct {
		typ   string
		attrs map[string]any
	}{
		{TypeCustom, map[string]any{}},
		{TypeCustom, map[string]any{"data": "AT\r\nREBOOT"}},
		{TypeCustom, map[string]any{"data": strings.Repeat("A", MaxCustomData+1)}},
		{TypeCustom, map[string]any{"data": "ok", "evil": 1.0}},
		{TypePositionPeriodic, map[string]any{"frequency": 1.5}},
		{TypePositionPeriodic, map[string]any{"frequency": 0.0}},
		{TypePositionPeriodic, map[string]any{"frequency": "30"}},
		{TypeSosNumber, map[string]any{"index": 1.0}},
		{TypeSetAgps, map[string]any{"enable": "yes"}},
		{TypeSetConnection, map[string]any{"server": "x", "port": 70000.0}},
		{"selfDestruct", map[string]any{}},
	}
	for i, c := range bad {
		if err := ValidateAttributes(c.typ, c.attrs); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("case %d (%s %v): want validation error, got %v", i, c.typ, c.attrs, err)
		}
	}
	good := []struct {
		typ   string
		attrs map[string]any
	}{
		{TypeCustom, map[string]any{"data": "DYD,000000#"}},
		{TypePositionPeriodic, map[string]any{"frequency": 30.0, "devicePassword": "123456"}},
		{TypeEngineStop, map[string]any{"noQueue": true}},
		{TypeSetConnection, map[string]any{"server": "gps.example.com", "port": 5023.0}},
	}
	for i, c := range good {
		if err := ValidateAttributes(c.typ, c.attrs); err != nil {
			t.Fatalf("good case %d: %v", i, err)
		}
	}
}

func TestTypesDiscovery(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	fresh := e.device(t, e.ta, "", "")
	ctx := ctxFor(admin(e.ta))
	all, err := e.s.Types(ctx, nil, false)
	if err != nil || len(all) != 46 {
		t.Fatalf("full catalog: %d %v", len(all), err)
	}
	ts, err := e.s.Types(ctx, &dev, false)
	if err != nil || len(ts) != 6 {
		t.Fatalf("protocol types: %+v %v", ts, err)
	}
	ts, _ = e.s.Types(ctx, &fresh, false)
	if len(ts) != 1 || ts[0].Type != TypeCustom {
		t.Fatalf("unknown protocol must offer custom only: %+v", ts)
	}
	ts, _ = e.s.Types(ctx, &dev, true)
	if len(ts) != 1 {
		t.Fatalf("text channel without encoder: %+v", ts)
	}
	if _, err := e.s.Types(ctxFor(operator(e.ta)), &dev, false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	if _, err := e.s.Types(ctxFor(admin(e.tb)), &dev, false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant device: %v", err)
	}
	if _, err := e.s.Types(context.Background(), nil, false); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
}

func TestSendOnlineAndIdempotency(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	sub := e.bus.Subscribe(16, contracts.TopicCommandUpdated)
	defer sub.Close()
	ctx := ctxFor(admin(e.ta))
	in := SendInput{DeviceID: dev, Type: TypePositionSingle}
	if _, _, err := e.s.Send(ctx, in, ""); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("missing Idempotency-Key: %v", err)
	}
	if _, _, err := e.s.Send(ctx, in, "bad key with spaces"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid Idempotency-Key: %v", err)
	}
	c, created, err := e.s.Send(ctx, in, "k-1")
	if err != nil || !created || c.State != StateDispatched || *c.DeliveredVia != ChannelTCP || c.TimeoutAt == nil {
		t.Fatalf("send: %+v %v", c, err)
	}
	if e.router.count() != 1 || e.router.last().ID != c.ID.String() || e.router.last().Type != TypePositionSingle {
		t.Fatalf("router: %+v", e.router.sent)
	}
	var states []string
	for _, tr := range c.Transitions {
		states = append(states, tr.ToState)
	}
	if strings.Join(states, ",") != "queued,authorized,dispatched" {
		t.Fatalf("transitions: %v", states)
	}
	again, created, err := e.s.Send(ctx, in, "k-1")
	if err != nil || created || again.ID != c.ID || e.router.count() != 1 {
		t.Fatalf("replay: %+v %v %v", again, created, err)
	}
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss}, "k-1"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("key reuse with different body: %v", err)
	}
	// the key is scoped per user
	other := admin(e.ta)
	c2, created, err := e.s.Send(ctxFor(other), in, "k-1")
	if err != nil || !created || c2.ID == c.ID {
		t.Fatalf("other user same key: %+v %v", c2, err)
	}
	if e.auditCount(t, "command.request") != 2 || e.auditCount(t, "command.dispatch") != 2 || e.auditCount(t, "command.authorize") != 2 {
		t.Fatal("audit records missing")
	}
	select {
	case env := <-sub.C:
		var u contracts.CommandUpdated
		if err := env.Decode(&u); err != nil || u.DeviceID != dev {
			t.Fatalf("command.updated: %+v %v", u, err)
		}
	default:
		t.Fatal("no command.updated published")
	}
	// unsupported by protocol / unknown type / invalid attributes
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeSetTimezone, Attributes: map[string]any{"timezone": "UTC"}}, "k-2"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unsupported type: %v", err)
	}
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: "nope"}, "k-3"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unknown type: %v", err)
	}
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle, Channel: "carrier-pigeon"}, "k-4"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad channel: %v", err)
	}
	// list & get
	items, _, err := e.s.List(ctx, ListFilter{DeviceID: &dev, Page: httpx.Page{Limit: 10}})
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %d %v", len(items), err)
	}
	if _, _, err := e.s.List(ctx, ListFilter{State: "bogus", Page: httpx.Page{Limit: 10}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad state filter: %v", err)
	}
	got, err := e.s.Get(ctx, c.ID)
	if err != nil || len(got.Transitions) != 3 {
		t.Fatalf("get: %+v %v", got, err)
	}
}

func TestOfflineQueueFlush(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	ctx := ctxFor(admin(e.ta))
	c1, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "q-1")
	if err != nil || c1.State != StateAuthorized || !c1.QueuedOffline || c1.Attempts != 0 {
		t.Fatalf("offline send: %+v %v", c1, err)
	}
	c2, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss}, "q-2")
	// noQueue fails immediately when offline (upstream KEY_NO_QUEUE)
	c3, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss, Attributes: map[string]any{"noQueue": true}}, "q-3")
	if c3.State != StateFailed {
		t.Fatalf("noQueue: %s", c3.State)
	}
	// lifecycle job does not dispatch while offline
	if st, err := e.s.RunLifecycle(context.Background()); err != nil || st.Dispatched != 0 {
		t.Fatalf("lifecycle offline: %+v %v", st, err)
	}
	if err := e.s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.router.setOnline(dev, true)
	e.router.callback(context.Background(), contracts.DeviceRef{TenantID: e.ta, DeviceID: dev})
	deadline := time.Now().Add(5 * time.Second)
	for e.router.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if e.router.count() != 2 || e.router.sent[0].ID != c1.ID.String() || e.router.sent[1].ID != c2.ID.String() {
		t.Fatalf("flush order: %+v", e.router.sent)
	}
	deadline = time.Now().Add(5 * time.Second)
	for len(e.em.ofType(contracts.EventQueuedCommandSent)) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	evs := e.em.ofType(contracts.EventQueuedCommandSent)
	if len(evs) != 2 || evs[0].Attributes["commandId"] != c1.ID.String() {
		t.Fatalf("queuedCommandSent: %+v", evs)
	}
	got, _ := e.s.Get(ctx, c1.ID)
	if got.State != StateDispatched {
		t.Fatalf("after flush: %s", got.State)
	}
	if n, _ := e.s.FlushDevice(context.Background(), e.ta, dev); n != 0 {
		t.Fatalf("second flush resent %d", n)
	}
}

func TestSMSDelivery(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "+6281234567890")
	nophone := e.device(t, e.ta, "gt06", "")
	ctx := ctxFor(admin(e.ta))
	e.safePosition(e.ta, dev)
	// custom is risky → approval; use a second admin to approve
	c, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeCustom, Channel: ChannelSMS,
		Attributes: map[string]any{"data": "RESET,{uniqueId}#"}}, "s-1")
	if err != nil || c.State != StatePendingApproval {
		t.Fatalf("sms custom: %+v %v", c, err)
	}
	c, err = e.s.Approve(ctxFor(admin(e.ta)), c.ID)
	if err != nil || c.State != StateAcknowledged || *c.DeliveredVia != ChannelSMS {
		t.Fatalf("sms after approval: %+v %v", c, err)
	}
	info, _ := e.devs.info(dev)
	if len(e.sms.msgs) != 1 || e.sms.msgs[0].phone != "+6281234567890" || e.sms.msgs[0].text != "RESET,"+info.UniqueID+"#" {
		t.Fatalf("sms: %+v", e.sms.msgs)
	}
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: nophone, Type: TypeCustom, Channel: ChannelSMS, Attributes: map[string]any{"data": "x"}}, "s-2"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("no phone: %v", err)
	}
	if _, _, err := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle, Channel: ChannelSMS}, "s-3"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("non-custom without text encoder: %v", err)
	}
	// SMS not configured
	e2 := setupWith(t, Options{}, func(d *Deps) { d.SMS = nil })
	dev2 := e2.device(t, e2.ta, "gt06", "+62811")
	if _, _, err := e2.s.Send(ctxFor(admin(e2.ta)), SendInput{DeviceID: dev2, Type: TypeCustom, Channel: ChannelSMS, Attributes: map[string]any{"data": "x"}}, "s-4"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("sms not configured: %v", err)
	}
	// text encoder path and gateway failure on a retryable type
	e3 := setupWith(t, Options{MaxRetries: 0}, func(d *Deps) { d.Text = fakeText{} })
	dev3 := e3.device(t, e3.ta, "gt06", "+62822")
	c3, _, err := e3.s.Send(ctxFor(admin(e3.ta)), SendInput{DeviceID: dev3, Type: TypePositionSingle, Channel: ChannelSMS}, "s-5")
	if err != nil || c3.State != StateAcknowledged || e3.sms.msgs[0].text != "WHERE#" {
		t.Fatalf("text encoder: %+v %v %+v", c3, err, e3.sms.msgs)
	}
	e3.sms.err = errors.New("gateway 500")
	c4, _, _ := e3.s.Send(ctxFor(admin(e3.ta)), SendInput{DeviceID: dev3, Type: TypePositionSingle, Channel: ChannelSMS}, "s-6")
	if c4.State != StateFailed || !strings.Contains(*c4.Error, "SMS send failed") {
		t.Fatalf("sms failure: %+v", c4)
	}
}

func TestPermissionsAndCrossTenant(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	op := operator(e.ta)
	opCtx := ctxFor(op)
	if _, _, err := e.s.Send(opCtx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "p-1"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("invisible device: %v", err)
	}
	e.acc.link(op.UserID, auth.ObjDevice, dev)
	if c, _, err := e.s.Send(opCtx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "p-1"); err != nil || c.State != StateDispatched {
		t.Fatalf("operator send: %+v %v", c, err)
	}
	viewer := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer}
	e.acc.link(viewer.UserID, auth.ObjDevice, dev)
	if _, _, err := e.s.Send(ctxFor(viewer), SendInput{DeviceID: dev, Type: TypePositionSingle}, "p-2"); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	limited := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator, LimitCommands: true}
	e.acc.link(limited.UserID, auth.ObjDevice, dev)
	if _, _, err := e.s.Send(ctxFor(limited), SendInput{DeviceID: dev, Type: TypePositionSingle}, "p-3"); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("limitCommands direct: %v", err)
	}
	if e.auditCount(t, "command.request") < 3 { // 1 success + denied attempts
		t.Fatal("denied requests must be audited")
	}
	// limitCommands may still send a visible saved command (upstream parity)
	sc, err := e.s.CreateSaved(ctxFor(admin(e.ta)), SavedInput{Description: Some("Locate"), Type: Some(TypePositionSingle)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.Send(ctxFor(limited), SendInput{DeviceID: dev, SavedCommandID: &sc.ID}, "p-4"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("saved command not linked to user: %v", err)
	}
	e.acc.link(limited.UserID, auth.ObjCommand, sc.ID)
	if c, _, err := e.s.Send(ctxFor(limited), SendInput{DeviceID: dev, SavedCommandID: &sc.ID}, "p-4"); err != nil || c.Type != TypePositionSingle {
		t.Fatalf("limitCommands saved: %+v %v", c, err)
	}
	// cross tenant: tenant B admin cannot send to, see or cancel tenant A commands
	b := ctxFor(admin(e.tb))
	if _, _, err := e.s.Send(b, SendInput{DeviceID: dev, Type: TypePositionSingle}, "x-1"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant send: %v", err)
	}
	items, _, _ := e.s.List(ctxFor(admin(e.ta)), ListFilter{Page: httpx.Page{Limit: 10}})
	if len(items) == 0 {
		t.Fatal("expected commands")
	}
	if _, err := e.s.Get(b, items[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if _, err := e.s.Cancel(b, items[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant cancel: %v", err)
	}
	if bl, _, _ := e.s.List(b, ListFilter{Page: httpx.Page{Limit: 10}}); len(bl) != 0 {
		t.Fatalf("cross-tenant list: %d", len(bl))
	}
	// another operator in the same tenant without the device link
	if _, err := e.s.Get(ctxFor(operator(e.ta)), items[0].ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked user get: %v", err)
	}
	if _, _, err := e.s.Send(context.Background(), SendInput{DeviceID: dev, Type: TypePositionSingle}, "a-1"); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
}

func TestRiskyApprovalAndSafeState(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	requester := admin(e.ta)
	rctx := ctxFor(requester)
	c, _, err := e.s.Send(rctx, SendInput{DeviceID: dev, Type: TypeEngineStop}, "r-1")
	if err != nil || c.State != StatePendingApproval || !c.Risky || e.router.count() != 0 {
		t.Fatalf("risky send: %+v %v", c, err)
	}
	if _, err := e.s.Approve(rctx, c.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("self approval: %v", err)
	}
	op := operator(e.ta)
	e.acc.link(op.UserID, auth.ObjDevice, dev)
	if _, err := e.s.Approve(ctxFor(op), c.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("non-admin approval: %v", err)
	}
	if _, err := e.s.Approve(ctxFor(admin(e.tb)), c.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant approval: %v", err)
	}
	approver := ctxFor(admin(e.ta))
	// no position at all → fail closed
	out, err := e.s.Approve(approver, c.ID)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != "unsafe_state" || out.State != StateFailed || e.router.count() != 0 {
		t.Fatalf("no position: %+v %v", out, err)
	}
	if rc, _ := he.Details.(map[string]any)["reasonCodes"].([]SafeReason); len(rc) != 1 || rc[0].Code != ReasonNoPosition || rc[0].Message == "" {
		t.Fatalf("no position reason codes: %#v", he.Details)
	}
	if msgs, _ := he.Details.(map[string]any)["reasons"].([]string); len(msgs) != 1 || !strings.Contains(msgs[0], "no position") {
		t.Fatalf("legacy reasons: %#v", he.Details)
	}
	if _, err := e.s.Approve(approver, c.ID); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("approve twice: %v", err)
	}
	cases := []struct {
		name string
		pos  contracts.Position
		want string
		code string
	}{
		{"moving", contracts.Position{FixTime: e.clock().Add(-5 * time.Second), Valid: true, Speed: 8}, "moving", ReasonDeviceMoving},
		{"stale", contracts.Position{FixTime: e.clock().Add(-10 * time.Minute), Valid: true}, "old", ReasonPositionStale},
		{"invalid", contracts.Position{FixTime: e.clock().Add(-5 * time.Second), Valid: false}, "valid", ReasonPositionInvalid},
		{"outdated", contracts.Position{FixTime: e.clock().Add(-5 * time.Second), Valid: true, Outdated: true}, "outdated", ReasonPositionOutdated},
	}
	for i, cs := range cases {
		cs.pos.TenantID, cs.pos.DeviceID = e.ta, dev
		e.pos.set(cs.pos)
		c, _, _ := e.s.Send(rctx, SendInput{DeviceID: dev, Type: TypeEngineStop}, "r-case-"+cs.name)
		out, err := e.s.Approve(approver, c.ID)
		if !errors.As(err, &he) || out.State != StateFailed || !strings.Contains(*out.Error, cs.want) {
			t.Fatalf("case %d %s: %+v %v", i, cs.name, out, err)
		}
		rc, _ := he.Details.(map[string]any)["reasonCodes"].([]SafeReason)
		if len(rc) != 1 || rc[0].Code != cs.code {
			t.Fatalf("case %s reason codes: %#v", cs.name, rc)
		}
		switch cs.code {
		case ReasonDeviceMoving:
			if rc[0].Params["speed"] != 8.0 || rc[0].Params["maxSpeed"] == nil {
				t.Fatalf("moving params: %#v", rc[0].Params)
			}
		case ReasonPositionStale:
			if rc[0].Params["ageSeconds"] != int64(600) || rc[0].Params["maxAgeSeconds"] == nil {
				t.Fatalf("stale params: %#v", rc[0].Params)
			}
		}
	}
	e.pos.err = errors.New("db down")
	c, _, _ = e.s.Send(rctx, SendInput{DeviceID: dev, Type: TypeEngineStop}, "r-err")
	if out, err := e.s.Approve(approver, c.ID); err == nil || out.State != StateFailed {
		t.Fatalf("position error must fail closed: %+v %v", out, err)
	}
	e.pos.err = nil
	e.safePosition(e.ta, dev)
	c, _, _ = e.s.Send(rctx, SendInput{DeviceID: dev, Type: TypeEngineStop}, "r-ok")
	out, err = e.s.Approve(approver, c.ID)
	if err != nil || out.State != StateDispatched || out.ApprovedBy == nil || e.router.count() != 1 {
		t.Fatalf("approved safe: %+v %v", out, err)
	}
	if e.auditCount(t, "command.reject_unsafe") != 6 || e.auditCount(t, "command.approve") < 7 {
		t.Fatalf("audit: unsafe=%d approve=%d", e.auditCount(t, "command.reject_unsafe"), e.auditCount(t, "command.approve"))
	}
	// cancel: only requester/admin, only open commands
	c, _, _ = e.s.Send(rctx, SendInput{DeviceID: dev, Type: TypeEngineResume}, "r-cancel")
	if _, err := e.s.Cancel(ctxFor(op), c.ID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("cancel by other operator: %v", err)
	}
	if got, err := e.s.Cancel(rctx, c.ID); err != nil || got.State != StateCancelled {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	if _, err := e.s.Cancel(rctx, c.ID); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("cancel twice: %v", err)
	}
	// without approval requirement the safe-state check happens at request time
	e2 := setupWith(t, Options{RiskyRequireApproval: false}, nil)
	dev2 := e2.device(t, e2.ta, "gt06", "")
	e2.router.setOnline(dev2, true)
	out, _, err = e2.s.Send(ctxFor(admin(e2.ta)), SendInput{DeviceID: dev2, Type: TypeRebootDevice}, "n-1")
	if !errors.As(err, &he) || he.Status != http.StatusConflict || out.State != StateFailed {
		t.Fatalf("unsafe without approval: %+v %v", out, err)
	}
	// positions source missing → fail closed
	e3 := setupWith(t, Options{RiskyRequireApproval: false}, func(d *Deps) { d.Positions = nil })
	dev3 := e3.device(t, e3.ta, "gt06", "")
	e3.router.setOnline(dev3, true)
	if _, _, err := e3.s.Send(ctxFor(admin(e3.ta)), SendInput{DeviceID: dev3, Type: TypeEngineStop}, "n-2"); !errors.As(err, &he) {
		t.Fatalf("no position reader: %v", err)
	}
}

func TestExpiryTimeoutRetry(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	ctx := ctxFor(admin(e.ta))
	// expiry of an offline queued command
	q, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "e-1")
	e.advance(61 * time.Minute)
	st, err := e.s.RunLifecycle(context.Background())
	if err != nil || st.Expired != 1 {
		t.Fatalf("expire: %+v %v", st, err)
	}
	if got, _ := e.s.Get(ctx, q.ID); got.State != StateExpired {
		t.Fatalf("expired state: %s", got.State)
	}
	// retryable timeout: re-dispatched up to maxRetries, then timeout
	e.router.setOnline(dev, true)
	c, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "e-2")
	if c.State != StateDispatched || c.Attempts != 1 {
		t.Fatalf("dispatch: %+v", c)
	}
	for attempt := 2; attempt <= 3; attempt++ {
		e.advance(61 * time.Second)
		st, err := e.s.RunLifecycle(context.Background())
		if err != nil || st.Retried != 1 || st.Dispatched != 1 {
			t.Fatalf("retry %d: %+v %v", attempt, st, err)
		}
		got, _ := e.s.Get(ctx, c.ID)
		if got.State != StateDispatched || got.Attempts != attempt {
			t.Fatalf("retry %d state: %+v", attempt, got)
		}
	}
	e.advance(61 * time.Second)
	st, _ = e.s.RunLifecycle(context.Background())
	got, _ := e.s.Get(ctx, c.ID)
	if st.TimedOut != 1 || got.State != StateTimeout || e.router.count() != 3 {
		t.Fatalf("final timeout: %+v %+v sent=%d", st, got, e.router.count())
	}
	// non-retryable type times out directly
	n, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss}, "e-3")
	e.advance(61 * time.Second)
	_, _ = e.s.RunLifecycle(context.Background())
	if got, _ := e.s.Get(ctx, n.ID); got.State != StateTimeout || got.Attempts != 1 {
		t.Fatalf("non-retryable timeout: %+v", got)
	}
	// transient write error on retryable type → backoff, then dispatched
	e.router.setErr(errors.New("broken pipe"))
	r, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "e-4")
	if r.State != StateAuthorized || r.NextAttemptAt == nil || r.Error == nil {
		t.Fatalf("transient failure: %+v", r)
	}
	e.router.setErr(nil)
	if st, _ := e.s.RunLifecycle(context.Background()); st.Dispatched != 0 {
		t.Fatal("dispatched before backoff elapsed")
	}
	e.advance(11 * time.Second)
	if st, _ := e.s.RunLifecycle(context.Background()); st.Dispatched != 1 {
		t.Fatalf("dispatch after backoff: %+v", st)
	}
	// non-retryable write error fails
	e.router.setErr(errors.New("broken pipe"))
	f, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss}, "e-5")
	if f.State != StateFailed {
		t.Fatalf("non-retryable write error: %+v", f)
	}
	e.router.setErr(protocol.ErrUnsupportedCommand)
	u, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "e-6")
	if u.State != StateFailed || !strings.Contains(*u.Error, "encode") {
		t.Fatalf("unsupported by encoder: %+v", u)
	}
	if e.auditCount(t, "command.timeout") != 2 || e.auditCount(t, "command.expire") != 1 || e.auditCount(t, "command.retry") != 2 {
		t.Fatal("lifecycle audit missing")
	}
}

func TestResultCorrelation(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	ctx := ctxFor(admin(e.ta))
	older, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "c-1")
	e.advance(time.Second)
	newer, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypeAlarmDismiss}, "c-2")
	ref := contracts.DeviceRef{TenantID: e.ta, DeviceID: dev}
	// latest dispatched without correlation
	if err := e.s.DeviceResult(context.Background(), ref, protocol.CommandResult{Result: "DISMISSED OK", Time: e.clock()}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.s.Get(ctx, newer.ID)
	if got.State != StateResult || *got.Result != "DISMISSED OK" || got.CompletedAt == nil {
		t.Fatalf("latest correlation: %+v", got)
	}
	// explicit correlation id
	if err := e.s.DeviceResult(context.Background(), ref, protocol.CommandResult{Correlation: older.ID.String(), Result: "Lat:-6.2", Time: e.clock().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.Get(ctx, older.ID); got.State != StateResult {
		t.Fatalf("explicit correlation: %+v", got)
	}
	// uncorrelated result still produces an event; replay dedupes
	res := protocol.CommandResult{Result: "unsolicited", Time: e.clock().Add(2 * time.Second)}
	_ = e.s.DeviceResult(context.Background(), ref, res)
	_ = e.s.DeviceResult(context.Background(), ref, res)
	evs := e.em.ofType(contracts.EventCommandResult)
	if len(evs) != 3 || evs[0].Attributes["commandId"] != newer.ID.String() || evs[2].Attributes["commandId"] != nil {
		t.Fatalf("commandResult events: %+v", evs)
	}
	// empty result acknowledges
	ack, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "c-3")
	_ = e.s.DeviceResult(context.Background(), ref, protocol.CommandResult{Time: e.clock()})
	if got, _ := e.s.Get(ctx, ack.ID); got.State != StateAcknowledged {
		t.Fatalf("ack: %+v", got)
	}
	// a result reported for a tenant B device never touches tenant A commands
	devB := e.device(t, e.tb, "gt06", "")
	pending, _, _ := e.s.Send(ctx, SendInput{DeviceID: dev, Type: TypePositionSingle}, "c-4")
	_ = e.s.DeviceResult(context.Background(), contracts.DeviceRef{TenantID: e.tb, DeviceID: devB},
		protocol.CommandResult{Correlation: pending.ID.String(), Result: "spoof"})
	if got, _ := e.s.Get(ctx, pending.ID); got.State != StateDispatched {
		t.Fatalf("cross-tenant correlation: %+v", got)
	}
	if err := e.s.DeviceResult(context.Background(), contracts.DeviceRef{}, protocol.CommandResult{}); err == nil {
		t.Fatal("result without device must error")
	}
	if e.auditCount(t, "command.result") != 3 {
		t.Fatalf("result audit: %d", e.auditCount(t, "command.result"))
	}
}

func TestSavedCommandsAndLinks(t *testing.T) {
	e := setup(t)
	ctx := ctxFor(admin(e.ta))
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	if _, err := e.s.CreateSaved(ctx, SavedInput{Description: Some("bad"), Type: Some(TypeCustom)}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("schema validation: %v", err)
	}
	if _, err := e.s.CreateSaved(ctx, SavedInput{Description: Some("bad"), Type: Some("warp")}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unknown type: %v", err)
	}
	locate, err := e.s.CreateSaved(ctx, SavedInput{Description: Some("Locate"), Type: Some(TypePositionSingle)})
	if err != nil || locate.LegacyID == 0 {
		t.Fatal(err)
	}
	tz, _ := e.s.CreateSaved(ctx, SavedInput{Description: Some("Timezone"), Type: Some(TypeSetTimezone), Attributes: Some(map[string]any{"timezone": "Asia/Jakarta"})})
	up, err := e.s.UpdateSaved(ctx, locate.ID, SavedInput{Description: Some("Locate now")})
	if err != nil || up.Description != "Locate now" {
		t.Fatalf("update: %+v %v", up, err)
	}
	links := e.s.Links()
	dl := links[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjCommand}]
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		if err := dl.Link(context.Background(), tx, e.ta, dev, locate.ID); err != nil {
			return err
		}
		return dl.Link(context.Background(), tx, e.ta, dev, tz.ID)
	}); err != nil {
		t.Fatal(err)
	}
	var owners []uuid.UUID
	_ = e.db.ReadTx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		var err error
		owners, err = dl.ListOwners(context.Background(), tx, e.ta, locate.ID)
		return err
	})
	if len(owners) != 1 || owners[0] != dev {
		t.Fatalf("ListOwners: %v", owners)
	}
	items, _, err := e.s.ListSaved(ctx, &dev, httpx.Page{Limit: 10})
	if err != nil || len(items) != 1 || items[0].ID != locate.ID { // setTimezone unsupported by gt06 fake
		t.Fatalf("saved for device: %+v %v", items, err)
	}
	if all, _, _ := e.s.ListSaved(ctx, nil, httpx.Page{Limit: 10}); len(all) != 2 {
		t.Fatalf("all saved: %d", len(all))
	}
	devB := e.device(t, e.tb, "gt06", "")
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return dl.Link(context.Background(), tx, e.ta, devB, locate.ID)
	}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant link: %v", err)
	}
	// system send for the notifications "command" channel, idempotent per key
	c1, err := e.s.SendSavedCommand(context.Background(), e.ta, locate.ID, dev, "notif:evt-1")
	if err != nil || c1.State != StateDispatched || c1.UserID != nil {
		t.Fatalf("system send: %+v %v", c1, err)
	}
	c2, _ := e.s.SendSavedCommand(context.Background(), e.ta, locate.ID, dev, "notif:evt-1")
	if c2.ID != c1.ID || e.router.count() != 1 {
		t.Fatal("system send not idempotent")
	}
	viewer := ctxFor(&auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleViewer})
	if _, err := e.s.CreateSaved(viewer, SavedInput{Description: Some("x"), Type: Some(TypePositionSingle)}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create saved: %v", err)
	}
	if _, err := e.s.GetSaved(ctxFor(operator(e.ta)), locate.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked saved read: %v", err)
	}
	if err := e.s.DeleteSaved(ctx, tz.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.GetSaved(ctx, tz.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("deleted saved: %v", err)
	}
}

func TestCommandsHTTP(t *testing.T) {
	e := setup(t)
	dev := e.device(t, e.ta, "gt06", "")
	e.router.setOnline(dev, true)
	r := chi.NewRouter()
	p := admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m := &Module{Service: e.s}
	m.Routes(r)
	if len(m.Jobs()) != 1 || len(m.Links()) != 2 || m.ResultSink() == nil {
		t.Fatal("capabilities")
	}
	do := func(method, path, body, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	body := `{"deviceId":"` + dev.String() + `","type":"positionSingle"}`
	if rec := do("POST", "/commands/send", body, ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing key: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/commands/send", body, "h-1"); rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/commands/send", body, "h-1"); rec.Code != http.StatusOK || rec.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d", rec.Code)
	}
	unsafe := `{"deviceId":"` + dev.String() + `","type":"engineStop"}`
	rec := do("POST", "/commands/send", unsafe, "h-2")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"pending_approval"`) {
		t.Fatalf("risky: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/commands/types?deviceId="+dev.String(), "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"engineStop"`) {
		t.Fatalf("types: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/commands?state=pending_approval", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"engineStop"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/commands/saved", `{"description":"Locate","type":"positionSingle"}`, ""); rec.Code != http.StatusCreated {
		t.Fatalf("saved create: %d %s", rec.Code, rec.Body)
	}
}
