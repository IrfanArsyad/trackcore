package notifications

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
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
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

// ------------------------------------------------------------ fakes

type fakeAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func (f *fakeAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links == nil {
		f.links = map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}
	}
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}
func (f *fakeAccess) Visible(_ context.Context, p *auth.Principal, t auth.ObjectType) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID{}, f.links[p.UserID][t]...), false, nil
}
func (f *fakeAccess) CanRead(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	ids, all, _ := f.Visible(ctx, p, t)
	if all {
		return nil
	}
	for _, x := range ids {
		if x == id {
			return nil
		}
	}
	return httpx.ErrNotFound
}
func (f *fakeAccess) CanWrite(ctx context.Context, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	return f.CanRead(ctx, p, t, id)
}
func (f *fakeAccess) GrantOwner(_ context.Context, _ pgx.Tx, p *auth.Principal, t auth.ObjectType, id uuid.UUID) error {
	f.link(p.UserID, t, id)
	return nil
}
func (f *fakeAccess) RevokeObject(context.Context, pgx.Tx, uuid.UUID, auth.ObjectType, uuid.UUID) error {
	return nil
}

var errUnused = errors.New("unused")

type fakeDirectory struct {
	devs   map[uuid.UUID]contracts.DeviceInfo
	parent map[uuid.UUID]uuid.UUID
}

func (f *fakeDirectory) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errUnused
}
func (f *fakeDirectory) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d, ok := f.devs[id]
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return d, nil
}
func (f *fakeDirectory) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errUnused
}
func (f *fakeDirectory) ListAll(context.Context, uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errUnused
}
func (f *fakeDirectory) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
	return nil, errUnused
}
func (f *fakeDirectory) GroupAncestors(_ context.Context, _ uuid.UUID, g uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{g}
	for {
		p, ok := f.parent[g]
		if !ok {
			return out, nil
		}
		out, g = append(out, p), p
	}
}
func (f *fakeDirectory) DevicesInGroups(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errUnused
}
func (f *fakeDirectory) SetStatus(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errUnused
}
func (f *fakeDirectory) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errUnused
}
func (f *fakeDirectory) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errUnused
}

type fakeUsers struct {
	mu     sync.Mutex
	users  map[uuid.UUID]contracts.UserInfo
	sees   map[uuid.UUID][]uuid.UUID // device -> users
	linked map[uuid.UUID][]uuid.UUID // notification -> users
}

func (f *fakeUsers) GetUser(_ context.Context, tenant, id uuid.UUID) (contracts.UserInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok || u.TenantID != tenant {
		return contracts.UserInfo{}, httpx.NotFound("user")
	}
	return u, nil
}
func (f *fakeUsers) UsersForDevice(_ context.Context, tenant, device uuid.UUID) ([]contracts.UserInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.UserInfo
	for _, id := range f.sees[device] {
		if u := f.users[id]; u.TenantID == tenant && !u.Disabled {
			out = append(out, u)
		}
	}
	return out, nil
}
func (f *fakeUsers) LinkedUsers(_ context.Context, tenant uuid.UUID, typ string, id uuid.UUID) ([]contracts.UserInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if typ != string(auth.ObjNotification) {
		return nil, errUnused
	}
	var out []contracts.UserInfo
	for _, uid := range f.linked[id] {
		if u := f.users[uid]; u.TenantID == tenant {
			out = append(out, u)
		}
	}
	return out, nil
}
func (f *fakeUsers) link(n, u uuid.UUID) {
	f.mu.Lock()
	f.linked[n] = append(f.linked[n], u)
	f.mu.Unlock()
}

type fakeCalendar struct{ active map[uuid.UUID]bool }

func (f fakeCalendar) Active(_ context.Context, _ uuid.UUID, id *uuid.UUID, _ time.Time) (bool, error) {
	if id == nil {
		return true, nil
	}
	a, ok := f.active[*id]
	if !ok {
		return false, errors.New("calendar unavailable")
	}
	return a, nil
}

// ------------------------------------------------------------ environment

type hookServer struct {
	mu     sync.Mutex
	status int
	bodies []string
	sigs   []string
	srv    *httptest.Server
}

func newHook(t *testing.T) *hookServer {
	h := &hookServer{status: 200}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, string(b))
		h.sigs = append(h.sigs, r.Header.Get(SignatureHeader))
		st := h.status
		h.mu.Unlock()
		w.WriteHeader(st)
	}))
	t.Cleanup(h.srv.Close)
	return h
}
func (h *hookServer) setStatus(s int) { h.mu.Lock(); h.status = s; h.mu.Unlock() }
func (h *hookServer) count() int      { h.mu.Lock(); defer h.mu.Unlock(); return len(h.bodies) }

