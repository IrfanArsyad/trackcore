package commands

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
	"trackcore/internal/protocol"
)

type fakeAccess struct {
	mu    sync.Mutex
	links map[uuid.UUID]map[auth.ObjectType][]uuid.UUID
}

func newFakeAccess() *fakeAccess {
	return &fakeAccess{links: map[uuid.UUID]map[auth.ObjectType][]uuid.UUID{}}
}

func (f *fakeAccess) link(user uuid.UUID, t auth.ObjectType, id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links[user] == nil {
		f.links[user] = map[auth.ObjectType][]uuid.UUID{}
	}
	f.links[user][t] = append(f.links[user][t], id)
}

func has(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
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
	if all || has(ids, id) {
		return nil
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

// fakeDevices implements auth.DeviceAccess and contracts.DeviceDirectory.
type fakeDevices struct {
	acc  *fakeAccess
	mu   sync.Mutex
	devs map[uuid.UUID]contracts.DeviceInfo
}

func (f *fakeDevices) info(id uuid.UUID) (contracts.DeviceInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devs[id]
	return d, ok
}

func (f *fakeDevices) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	d, ok := f.info(id)
	if !ok || d.TenantID != p.TenantID {
		return httpx.NotFound("device")
	}
	if p.IsAdmin() {
		return nil
	}
	return f.acc.CanRead(ctx, p, auth.ObjDevice, id)
}
func (f *fakeDevices) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	return f.CanReadDevice(ctx, p, id)
}
func (f *fakeDevices) VisibleDevices(ctx context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	if p.IsAdmin() {
		return nil, true, nil
	}
	ids, _, err := f.acc.Visible(ctx, p, auth.ObjDevice)
	return ids, false, err
}

var errUnused = errors.New("not used")

func (f *fakeDevices) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errUnused
}
func (f *fakeDevices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	d, ok := f.info(id)
	if !ok || d.TenantID != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	return d, nil
}
func (f *fakeDevices) GetMany(context.Context, uuid.UUID, []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errUnused
}
func (f *fakeDevices) ListAll(context.Context, uuid.UUID) ([]contracts.DeviceInfo, error) {
	return nil, errUnused
}
func (f *fakeDevices) EffectiveAttributes(context.Context, uuid.UUID, uuid.UUID) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeDevices) GroupAncestors(_ context.Context, _ uuid.UUID, g uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{g}, nil
}
func (f *fakeDevices) DevicesInGroups(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, errUnused
}
func (f *fakeDevices) SetStatus(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errUnused
}
func (f *fakeDevices) MarkUpdate(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string, time.Time) error {
	return errUnused
}
func (f *fakeDevices) RegisterUnknown(context.Context, uuid.UUID, string, string, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errUnused
}

// fakeCatalog maps protocol → supported command types.
type fakeCatalog map[string][]string

func (c fakeCatalog) SupportedCommands(p string) []string { return c[p] }

// fakeRouter simulates the gateway session router.
type fakeRouter struct {
	mu       sync.Mutex
	online   map[uuid.UUID]bool
	sent     []protocol.Command
	err      error
	callback func(context.Context, contracts.DeviceRef)
}

func (r *fakeRouter) setOnline(id uuid.UUID, on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.online == nil {
		r.online = map[uuid.UUID]bool{}
	}
	r.online[id] = on
}
func (r *fakeRouter) Session(id uuid.UUID) (contracts.SessionInfo, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return contracts.SessionInfo{DeviceID: id}, r.online[id]
}
func (r *fakeRouter) SendCommand(_ context.Context, id uuid.UUID, cmd protocol.Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.online[id] {
		return contracts.ErrDeviceOffline
	}
	if r.err != nil {
		return r.err
	}
	r.sent = append(r.sent, cmd)
	return nil
}
func (r *fakeRouter) OnConnect(cb func(context.Context, contracts.DeviceRef)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.callback = cb
}
func (r *fakeRouter) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.sent) }
func (r *fakeRouter) last() protocol.Command {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sent[len(r.sent)-1]
}
func (r *fakeRouter) setErr(err error) { r.mu.Lock(); r.err = err; r.mu.Unlock() }

type smsMsg struct{ phone, text string }

type fakeSMS struct {
	mu   sync.Mutex
	msgs []smsMsg
	err  error
}

func (f *fakeSMS) SendSMS(_ context.Context, phone, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.msgs = append(f.msgs, smsMsg{phone, text})
	return nil
}

// fakePositions returns configured latest positions.
type fakePositions struct {
	mu     sync.Mutex
	latest map[uuid.UUID]contracts.Position
	err    error
}

func (f *fakePositions) set(p contracts.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.latest == nil {
		f.latest = map[uuid.UUID]contracts.Position{}
	}
	f.latest[p.DeviceID] = p
}
func (f *fakePositions) Get(context.Context, uuid.UUID, int64) (contracts.Position, error) {
	return contracts.Position{}, errUnused
}
func (f *fakePositions) Latest(_ context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]contracts.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []contracts.Position
	for _, id := range ids {
		if p, ok := f.latest[id]; ok && p.TenantID == tenant {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakePositions) LatestAll(context.Context, uuid.UUID) ([]contracts.Position, error) {
	return nil, errUnused
}
func (f *fakePositions) Range(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time, int, *contracts.Cursor) ([]contracts.Position, error) {
	return nil, errUnused
}
func (f *fakePositions) Previous(context.Context, uuid.UUID, uuid.UUID, time.Time) (*contracts.Position, error) {
	return nil, errUnused
}
func (f *fakePositions) UpdateAddress(context.Context, uuid.UUID, int64, time.Time, string) error {
	return errUnused
}

type fakeEmitter struct {
	mu     sync.Mutex
	keys   map[string]bool
	events []contracts.NewEvent
}

func (f *fakeEmitter) Emit(_ context.Context, _ pgx.Tx, ev contracts.NewEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.keys == nil {
		f.keys = map[string]bool{}
	}
	if f.keys[ev.Key] {
		return false, nil
	}
	f.keys[ev.Key] = true
	f.events = append(f.events, ev)
	return true, nil
}

func (f *fakeEmitter) ofType(t string) []contracts.NewEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []contracts.NewEvent
	for _, e := range f.events {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}

type fakeText struct{}

func (fakeText) EncodeText(proto string, cmd protocol.Command) (string, error) {
	if cmd.Type == TypePositionSingle {
		return "WHERE#", nil
	}
	return "", protocol.ErrUnsupportedCommand
}
