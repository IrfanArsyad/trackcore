package app

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// Late-binding proxies resolve construction cycles between modules
// (ADR-008: explicit setters / proxies instead of a service locator). Each
// proxy is bound exactly once during wiring, before any module starts.

var errUnbound = errors.New("app: dependency not wired")

type slot[T any] struct{ v atomic.Pointer[T] }

func (s *slot[T]) set(v T) { s.v.Store(&v) }
func (s *slot[T]) get() (T, bool) {
	p := s.v.Load()
	if p == nil {
		var zero T
		return zero, false
	}
	return *p, true
}

type mailerProxy struct{ slot[contracts.Mailer] }

func (p *mailerProxy) SendMail(ctx context.Context, m contracts.Mail) error {
	if v, ok := p.get(); ok && v != nil {
		return v.SendMail(ctx, m)
	}
	return errUnbound
}

type smsProxy struct{ slot[contracts.SMSSender] }

func (p *smsProxy) SendSMS(ctx context.Context, phone, text string) error {
	if v, ok := p.get(); ok && v != nil {
		return v.SendSMS(ctx, phone, text)
	}
	return errUnbound
}

type emitterProxy struct{ slot[contracts.EventEmitter] }

func (p *emitterProxy) Emit(ctx context.Context, tx pgx.Tx, ev contracts.NewEvent) (bool, error) {
	if v, ok := p.get(); ok && v != nil {
		return v.Emit(ctx, tx, ev)
	}
	return false, errUnbound
}

type geofenceProxy struct{ slot[contracts.GeofenceReader] }

func (p *geofenceProxy) GetMany(ctx context.Context, t uuid.UUID, ids []uuid.UUID) ([]contracts.GeofenceInfo, error) {
	if v, ok := p.get(); ok && v != nil {
		return v.GetMany(ctx, t, ids)
	}
	return nil, errUnbound
}

func (p *geofenceProxy) Containing(ctx context.Context, t, d uuid.UUID, lat, lon float64, at time.Time) ([]uuid.UUID, error) {
	if v, ok := p.get(); ok && v != nil {
		return v.Containing(ctx, t, d, lat, lon, at)
	}
	return nil, errUnbound
}

type resultSinkProxy struct {
	slot[contracts.CommandResultSink]
}

func (p *resultSinkProxy) DeviceResult(ctx context.Context, ref contracts.DeviceRef, res protocol.CommandResult) error {
	if v, ok := p.get(); ok && v != nil {
		return v.DeviceResult(ctx, ref, res)
	}
	return errUnbound
}

type mediaProxy struct{ slot[contracts.MediaStore] }

func (p *mediaProxy) Ingest(ctx context.Context, ref contracts.DeviceRef, ct, name string, r io.Reader, pos *int64, at time.Time) (contracts.MediaInfo, error) {
	if v, ok := p.get(); ok && v != nil {
		return v.Ingest(ctx, ref, ct, name, r, pos, at)
	}
	return contracts.MediaInfo{}, errUnbound
}

type deviceDirProxy struct {
	slot[contracts.DeviceDirectory]
}

func (p *deviceDirProxy) must() contracts.DeviceDirectory {
	v, ok := p.get()
	if !ok || v == nil {
		panic(errUnbound)
	}
	return v
}