type env struct {
	db       *pgtest.DB
	s        *Service
	acc      *fakeAccess
	dir      *fakeDirectory
	users    *fakeUsers
	bus      *eventbus.Bus
	smtp     *smtpServer
	sms      *capture
	hook     *hookServer
	ta, tb   uuid.UUID
	dev      uuid.UUID
	root     uuid.UUID
	child    uuid.UUID
	u1       contracts.UserInfo // admin, sees device, Indonesian
	u2       contracts.UserInfo // linked, cannot see device
	u3       contracts.UserInfo // disabled
	calOn    uuid.UUID
	calOff   uuid.UUID
	mu       sync.Mutex
	now      time.Time
	commands []string
}

func setup(t *testing.T) *env {
	db := pgtest.New(t)
	e := &env{db: db, acc: &fakeAccess{}, bus: eventbus.NewBus(), ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"), now: time.Now().UTC()}
	e.root, e.child, e.dev = uuid.New(), uuid.New(), uuid.New()
	db.Exec(t, `INSERT INTO device_groups (tenant_id, id, name) VALUES ($1,$2,'root')`, e.ta, e.root)
	db.Exec(t, `INSERT INTO device_groups (tenant_id, id, name, parent_id) VALUES ($1,$2,'child',$3)`, e.ta, e.child, e.root)
	db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name, group_id) VALUES ($1,$2,'dev-1','Truk <B1>',$3)`, e.ta, e.dev, e.child)
	g := e.child
	e.dir = &fakeDirectory{devs: map[uuid.UUID]contracts.DeviceInfo{e.dev: {ID: e.dev, TenantID: e.ta, UniqueID: "dev-1", Name: "Truk <B1>",
		GroupID: &g, Attributes: map[string]any{}}}, parent: map[uuid.UUID]uuid.UUID{e.child: e.root}}
	e.u1 = contracts.UserInfo{ID: uuid.New(), TenantID: e.ta, Email: "budi@example.com", Phone: "+62 811 111", Name: "Budi", Role: "admin",
		Attributes: map[string]any{"telegramChatId": "42"}, Preferences: map[string]any{"language": "id", "timezone": "Asia/Jakarta"}}
	e.u2 = contracts.UserInfo{ID: uuid.New(), TenantID: e.ta, Email: "sari@example.com", Name: "Sari", Attributes: map[string]any{}, Preferences: map[string]any{}}
	e.u3 = contracts.UserInfo{ID: uuid.New(), TenantID: e.ta, Email: "x@example.com", Disabled: true, Attributes: map[string]any{}, Preferences: map[string]any{}}
	e.users = &fakeUsers{users: map[uuid.UUID]contracts.UserInfo{e.u1.ID: e.u1, e.u2.ID: e.u2, e.u3.ID: e.u3},
		sees: map[uuid.UUID][]uuid.UUID{e.dev: {e.u1.ID, e.u3.ID}}, linked: map[uuid.UUID][]uuid.UUID{}}
	e.calOn, e.calOff = uuid.New(), uuid.New()
	srv, pool := newSMTPServer(t, false, true)
	e.smtp = srv
	e.sms = &capture{}
	smsSrv := httptest.NewServer(e.sms.handler(200, "ok"))
	t.Cleanup(smsSrv.Close)
	e.hook = newHook(t)
	cfg := config.NotificationsConfig{Channels: []string{"web", "mail", "sms", "telegram", "webhook", "push"}, MaxAttempts: 3, DefaultLanguage: "en",
		SMTP:    config.SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "noreply@example.com", StartTLS: true},
		SMS:     config.SMSConfig{URL: smsSrv.URL, Template: `{"to":"{phone}","text":"{message}"}`},
		Webhook: config.WebhookConfig{SigningSecret: config.SecretRef{Value: "whsec"}},
		WebPush: vapid(t)}
	e.s = NewService(Deps{DB: db.DB, Access: e.acc, Directory: e.dir, Users: e.users,
		Calendars: fakeCalendar{active: map[uuid.UUID]bool{e.calOn: true, e.calOff: false}}, Bus: e.bus, Egress: testPolicy,
		Config: cfg, SMTPTLS: &tls.Config{RootCAs: pool}, WebURL: "https://track.example.com/",
		Commands: func(_ context.Context, tenant, saved, device uuid.UUID, key string) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.commands = append(e.commands, saved.String()+"@"+device.String())
			return nil
		},
		Now: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }})
	return e
}

func (e *env) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }
func (e *env) clock() time.Time        { e.mu.Lock(); defer e.mu.Unlock(); return e.now }

func asAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func (e *env) rule(t *testing.T, in NotificationInput, recipients ...uuid.UUID) *Notification {
	n, err := e.s.Create(asAdmin(e.ta), in)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range recipients {
		e.users.link(n.ID, u)
	}
	return n
}

func (e *env) link(t *testing.T, owner auth.ObjectType, ownerID, nid uuid.UUID) {
	h := e.s.Links()[auth.LinkKey{Owner: owner, Property: auth.ObjNotification}]
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return h.Link(context.Background(), tx, e.ta, ownerID, nid)
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) event(typ string, attrs map[string]any) contracts.Event {
	if attrs == nil {
		attrs = map[string]any{}
	}
	return contracts.Event{ID: uuid.New(), TenantID: e.ta, DeviceID: e.dev, Type: typ, EventTime: e.clock(), Attributes: attrs}
}

func (e *env) deliveries(t *testing.T, ctx context.Context, f DeliveryFilter) []*Delivery {
	if f.Page.Limit == 0 {
		f.Page.Limit = 100
	}
	ds, _, err := e.s.Deliveries(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// ------------------------------------------------------------ tests

func TestRuleCRUDValidationPermissions(t *testing.T) {
	e := setup(t)
	ctx := asAdmin(e.ta)
	bad := map[string]NotificationInput{
		"type":          {Type: Some("selfDestruct"), Channels: Some([]string{"web"})},
		"no channels":   {Type: Some("deviceOnline")},
		"unknown chan":  {Type: Some("deviceOnline"), Channels: Some([]string{"carrier-pigeon"})},
		"dup chan":      {Type: Some("deviceOnline"), Channels: Some([]string{"web", "web"})},
		"alarm no list": {Type: Some("alarm"), Channels: Some([]string{"web"})},
		"alarm unknown": {Type: Some("alarm"), Channels: Some([]string{"web"}), Attributes: Some(map[string]any{"alarms": "sos,nuke"})},
		"webhook url":   {Type: Some("deviceOnline"), Channels: Some([]string{"webhook"})},
		"command id":    {Type: Some("deviceOnline"), Channels: Some([]string{"command"})},
		"geofence ids":  {Type: Some("geofenceEnter"), Channels: Some([]string{"web"}), Attributes: Some(map[string]any{"geofenceIds": "x"})},
	}
	for name, in := range bad {
		if _, err := e.s.Create(ctx, in); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	strict := NewService(Deps{DB: e.db.DB, Access: e.acc, Config: config.NotificationsConfig{Channels: []string{"webhook"},
		Webhook: config.WebhookConfig{SigningSecret: config.SecretRef{Value: "x"}}}})
	if _, err := strict.Create(ctx, NotificationInput{Type: Some("deviceOnline"), Channels: Some([]string{"webhook"}),
		Attributes: Some(map[string]any{"webhookUrl": "http://169.254.169.254/"})}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("SSRF webhook URL: %v", err)
	}
	if _, err := strict.Create(ctx, NotificationInput{Type: Some("deviceOnline"), Channels: Some([]string{"mail"})}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("disabled channel: %v", err)
	}
	n, err := e.s.Create(ctx, NotificationInput{Type: Some("alarm"), Channels: Some([]string{"web", "mail"}), Description: Some("SOS"),
		Attributes: Some(map[string]any{"alarms": []any{"sos", "fallDown"}})})
	if err != nil || n.LegacyID == 0 {
		t.Fatalf("create: %+v %v", n, err)
	}
	up, err := e.s.Update(ctx, n.ID, NotificationInput{Always: Some(true)})
	if err != nil || !up.Always || len(up.Channels) != 2 {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := e.s.Update(ctx, n.ID, NotificationInput{Channels: Some([]string{})}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("update invalid: %v", err)
	}
	types, _ := e.s.Types(ctx)
	if len(types) != len(contracts.EventTypes) {
		t.Fatalf("types: %d", len(types))
	}
	chans, _ := e.s.Channels(ctx)
	for _, c := range chans {
		if c.Channel != ChannelTelegram && c.Channel != ChannelPushover && c.Channel != ChannelFirebase &&
			c.Channel != ChannelTraccar && c.Channel != ChannelWhatsapp && (!c.Enabled || !c.Configured) {
			t.Fatalf("channel %+v should be available in test config", c)
		}
		if c.Channel == ChannelPush && c.PublicKey == "" {
			t.Fatal("vapid public key missing")
		}
	}
	// permissions
	op := &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator}
	opCtx := auth.WithPrincipal(context.Background(), op)
	if _, err := e.s.Get(opCtx, n.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked read: %v", err)
	}
	if err := e.s.Delete(opCtx, n.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unlinked delete: %v", err)
	}
	if items, _, _ := e.s.List(opCtx, httpx.Page{Limit: 10}); len(items) != 0 {
		t.Fatalf("unlinked list: %d", len(items))
	}
	viewer := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: op.UserID, TenantID: e.ta, Role: auth.RoleViewer})
	if _, err := e.s.Create(viewer, NotificationInput{Type: Some("deviceOnline"), Channels: Some([]string{"web"})}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := e.s.Get(context.Background(), n.ID); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	b := asAdmin(e.tb)
	if _, err := e.s.Get(b, n.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant read: %v", err)
	}
	if _, err := e.s.Update(b, n.ID, NotificationInput{Always: Some(false)}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant update: %v", err)
	}
	devB := uuid.New()
	e.db.Exec(t, `INSERT INTO devices (tenant_id, id, unique_id, name) VALUES ($1,$2,'b-dev','b')`, e.tb, devB)
	h := e.s.Links()[auth.LinkKey{Owner: auth.ObjDevice, Property: auth.ObjNotification}]
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		return h.Link(context.Background(), tx, e.ta, devB, n.ID)
	}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cross-tenant link: %v", err)
	}
	if err := e.s.Delete(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
}

func TestEventMatchingRecipientsAndChannels(t *testing.T) {
	e := setup(t)
	webSub := e.bus.Subscribe(16, contracts.TopicNotificationWeb)
	defer webSub.Close()
	// A: direct device link, web + webhook
	a := e.rule(t, NotificationInput{Type: Some("deviceOnline"), Channels: Some([]string{"web", "webhook"}),
		Attributes: Some(map[string]any{"webhookUrl": e.hook.srv.URL + "/hook"})}, e.u1.ID, e.u2.ID, e.u3.ID)
	e.link(t, auth.ObjDevice, e.dev, a.ID)
	// B: root group link (ancestry), alarm sos → mail
	b := e.rule(t, NotificationInput{Type: Some("alarm"), Channels: Some([]string{"mail"}),
		Attributes: Some(map[string]any{"alarms": "sos,fallDown"})}, e.u1.ID)
	e.link(t, auth.ObjGroup, e.root, b.ID)
	for _, c := range []struct {
		owner auth.ObjectType
		id    uuid.UUID
		want  uuid.UUID
	}{{auth.ObjDevice, a.ID, e.dev}, {auth.ObjGroup, b.ID, e.root}} {
		h := e.s.Links()[auth.LinkKey{Owner: c.owner, Property: auth.ObjNotification}]
		var owners []uuid.UUID
		_ = e.db.ReadTx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
			var err error
			owners, err = h.ListOwners(context.Background(), tx, e.ta, c.id)
			return err
		})
		if len(owners) != 1 || owners[0] != c.want {
			t.Fatalf("ListOwners %s: %v", c.owner, owners)
		}
	}
	// C: always, sms
	e.rule(t, NotificationInput{Type: Some("alarm"), Always: Some(true), Channels: Some([]string{"sms"}),
		Attributes: Some(map[string]any{"alarms": "sos"})}, e.u1.ID)
	// D: non-matching alarm subtype; E: inactive calendar; F: other device only
	e.rule(t, NotificationInput{Type: Some("alarm"), Always: Some(true), Channels: Some([]string{"web"}),
		Attributes: Some(map[string]any{"alarms": "tow"})}, e.u1.ID)
	e.rule(t, NotificationInput{Type: Some("alarm"), Always: Some(true), Channels: Some([]string{"web"}), CalendarID: Some(e.calOff),
		Attributes: Some(map[string]any{"alarms": "sos"})}, e.u1.ID)
	f := e.rule(t, NotificationInput{Type: Some("alarm"), Channels: Some([]string{"web"}), Attributes: Some(map[string]any{"alarms": "sos"})}, e.u1.ID)
	_ = f // not linked to the device

	// deviceOnline → rule A: web for u1 only (u2 cannot see the device, u3 disabled) + one webhook
	ev := e.event(contracts.EventDeviceOnline, nil)
	n, err := e.s.ProcessEvent(context.Background(), ev)
	if err != nil || n != 2 {
		t.Fatalf("deviceOnline deliveries: %d %v", n, err)
	}
	select {
	case env := <-webSub.C:
		var wn contracts.WebNotification
		_ = env.Decode(&wn)
		if wn.UserID != e.u1.ID || wn.EventID != ev.ID || !strings.Contains(wn.Message, "online pada") || wn.DeviceID != e.dev {
			t.Fatalf("web notification: %+v", wn)
		}
	default:
		t.Fatal("no web notification")
	}
	if e.hook.count() != 1 {
		t.Fatal("webhook not delivered")
	}
	var wb map[string]any
	_ = json.Unmarshal([]byte(e.hook.bodies[0]), &wb)
	if err := VerifySignature([]byte("whsec"), e.hook.sigs[0], []byte(e.hook.bodies[0]), time.Now(), 5*time.Minute); err != nil || wb["type"] != "deviceOnline" {
		t.Fatalf("webhook signature/body: %v %v", err, wb)
	}
	// replay creates nothing
	if n, _ := e.s.ProcessEvent(context.Background(), ev); n != 0 {
		t.Fatalf("replay created %d", n)
	}
	// alarm sos → B (mail via group ancestry) and C (always, sms)
	evA := e.event(contracts.EventAlarm, map[string]any{"alarm": "sos"})
	n, err = e.s.ProcessEvent(context.Background(), evA)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 { // mail + sms for u1
		t.Fatalf("alarm deliveries: %d", n)
	}
	if len(e.smtp.messages) != 1 || !strings.Contains(e.smtp.messages[0], "Truk &lt;B1&gt;") || !strings.Contains(e.smtp.messages[0], "budi@example.com") {
		t.Fatalf("mail: %v", e.smtp.messages)
	}
	if len(e.sms.bods) != 1 || !strings.Contains(e.sms.bods[0], "+62811111") || !strings.Contains(e.sms.bods[0], "alarm: SOS") {
		t.Fatalf("sms: %v", e.sms.bods)
	}
	// calendar evaluation errors are retried (event consumer error)
	e.rule(t, NotificationInput{Type: Some("alarm"), Always: Some(true), Channels: Some([]string{"web"}), CalendarID: Some(uuid.New()),
		Attributes: Some(map[string]any{"alarms": "fallDown"})}, e.u1.ID)
	if _, err := e.s.ProcessEvent(context.Background(), e.event(contracts.EventAlarm, map[string]any{"alarm": "fallDown"})); err == nil {
		t.Fatal("calendar failure must be retried")
	}
	// old events are skipped (upstream notificator.timeThreshold)
	old := e.event(contracts.EventDeviceOnline, nil)
	old.EventTime = e.clock().Add(-time.Hour)
	if n, _ := e.s.ProcessEvent(context.Background(), old); n != 0 {
		t.Fatalf("old event: %d", n)
	}
	// events of another tenant's device never match tenant A rules
	evB := e.event(contracts.EventDeviceOnline, nil)
	evB.TenantID = e.tb
	if n, _ := e.s.ProcessEvent(context.Background(), evB); n != 0 {
		t.Fatalf("cross-tenant event: %d", n)
	}
	// delivery history visibility
	all := e.deliveries(t, asAdmin(e.ta), DeliveryFilter{})
	if len(all) != 4 {
		t.Fatalf("admin history: %d", len(all))
	}
	// recipients are described by name/e-mail from the tenant's user directory
	// (a web delivery's recipient is the user id)
	described := 0
	for _, d := range all {
		if d.UserID == nil {
			continue
		}
		u := e.users.users[*d.UserID]
		if d.UserName != u.Name || d.UserEmail != u.Email {
			t.Fatalf("delivery %s recipient not described: %+v", d.Channel, d)
		}
		if d.Channel == ChannelWeb && d.Recipient != u.ID.String() {
			t.Fatalf("web recipient: %+v", d)
		}
		described++
	}
	if described == 0 {
		t.Fatal("no user deliveries to describe")
	}
	mine := e.deliveries(t, auth.WithPrincipal(context.Background(), &auth.Principal{UserID: e.u2.ID, TenantID: e.ta, Role: auth.RoleOperator}), DeliveryFilter{})
	if len(mine) != 0 {
		t.Fatalf("u2 sees %d deliveries", len(mine))
	}
	if ds := e.deliveries(t, asAdmin(e.tb), DeliveryFilter{}); len(ds) != 0 {
		t.Fatalf("cross-tenant history: %d", len(ds))
	}
	if _, _, err := e.s.Deliveries(asAdmin(e.ta), DeliveryFilter{Status: "lost", Page: httpx.Page{Limit: 1}}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad status filter: %v", err)
	}
}

func TestRetryBackoffAndDeadLetter(t *testing.T) {
	e := setup(t)
	r := e.rule(t, NotificationInput{Type: Some("deviceOffline"), Always: Some(true), Channels: Some([]string{"webhook"}),
		Attributes: Some(map[string]any{"webhookUrl": e.hook.srv.URL})})
	_ = r
	e.hook.setStatus(503)
	if _, err := e.s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceOffline, nil)); err != nil {
		t.Fatal(err)
	}
	d := e.deliveries(t, asAdmin(e.ta), DeliveryFilter{})[0]
	if d.Status != StatusFailed || d.Attempts != 1 || d.ResponseStatus == nil || *d.ResponseStatus != 503 || !d.NextAttemptAt.After(e.clock()) {
		t.Fatalf("first failure: %+v", d)
	}
	if n, _ := e.s.RetryDue(context.Background()); n != 0 {
		t.Fatal("retried before backoff")
	}
	e.advance(2 * time.Second)
	if n, _ := e.s.RetryDue(context.Background()); n != 1 {
		t.Fatal("not retried after backoff")
	}
	d = e.deliveries(t, asAdmin(e.ta), DeliveryFilter{})[0]
	if d.Status != StatusFailed || d.Attempts != 2 || d.NextAttemptAt.Sub(e.clock()) < 2*time.Second {
		t.Fatalf("second failure (exponential): %+v", d)
	}
	e.advance(10 * time.Second)
	_, _ = e.s.RetryDue(context.Background())
	d = e.deliveries(t, asAdmin(e.ta), DeliveryFilter{})[0]
	if d.Status != StatusDead || d.Attempts != 3 {
		t.Fatalf("maxAttempts must dead-letter: %+v", d)
	}
	// success after transient failure
	e.hook.setStatus(500)
	_, _ = e.s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceOffline, nil))
	e.hook.setStatus(204)
	e.advance(5 * time.Second)
	_, _ = e.s.RetryDue(context.Background())
	sent := e.deliveries(t, asAdmin(e.ta), DeliveryFilter{Status: StatusSent})
	if len(sent) != 1 || sent[0].SentAt == nil || sent[0].Attempts != 2 {
		t.Fatalf("recovered delivery: %+v", sent)
	}
	// permanent errors (410) are dead immediately
	e.hook.setStatus(410)
	_, _ = e.s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceOffline, nil))
	if dead := e.deliveries(t, asAdmin(e.ta), DeliveryFilter{Status: StatusDead}); len(dead) != 2 || dead[0].Attempts != 1 {
		t.Fatalf("permanent failure: %+v", dead)
	}
	// crash recovery: a queued delivery whose lease expired is picked up
	e.hook.setStatus(200)
	e.db.Exec(t, `INSERT INTO notification_deliveries (tenant_id, dedupe_key, event_type, channel, recipient, next_attempt_at, payload)
		VALUES ($1, 'orphan', 'deviceOffline', 'webhook', $2, $3, '{"subject":"s","digest":"d","webhook":{"x":1}}')`,
		e.ta, e.hook.srv.URL, e.clock().Add(-time.Second))
	if n, _ := e.s.RetryDue(context.Background()); n != 1 {
		t.Fatalf("orphan not recovered: %d", n)
	}
	// purge removes old finished history only
	e.advance(31 * 24 * time.Hour)
	if n, err := e.s.Purge(context.Background()); err != nil || n == 0 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

func TestCommandChannel(t *testing.T) {
	e := setup(t)
	saved := uuid.New()
	e.rule(t, NotificationInput{Type: Some("geofenceEnter"), Always: Some(true), Channels: Some([]string{"command"}), CommandID: Some(saved),
		Attributes: Some(map[string]any{"geofenceIds": []any{uuid.Nil.String()}})})
	gf := uuid.New()
	ev := e.event(contracts.EventGeofenceEnter, nil)
	ev.GeofenceID = &gf
	if n, _ := e.s.ProcessEvent(context.Background(), ev); n != 0 {
		t.Fatal("geofence filter must exclude other geofences")
	}
	e.rule(t, NotificationInput{Type: Some("geofenceExit"), Always: Some(true), Channels: Some([]string{"command"}), CommandID: Some(saved)})
	if n, err := e.s.ProcessEvent(context.Background(), e.event(contracts.EventGeofenceExit, nil)); err != nil || n != 1 {
		t.Fatalf("command delivery: %d %v", n, err)
	}
	if len(e.commands) != 1 || e.commands[0] != saved.String()+"@"+e.dev.String() {
		t.Fatalf("commands: %v", e.commands)
	}
}

func TestTestNotificationAndTemplatesAPI(t *testing.T) {
	e := setup(t)
	u1 := &auth.Principal{UserID: e.u1.ID, TenantID: e.ta, Role: auth.RoleAdmin, Method: auth.MethodSession}
	ctx := auth.WithPrincipal(context.Background(), u1)
	res, err := e.s.Test(ctx, TestInput{Channel: ChannelMail})
	if err != nil || len(res) != 1 || res[0].Status != StatusSent || res[0].Recipient != "budi@example.com" {
		t.Fatalf("test mail: %+v %v", res, err)
	}
	if !strings.Contains(e.smtp.messages[0], "Notifikasi uji") {
		t.Fatal("test mail not localized")
	}
	res, err = e.s.Test(ctx, TestInput{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range res {
		got[r.Channel] = r.Status
	}
	if got[ChannelWeb] != StatusSent || got[ChannelSMS] != StatusSent || got[ChannelPush] != "skipped" {
		t.Fatalf("test all: %+v", res)
	}
	res, _ = e.s.Test(ctx, TestInput{Channel: ChannelWebhook, WebhookURL: e.hook.srv.URL})
	if res[0].Status != StatusSent || e.hook.count() != 1 {
		t.Fatalf("test webhook: %+v", res)
	}
	if _, err := e.s.Test(ctx, TestInput{Channel: "fax"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("unknown channel: %v", err)
	}
	for i := 0; i < 5; i++ {
		_, err = e.s.Test(ctx, TestInput{Channel: ChannelWeb})
	}
	if !errors.Is(err, httpx.ErrRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
	// templates
	view, err := e.s.Template(ctx, "deviceOnline", "id")
	if err != nil || view.Source != "default" || !strings.Contains(view.Digest, "online pada") {
		t.Fatalf("default template: %+v %v", view, err)
	}
	op := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleManager})
	if _, err := e.s.PutTemplate(op, "deviceOnline", "id", TemplateInput{Subject: "x", Digest: "y"}); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("non-admin put: %v", err)
	}
	if _, err := e.s.PutTemplate(ctx, "deviceOnline", "id", TemplateInput{Subject: "{{.Nope}}", Digest: "y"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid template: %v", err)
	}
	if _, err := e.s.PutTemplate(ctx, "bogus", "id", TemplateInput{Subject: "x", Digest: "y"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad type: %v", err)
	}
	if _, err := e.s.PutTemplate(ctx, "deviceOnline", "fr", TemplateInput{Subject: "x", Digest: "y"}); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad language: %v", err)
	}
	view, err = e.s.PutTemplate(ctx, "deviceOnline", "id", TemplateInput{Subject: "AKTIF {{.Device.Name}}", Digest: "Kendaraan {{.Device.Name}} aktif"})
	if err != nil || view.Source != "tenant" {
		t.Fatalf("put: %+v %v", view, err)
	}
	e.rule(t, NotificationInput{Type: Some("deviceOnline"), Always: Some(true), Channels: Some([]string{"web"})}, e.u1.ID)
	sub := e.bus.Subscribe(4, contracts.TopicNotificationWeb)
	defer sub.Close()
	_, _ = e.s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceOnline, nil))
	env := <-sub.C
	var wn contracts.WebNotification
	_ = env.Decode(&wn)
	if wn.Title != "AKTIF Truk <B1>" || wn.Message != "Kendaraan Truk <B1> aktif" {
		t.Fatalf("override not used: %+v", wn)
	}
	list, _ := e.s.Templates(ctx)
	if len(list.Overrides) != 1 || len(list.Types) != len(contracts.EventTypes)+1 {
		t.Fatalf("template list: %+v", list)
	}
	if v, _ := e.s.Template(asAdmin(e.tb), "deviceOnline", "id"); v.Source != "default" {
		t.Fatal("override leaked to another tenant")
	}
	if err := e.s.DeleteTemplate(ctx, "deviceOnline", "id"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteTemplate(ctx, "deviceOnline", "id"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestPushSubscriptionAndDelivery(t *testing.T) {
	e := setup(t)
	pushes := 0
	status := 201
	var mu sync.Mutex
	ps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pushes++
		st := status
		mu.Unlock()
		w.WriteHeader(st)
	}))
	defer ps.Close()
	p, a := browserKeys(t)
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: e.u1.ID, TenantID: e.ta, Role: auth.RoleAdmin})
	in := SubscribeInput{Endpoint: ps.URL + "/sub/1"}
	in.Keys.P256dh, in.Keys.Auth = p, a
	sub, err := e.s.Subscribe(ctx, in, "Firefox")
	if err != nil || sub.UserID != e.u1.ID {
		t.Fatalf("subscribe: %+v %v", sub, err)
	}
	bad := in
	bad.Keys.Auth = "short"
	if _, err := e.s.Subscribe(ctx, bad, ""); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid keys: %v", err)
	}
	e.rule(t, NotificationInput{Type: Some("ignitionOn"), Always: Some(true), Channels: Some([]string{"push"}), Attributes: Some(map[string]any{"priority": true})}, e.u1.ID)
	if n, err := e.s.ProcessEvent(context.Background(), e.event(contracts.EventIgnitionOn, nil)); err != nil || n != 1 || pushes != 1 {
		t.Fatalf("push: %d %v %d", n, err, pushes)
	}
	mu.Lock()
	status = 410
	mu.Unlock()
	_, _ = e.s.ProcessEvent(context.Background(), e.event(contracts.EventIgnitionOn, nil))
	if n, _ := e.s.ProcessEvent(context.Background(), e.event(contracts.EventIgnitionOn, nil)); n != 0 {
		t.Fatal("expired subscription must be removed")
	}
	if err := e.s.Unsubscribe(ctx, in.Endpoint); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unsubscribe removed: %v", err)
	}
	if _, err := e.s.Subscribe(context.Background(), in, ""); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous subscribe: %v", err)
	}
}

func TestConsumerAndHTTP(t *testing.T) {
	e := setup(t)
	e.rule(t, NotificationInput{Type: Some("deviceStopped"), Always: Some(true), Channels: Some([]string{"web"})}, e.u1.ID)
	ob := outbox.New(e.db.DB, outbox.Options{}, nil)
	if err := ob.Register(e.s.Consumer()); err != nil {
		t.Fatal(err)
	}
	ev := e.event(contracts.EventDeviceStopped, nil)
	envl, _ := eventbus.NewKeyed("ev:"+ev.ID.String(), contracts.TopicEventCreated, 1, e.ta, ev.EventTime, ev)
	if err := e.db.Tx(context.Background(), database.Tenant(e.ta), func(tx pgx.Tx) error {
		_, err := ob.Enqueue(context.Background(), tx, envl, e.dev.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := ob.RunOnce(context.Background(), ConsumerName); err != nil || n != 1 {
		t.Fatalf("outbox: %d %v", n, err)
	}
	if ds := e.deliveries(t, asAdmin(e.ta), DeliveryFilter{EventID: &ev.ID}); len(ds) != 1 || ds[0].Status != StatusSent {
		t.Fatalf("consumer deliveries: %+v", ds)
	}
	bad, _ := eventbus.NewWithID(uuid.NewString(), contracts.TopicEventCreated, 1, e.ta, time.Now(), []byte(`{"type":5}`))
	var perm outbox.PermanentError
	if err := e.s.handleEvent(context.Background(), bad); !errors.As(err, &perm) {
		t.Fatalf("bad payload: %v", err)
	}

	r := chi.NewRouter()
	p := pgtest.Admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m := &Module{Service: e.s}
	m.Routes(r)
	// consumers: event.created dispatch + calendar.deleted reference cleanup
	if len(m.Consumers()) != 2 || len(m.Jobs()) != 2 || len(m.Links()) != 2 || m.Mailer() == nil || m.SMS() == nil {
		t.Fatalf("capabilities: consumers=%d jobs=%d links=%d mailer=%v sms=%v",
			len(m.Consumers()), len(m.Jobs()), len(m.Links()), m.Mailer() != nil, m.SMS() != nil)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	for _, path := range []string{"/notifications", "/notifications/types", "/notifications/channels", "/notifications/deliveries",
		"/notifications/templates", "/notifications/templates/alarm.sos/en"} {
		if rec := do("GET", path, ""); rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := do("POST", "/notifications", `{"type":"deviceOnline","channels":["web"]}`); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do("GET", "/notifications/templates/nope/en", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad template key: %d", rec.Code)
	}
	if rec := do("GET", "/notifications/deliveries?eventId=zzz", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad eventId: %d", rec.Code)
	}
}

// Regression: webhook availability does not depend on a global signing
// secret; rules may carry their own (masked in API output).
func TestWebhookPerRuleSecret(t *testing.T) {
	e := setup(t)
	d := e.s.d
	d.Config.Webhook = config.WebhookConfig{}
	s := NewService(d)
	ctx := asAdmin(e.ta)
	chans, _ := s.Channels(ctx)
	for _, c := range chans {
		if c.Channel == ChannelWebhook && (!c.Enabled || !c.Configured) {
			t.Fatalf("webhook must be available: %+v", c)
		}
	}
	base := map[string]any{"webhookUrl": e.hook.srv.URL}
	in := func(attrs map[string]any) NotificationInput {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range attrs {
			m[k] = v
		}
		return NotificationInput{Type: Some("deviceMoving"), Always: Some(true), Channels: Some([]string{"webhook"}), Attributes: Some(m)}
	}
	if _, err := s.Create(ctx, in(nil)); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("no secret anywhere: %v", err)
	}
	if _, err := s.Create(ctx, in(map[string]any{"webhookSecret": "short"})); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("short secret: %v", err)
	}
	const secret = "rule-secret-0123456789"
	n, err := s.Create(ctx, in(map[string]any{"webhookSecret": secret}))
	if err != nil || n.Attributes["webhookSecret"] != SecretMask {
		t.Fatalf("create: %+v %v", n, err)
	}
	got, _ := s.Get(ctx, n.ID)
	list, _, _ := s.List(ctx, httpx.Page{Limit: 10})
	if got.Attributes["webhookSecret"] != SecretMask || list[0].Attributes["webhookSecret"] != SecretMask {
		t.Fatal("secret not masked")
	}
	// round trip of the masked value keeps the stored secret
	if _, err := s.Update(ctx, n.ID, NotificationInput{Attributes: Some(got.Attributes)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessEvent(context.Background(), e.event(contracts.EventDeviceMoving, nil)); err != nil {
		t.Fatal(err)
	}
	e.hook.mu.Lock()
	body, sig := e.hook.bodies[0], e.hook.sigs[0]
	e.hook.mu.Unlock()
	if err := VerifySignature([]byte(secret), sig, []byte(body), time.Now(), 5*time.Minute); err != nil {
		t.Fatalf("signed with per-rule secret: %v", err)
	}
	if strings.Contains(body, secret) {
		t.Fatal("secret leaked into webhook body")
	}
}

// Regression: POST /notifications/test decodes a body of unknown length.
func TestTestEndpointBodyFraming(t *testing.T) {
	e := setup(t)
	r := chi.NewRouter()
	p := &auth.Principal{UserID: e.u1.ID, TenantID: e.ta, Role: auth.RoleAdmin, Method: auth.MethodSession}
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	(&Module{Service: e.s}).Routes(r)
	post := func(body string, length int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/notifications/test", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = length
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := post(`{"channel":"fax"}`, -1); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("chunked body ignored: %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"channel":"fax"}`, 0); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown-length body ignored: %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"channel":"web"}`, -1); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channel":"web"`) ||
		strings.Contains(rec.Body.String(), `"channel":"mail"`) {
		t.Fatalf("channel from chunked body: %d %s", rec.Code, rec.Body)
	}
	if rec := post(``, 0); rec.Code != http.StatusOK {
		t.Fatalf("empty body: %d %s", rec.Code, rec.Body)
	}
}
