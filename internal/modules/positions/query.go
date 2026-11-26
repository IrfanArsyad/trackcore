package positions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// ---------------------------------------------------------------- contracts.PositionReader

// Get implements contracts.PositionReader.
func (s *Service) Get(ctx context.Context, tenant uuid.UUID, id int64) (contracts.Position, error) {
	var p contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		p, err = s.repo.get(ctx, tx, tenant, id, nil)
		return err
	})
	if database.IsNoRows(err) {
		return p, httpx.NotFound("position")
	}
	return p, err
}

// Latest implements contracts.PositionReader.
func (s *Service) Latest(ctx context.Context, tenant uuid.UUID, deviceIDs []uuid.UUID) ([]contracts.Position, error) {
	if len(deviceIDs) == 0 {
		return []contracts.Position{}, nil
	}
	var out []contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.latest(ctx, tx, tenant, deviceIDs)
		return err
	})
	return out, err
}

// LatestAll implements contracts.PositionReader.
func (s *Service) LatestAll(ctx context.Context, tenant uuid.UUID) ([]contracts.Position, error) {
	var out []contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.latest(ctx, tx, tenant, nil)
		return err
	})
	return out, err
}

// Range implements contracts.PositionReader: fixTime in [from,to) ordered
// by (fixTime, id), at most limit rows after the keyset cursor.
func (s *Service) Range(ctx context.Context, tenant, deviceID uuid.UUID, from, to time.Time, limit int, after *contracts.Cursor) ([]contracts.Position, error) {
	if limit <= 0 {
		limit = s.maxPage()
	}
	var out []contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.rangeQuery(ctx, tx, tenant, deviceID, from.UTC(), to.UTC(), limit, after)
		return err
	})
	return out, err
}

// Previous implements contracts.PositionReader.
func (s *Service) Previous(ctx context.Context, tenant, deviceID uuid.UUID, t time.Time) (*contracts.Position, error) {
	var out *contracts.Position
	err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.previous(ctx, tx, tenant, deviceID, t.UTC())
		return err
	})
	return out, err
}

// UpdateAddress implements contracts.PositionReader (reverse geocoding).
func (s *Service) UpdateAddress(ctx context.Context, tenant uuid.UUID, id int64, fix time.Time, address string) error {
	address = strings.TrimSpace(address)
	if len(address) > 512 {
		address = address[:512]
	}
	return s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		_, err := s.repo.updateAddress(ctx, tx, tenant, id, fix.UTC(), address)
		return err
	})
}

func (s *Service) maxPage() int {
	if s.d.Tracking.MaxPageSize > 0 {
		return s.d.Tracking.MaxPageSize
	}
	return 5000
}

func (s *Service) maxRange() time.Duration {
	if s.d.Tracking.MaxQueryRange.Duration > 0 {
		return s.d.Tracking.MaxQueryRange.Duration
	}
	return 31 * 24 * time.Hour
}

// ---------------------------------------------------------------- HTTP service (TC-06-011)

// authorizeDevice checks object-level access and that the device exists in
// the principal's tenant (DeviceAccess grants tenant admins "all" without a
// tenant lookup, so existence is verified through the tenant-scoped directory).
func (s *Service) authorizeDevice(ctx context.Context, p *auth.Principal, id uuid.UUID, write bool) error {
	var err error
	if write {
		err = s.d.DeviceAccess.CanWriteDevice(ctx, p, id)
	} else {
		err = s.d.DeviceAccess.CanReadDevice(ctx, p, id)
	}
	if err != nil {
		return err
	}
	if _, err := s.d.Devices.Get(ctx, p.TenantID, id); err != nil {
		if errors.Is(err, httpx.ErrNotFound) || database.IsNoRows(err) {
			return httpx.NotFound("device")
		}
		return err
	}
	return nil
}

// EncodeCursor renders a keyset cursor as an opaque token.
func EncodeCursor(c contracts.Cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor parses an opaque keyset cursor.
func DecodeCursor(s string) (*contracts.Cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) > 256 {
		return nil, httpx.Invalid("cursor", "invalid cursor")
	}
	var c contracts.Cursor
	if err := json.Unmarshal(b, &c); err != nil || c.FixTime.IsZero() {
		return nil, httpx.Invalid("cursor", "invalid cursor")
	}
	c.FixTime = c.FixTime.UTC()
	return &c, nil
}

// Query selects positions for GET /positions.
type Query struct {
	DeviceID *uuid.UUID
	IDs      []int64
	From, To time.Time
	Limit    int
	Cursor   *contracts.Cursor
}