func (p *deviceDirProxy) ResolveUniqueID(ctx context.Context, u string) (contracts.DeviceRef, error) {
	return p.must().ResolveUniqueID(ctx, u)
}
func (p *deviceDirProxy) Get(ctx context.Context, t, id uuid.UUID) (contracts.DeviceInfo, error) {
	return p.must().Get(ctx, t, id)
}
func (p *deviceDirProxy) GetMany(ctx context.Context, t uuid.UUID, ids []uuid.UUID) ([]contracts.DeviceInfo, error) {
	return p.must().GetMany(ctx, t, ids)
}
func (p *deviceDirProxy) ListAll(ctx context.Context, t uuid.UUID) ([]contracts.DeviceInfo, error) {
	return p.must().ListAll(ctx, t)
}
func (p *deviceDirProxy) EffectiveAttributes(ctx context.Context, t, id uuid.UUID) (map[string]any, error) {
	return p.must().EffectiveAttributes(ctx, t, id)
}
func (p *deviceDirProxy) GroupAncestors(ctx context.Context, t, g uuid.UUID) ([]uuid.UUID, error) {
	return p.must().GroupAncestors(ctx, t, g)
}
func (p *deviceDirProxy) DevicesInGroups(ctx context.Context, t uuid.UUID, g []uuid.UUID) ([]uuid.UUID, error) {
	return p.must().DevicesInGroups(ctx, t, g)
}
func (p *deviceDirProxy) SetStatus(ctx context.Context, t, id uuid.UUID, s string, at time.Time) error {
	return p.must().SetStatus(ctx, t, id, s, at)
}
func (p *deviceDirProxy) MarkUpdate(ctx context.Context, tx pgx.Tx, t, id uuid.UUID, proto string, at time.Time) error {
	return p.must().MarkUpdate(ctx, tx, t, id, proto, at)
}
func (p *deviceDirProxy) RegisterUnknown(ctx context.Context, t uuid.UUID, u, proto, name string) (contracts.DeviceRef, error) {
	return p.must().RegisterUnknown(ctx, t, u, proto, name)
}

type userDirProxy struct{ slot[contracts.UserDirectory] }

func (p *userDirProxy) must() contracts.UserDirectory {
	v, ok := p.get()
	if !ok || v == nil {
		panic(errUnbound)
	}
	return v
}
func (p *userDirProxy) GetUser(ctx context.Context, t, id uuid.UUID) (contracts.UserInfo, error) {
	return p.must().GetUser(ctx, t, id)
}
func (p *userDirProxy) UsersForDevice(ctx context.Context, t, d uuid.UUID) ([]contracts.UserInfo, error) {
	return p.must().UsersForDevice(ctx, t, d)
}
func (p *userDirProxy) LinkedUsers(ctx context.Context, t uuid.UUID, ot string, id uuid.UUID) ([]contracts.UserInfo, error) {
	return p.must().LinkedUsers(ctx, t, ot, id)
}

type routerProxy struct {
	slot[contracts.SessionRouter]
	pending atomic.Pointer[[]func(context.Context, contracts.DeviceRef)]
}

func (p *routerProxy) Session(id uuid.UUID) (contracts.SessionInfo, bool) {
	if v, ok := p.get(); ok && v != nil {
		return v.Session(id)
	}
	return contracts.SessionInfo{}, false
}
func (p *routerProxy) SendCommand(ctx context.Context, id uuid.UUID, cmd protocol.Command) error {
	if v, ok := p.get(); ok && v != nil {
		return v.SendCommand(ctx, id, cmd)
	}
	return contracts.ErrDeviceOffline
}

// OnConnect callbacks registered before the gateway is bound are buffered.
func (p *routerProxy) OnConnect(f func(ctx context.Context, ref contracts.DeviceRef)) {
	if v, ok := p.get(); ok && v != nil {
		v.OnConnect(f)
		return
	}
	pending := p.pending.Load()
	var list []func(context.Context, contracts.DeviceRef)
	if pending != nil {
		list = append(list, *pending...)
	}
	list = append(list, f)
	p.pending.Store(&list)
}

func (p *routerProxy) bind(r contracts.SessionRouter) {
	p.set(r)
	if pending := p.pending.Load(); pending != nil {
		for _, f := range *pending {
			r.OnConnect(f)
		}
	}
}

var (
	_ contracts.Mailer            = (*mailerProxy)(nil)
	_ contracts.SMSSender         = (*smsProxy)(nil)
	_ contracts.EventEmitter      = (*emitterProxy)(nil)
	_ contracts.GeofenceReader    = (*geofenceProxy)(nil)
	_ contracts.CommandResultSink = (*resultSinkProxy)(nil)
	_ contracts.MediaStore        = (*mediaProxy)(nil)
	_ contracts.DeviceDirectory   = (*deviceDirProxy)(nil)
	_ contracts.UserDirectory     = (*userDirProxy)(nil)
)
