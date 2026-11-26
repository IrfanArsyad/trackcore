package maintenance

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
)

// fakeAccess is an in-memory permission graph (pattern from devices tests).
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
	acc    *fakeAccess
	mu     sync.Mutex
	tenant map[uuid.UUID]uuid.UUID // device -> tenant
	group  map[uuid.UUID]uuid.UUID // device -> group
	parent map[uuid.UUID]uuid.UUID // group -> parent
}

func newFakeDevices(acc *fakeAccess) *fakeDevices {
	return &fakeDevices{acc: acc, tenant: map[uuid.UUID]uuid.UUID{}, group: map[uuid.UUID]uuid.UUID{}, parent: map[uuid.UUID]uuid.UUID{}}
}

func (f *fakeDevices) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	f.mu.Lock()
	t := f.tenant[id]
	f.mu.Unlock()
	if t != p.TenantID {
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

var errUnused = errors.New("not used in tests")

func (f *fakeDevices) ResolveUniqueID(context.Context, string) (contracts.DeviceRef, error) {
	return contracts.DeviceRef{}, errUnused
}
func (f *fakeDevices) Get(_ context.Context, tenant, id uuid.UUID) (contracts.DeviceInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tenant[id] != tenant {
		return contracts.DeviceInfo{}, httpx.NotFound("device")
	}
	info := contracts.DeviceInfo{ID: id, TenantID: tenant, Name: "dev", Attributes: map[string]any{}}
	if g, ok := f.group[id]; ok {
		info.GroupID = &g
	}
	return info, nil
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
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []uuid.UUID{g}
	for {
		p, ok := f.parent[g]
		if !ok {
			return out, nil
		}
		out, g = append(out, p), p
	}
}

// DevicesInGroups returns devices whose group or an ancestor is in groups.
func (f *fakeDevices) DevicesInGroups(_ context.Context, tenant uuid.UUID, groups []uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []uuid.UUID
	for dev, g := range f.group {
		if f.tenant[dev] != tenant {
			continue
		}
		for cur, ok := g, true; ok; cur, ok = f.parent[cur] {
			if has(groups, cur) {
				out = append(out, dev)
				break
			}
		}
	}
	return out, nil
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

// fakeEmitter records events and dedupes by key (events module contract).
type fakeEmitter struct {
	mu     sync.Mutex
	keys   map[string]bool
	events []contracts.NewEvent
	fail   error
}

func (f *fakeEmitter) Emit(_ context.Context, _ pgx.Tx, ev contracts.NewEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return false, f.fail
	}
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

func (f *fakeEmitter) list() []contracts.NewEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]contracts.NewEvent{}, f.events...)
}