// ListPositions implements GET /positions with upstream semantics:
//   - ids: the given positions (each device must be visible)
//   - deviceId + from/to: history page in [from,to), bounded range, keyset paginated
//   - deviceId only: the device's latest position
//   - nothing: latest positions of all visible devices
func (s *Service) ListPositions(ctx context.Context, q Query) ([]contracts.Position, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(q.IDs) > 0 {
		if len(q.IDs) > 1000 {
			return nil, "", httpx.Invalid("id", "at most 1000 ids")
		}
		var out []contracts.Position
		err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
			var err error
			out, err = s.repo.byIDs(ctx, tx, p.TenantID, q.IDs)
			return err
		})
		if err != nil {
			return nil, "", err
		}
		if len(out) != len(uniqueInt64(q.IDs)) {
			return nil, "", httpx.NotFound("position")
		}
		checked := map[uuid.UUID]bool{}
		for _, pos := range out {
			if !checked[pos.DeviceID] {
				if err := s.d.DeviceAccess.CanReadDevice(ctx, p, pos.DeviceID); err != nil {
					return nil, "", httpx.NotFound("position")
				}
				checked[pos.DeviceID] = true
			}
		}
		return out, "", nil
	}
	if q.DeviceID == nil {
		if !q.From.IsZero() || !q.To.IsZero() {
			return nil, "", httpx.Invalid("deviceId", "required with from/to")
		}
		ids, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
		if err != nil {
			return nil, "", err
		}
		if all {
			out, err := s.LatestAll(ctx, p.TenantID)
			return nonNil(out), "", err
		}
		out, err := s.Latest(ctx, p.TenantID, ids)
		return nonNil(out), "", err
	}
	if err := s.authorizeDevice(ctx, p, *q.DeviceID, false); err != nil {
		return nil, "", err
	}
	if q.From.IsZero() && q.To.IsZero() {
		out, err := s.Latest(ctx, p.TenantID, []uuid.UUID{*q.DeviceID})
		return nonNil(out), "", err
	}
	if q.From.IsZero() || q.To.IsZero() {
		return nil, "", httpx.Invalid("from", "from and to are both required")
	}
	if !q.To.After(q.From) {
		return nil, "", httpx.Invalid("to", "must be after from")
	}
	if q.To.Sub(q.From) > s.maxRange() {
		return nil, "", httpx.Invalid("to", "range exceeds maximum of "+s.maxRange().String())
	}
	limit := q.Limit
	if limit <= 0 || limit > s.maxPage() {
		limit = s.maxPage()
	}
	rows, err := s.Range(ctx, p.TenantID, *q.DeviceID, q.From, q.To, limit+1, q.Cursor)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = EncodeCursor(contracts.Cursor{FixTime: last.FixTime, ID: last.ID})
	}
	return nonNil(rows), next, nil
}

func nonNil(ps []contracts.Position) []contracts.Position {
	if ps == nil {
		return []contracts.Position{}
	}
	return ps
}

func uniqueInt64(in []int64) map[int64]bool {
	m := make(map[int64]bool, len(in))
	for _, v := range in {
		m[v] = true
	}
	return m
}

// GetPosition implements GET /positions/{id}?fixTime= (fixTime enables
// partition pruning). Positions of invisible devices return 404.
func (s *Service) GetPosition(ctx context.Context, id int64, fix *time.Time) (contracts.Position, error) {
	var pos contracts.Position
	p, err := auth.Require(ctx)
	if err != nil {
		return pos, err
	}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		pos, err = s.repo.get(ctx, tx, p.TenantID, id, fix)
		return err
	})
	if database.IsNoRows(err) {
		return pos, httpx.NotFound("position")
	}
	if err != nil {
		return pos, err
	}
	if err := s.d.DeviceAccess.CanReadDevice(ctx, p, pos.DeviceID); err != nil {
		return contracts.Position{}, httpx.NotFound("position")
	}
	return pos, nil
}

// DeleteRange implements DELETE /positions?deviceId=&from=&to= (tenant
// admin). Live state is recomputed when the latest position was deleted.
func (s *Service) DeleteRange(ctx context.Context, device uuid.UUID, from, to time.Time) (int64, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return 0, err
	}
	if err := s.authorizeDevice(ctx, p, device, true); err != nil {
		return 0, err
	}
	if !to.After(from) {
		return 0, httpx.Invalid("to", "must be after from")
	}
	var n int64
	var live *contracts.Position
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.lockDevice(ctx, tx, device); err != nil {
			return err
		}
		var err error
		if n, err = s.repo.deleteRange(ctx, tx, p.TenantID, device, from.UTC(), to.UTC()); err != nil {
			return err
		}
		cur, err := s.repo.latestOne(ctx, tx, p.TenantID, device)
		if err != nil {
			return err
		}
		if cur != nil && !cur.FixTime.Before(from) && cur.FixTime.Before(to) {
			if live, err = s.repo.mostRecent(ctx, tx, p.TenantID, device); err != nil {
				return err
			}
			if live == nil {
				if err := s.repo.deleteLatest(ctx, tx, p.TenantID, device); err != nil {
					return err
				}
			} else if err := s.repo.upsertLatest(ctx, tx, *live, true); err != nil {
				return err
			}
		}
		e := audit.FromContext(ctx, "positions.delete", "device", device.String())
		e.Details = map[string]any{"from": from.UTC(), "to": to.UTC(), "deleted": n}
		return audit.Record(ctx, tx, e)
	})
	return n, err
}

// Accumulators is the PUT /positions/accumulators/{deviceId} body
// (upstream DeviceAccumulators; hours in milliseconds, distance in metres).
type Accumulators struct {
	TotalDistance *float64 `json:"totalDistance"`
	Hours         *float64 `json:"hours"`
}

// UpdateAccumulators ports upstream DeviceResource.updateAccumulators: the
// latest position is copied with the new odometer/engine hours as a new
// position row (history keeps the old values) and becomes the live state.
// No position.created is emitted (upstream skips event handlers too); the
// live update is published on position.live.
func (s *Service) UpdateAccumulators(ctx context.Context, device uuid.UUID, in Accumulators) (contracts.Position, error) {
	var out contracts.Position
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return out, err
	}
	if err := s.authorizeDevice(ctx, p, device, true); err != nil {
		return out, err
	}
	var v httpx.Validation
	v.Check(in.TotalDistance != nil || in.Hours != nil, "totalDistance", "totalDistance or hours required")
	if in.TotalDistance != nil {
		v.Check(finite(*in.TotalDistance) && *in.TotalDistance >= 0 && *in.TotalDistance < 1e12, "totalDistance", "must be a non-negative number of metres")
	}
	if in.Hours != nil {
		v.Check(finite(*in.Hours) && *in.Hours >= 0 && *in.Hours < 1e15, "hours", "must be a non-negative number of milliseconds")
	}
	if err := v.Err(); err != nil {
		return out, err
	}
	now := utcMicro(s.d.Now())
	var ref contracts.DeviceRef
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.lockDevice(ctx, tx, device); err != nil {
			return err
		}
		cur, err := s.repo.latestOne(ctx, tx, p.TenantID, device)
		if err != nil {
			return err
		}
		if cur == nil {
			return httpx.Invalid("deviceId", "device has no position yet")
		}
		np := *cur
		np.Attributes = copyMap(cur.Attributes)
		if np.Attributes == nil {
			np.Attributes = map[string]any{}
		}
		if in.TotalDistance != nil {
			np.TotalDistance = *in.TotalDistance
		}
		if in.Hours != nil {
			np.Attributes[attrHours] = *in.Hours
		}
		np.ServerTime = now
		c := &candidate{pos: np, messageKey: "accumulators:" + uuid.NewString()}
		if err := s.repo.insertBatch(ctx, tx, []*candidate{c}); err != nil {
			return err
		}
		out = c.pos
		if err := s.repo.upsertLatest(ctx, tx, out, false); err != nil {
			return err
		}
		ref = contracts.DeviceRef{TenantID: p.TenantID, DeviceID: device}
		e := audit.FromContext(ctx, "device.accumulators", "device", device.String())
		details := map[string]any{"positionId": out.ID}
		if in.TotalDistance != nil {
			details["totalDistance"] = *in.TotalDistance
		}
		if in.Hours != nil {
			details["hours"] = *in.Hours
		}
		e.Details = details
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return contracts.Position{}, err
	}
	if s.d.Bus != nil {
		if info, err := s.d.Devices.Get(ctx, p.TenantID, device); err == nil {
			ref.UniqueID, ref.Name, ref.GroupID = info.UniqueID, info.Name, info.GroupID
		}
		if env, err := eventbus.New(contracts.TopicPositionLive, 1, p.TenantID, now,
			contracts.PositionCreated{Position: out, Device: ref, Latest: true}); err == nil {
			s.d.Bus.Publish(env)
		}
	}
	return out, nil
}
