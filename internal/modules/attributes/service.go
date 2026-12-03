package attributes

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the attributes service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access
	Devices   auth.DeviceAccess
	Directory contracts.DeviceDirectory // optional: group ancestry, device attributes, device existence
	Positions contracts.PositionReader  // optional: preview endpoint
	Limits    Limits
	// CacheTTL bounds staleness of per-device assignment / device attribute caches.
	CacheTTL time.Duration
	Log      *slog.Logger
	Now      func() time.Time
}

// Service implements computed attribute management, the preview/convert
// endpoints and the computed-attributes position enricher.
type Service struct {
	d      Deps
	repo   repo
	engine *Engine

	epoch   atomic.Uint64 // bumped on every definition/link change
	cacheMu sync.Mutex
	plans   map[uuid.UUID]planEntry
	devAttr map[uuid.UUID]devAttrEntry
}

type planEntry struct {
	plan  []*Attribute
	group uuid.UUID
	epoch uint64
	exp   time.Time
}

type devAttrEntry struct {
	attrs map[string]any
	exp   time.Time
}

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.CacheTTL <= 0 {
		d.CacheTTL = 30 * time.Second
	}
	d.Limits.defaults()
	eng, err := NewEngine(d.Limits)
	if err != nil {
		panic("attributes: CEL environment: " + err.Error()) // static configuration error
	}
	return &Service{d: d, engine: eng, plans: map[uuid.UUID]planEntry{}, devAttr: map[uuid.UUID]devAttrEntry{}}
}

// Engine exposes the CEL engine.
func (s *Service) Engine() *Engine { return s.engine }

// invalidate drops cached plans after definition or link changes.
func (s *Service) invalidate() {
	s.epoch.Add(1)
	s.cacheMu.Lock()
	s.plans = map[uuid.UUID]planEntry{}
	s.devAttr = map[uuid.UUID]devAttrEntry{}
	s.cacheMu.Unlock()
}

func compileErr(err error) error {
	var ce *CompileError
	if errors.As(err, &ce) {
		details := make([]map[string]any, 0, len(ce.Issues))
		for _, i := range ce.Issues {
			d := map[string]any{"field": "expression", "message": i.Message}
			if i.Line > 0 {
				d["line"], d["column"], d["offset"] = i.Line, i.Column, i.Offset
			}
			details = append(details, d)
		}
		return httpx.ErrValidation.WithDetails(details)
	}
	return err
}

// ------------------------------------------------------------ CRUD

// List returns a page of visible computed attributes.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Attribute, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if f.DeviceID != nil {
		if err := s.checkDevice(ctx, p, *f.DeviceID); err != nil {
			return nil, "", err
		}
	}
	if f.GroupID != nil {
		if err := s.d.Access.CanRead(ctx, p, auth.ObjGroup, *f.GroupID); err != nil {
			return nil, "", err
		}
	}
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjAttribute)
	if err != nil {
		return nil, "", err
	}
	var vis []uuid.UUID
	if !all {
		vis = append([]uuid.UUID{}, ids...)
	}
	var out []*Attribute
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := f.Page.Next(len(out))
	return httpx.Trim(out, f.Page), next, nil
}

// Get returns one visible attribute.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Attribute, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjAttribute, id); err != nil {
		return nil, err
	}
	var a *Attribute
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		a, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("computed attribute")
	}
	return a, err
}

func (s *Service) validate(in *AttributeInput) error {
	in.Normalize()
	if err := in.Validate(s.engine.Limits().MaxExpressionLength); err != nil {
		return err
	}
	if _, err := s.engine.Compile(in.Expression, in.Type); err != nil {
		return compileErr(err)
	}
	return nil
}

// Create compiles, type-checks and stores a computed attribute.
func (s *Service) Create(ctx context.Context, in AttributeInput) (*Attribute, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	var created *Attribute
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		created, err = s.repo.insert(ctx, tx, &Attribute{TenantID: p.TenantID, Description: in.Description,
			Attribute: in.Attribute, Expression: in.Expression, Type: in.Type, Priority: in.Priority})
		if err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjAttribute, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "attribute.create", "attribute", created.ID.String())
		e.Details = map[string]any{"attribute": created.Attribute, "type": created.Type}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return created, nil
}

// Update replaces a computed attribute definition.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in AttributeInput) (*Attribute, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjAttribute, id); err != nil {
		return nil, err
	}
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	var updated *Attribute
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		a, err := s.repo.getForUpdate(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		a.Description, a.Attribute, a.Expression, a.Type, a.Priority = in.Description, in.Attribute, in.Expression, in.Type, in.Priority
		if updated, err = s.repo.update(ctx, tx, a); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "attribute.update", "attribute", id.String())
		e.Details = map[string]any{"attribute": updated.Attribute, "type": updated.Type}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("computed attribute")
	}
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return updated, nil
}

// Delete removes a computed attribute and its links.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjAttribute, id); err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjAttribute, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "attribute.delete", "attribute", id.String()))
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("computed attribute")
	}
	if err != nil {
		return err
	}
	s.invalidate()
	return nil
}

// checkDevice authorizes device visibility and existence in the principal's tenant.
func (s *Service) checkDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if s.d.Devices == nil {
		return httpx.Unavailable("device access not configured")
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if s.d.Directory != nil {
		if _, err := s.d.Directory.Get(ctx, p.TenantID, id); err != nil {
			if auth.IsDenied(err) || database.IsNoRows(err) {
				return httpx.NotFound("device")
			}
			return err
		}
	}
	return nil
}

// ------------------------------------------------------------ preview / convert

// Test evaluates an expression against the device's latest position (TC-12-001).
func (s *Service) Test(ctx context.Context, in TestInput) (*TestResult, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var v httpx.Validation
	v.Check(in.DeviceID != uuid.Nil, "deviceId", "required")
	v.Check(validType(in.Type), "type", "must be number, boolean or string")
	v.Check(in.Expression != "", "expression", "required")
	if err := v.Err(); err != nil {
		return nil, err
	}
	if err := s.checkDevice(ctx, p, in.DeviceID); err != nil {
		return nil, err
	}
	prg, err := s.engine.Compile(in.Expression, in.Type)
	if err != nil {
		return nil, compileErr(err)
	}
	if s.d.Positions == nil {
		return nil, httpx.Unavailable("position history not available")
	}
	latest, err := s.d.Positions.Latest(ctx, p.TenantID, []uuid.UUID{in.DeviceID})
	if err != nil {
		return nil, err
	}
	var pos *contracts.Position
	for i := range latest {
		if latest[i].DeviceID == in.DeviceID {
			pp := latest[i]
			pos = &pp
		}
	}
	if pos == nil {
		return nil, httpx.Invalid("deviceId", "device has no positions")
	}
	prev, err := s.d.Positions.Previous(ctx, p.TenantID, in.DeviceID, pos.FixTime)
	if err != nil {
		return nil, err
	}
	devAttrs := map[string]any{}
	if s.d.Directory != nil {
		if devAttrs, err = s.d.Directory.EffectiveAttributes(ctx, p.TenantID, in.DeviceID); err != nil {
			return nil, err
		}
	}
	// evaluate on a copy so preview never mutates the stored read model
	cp := *pos
	cp.Attributes = copyMap(pos.Attributes)
	input := Input{Position: &cp, Previous: prev, Device: devAttrs}
	out := &TestResult{Type: in.Type, OutputType: prg.OutputType, PositionID: pos.ID}
	if n := InputSize(input); n > s.engine.Limits().MaxInputBytes {
		out.Error = ErrInputTooLarge.Error()
		return out, nil
	}
	res, err := s.engine.Eval(ctx, prg, Activation(input))
	out.CostUsed = res.Cost
	out.DurationMs = float64(res.Duration.Microseconds()) / 1000
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	out.Result = res.Value
	return out, nil
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ConvertJEXL converts an upstream JEXL expression to CEL (TC-12-006).
func (s *Service) ConvertJEXL(ctx context.Context, expr, attribute string) (Conversion, error) {
	if _, err := auth.Require(ctx); err != nil {
		return Conversion{}, err
	}
	if expr == "" {
		return Conversion{}, httpx.Invalid("expression", "required")
	}
	if len(expr) > MaxJEXLLength {
		return Conversion{}, httpx.Invalid("expression", "too long")
	}
	return ConvertJEXLFor(expr, attribute, func(celSrc string) error {
		_, err := s.engine.compile(celSrc, TypeString)
		return err
	}), nil
}

// ------------------------------------------------------------ links (TC-12-005)

// Links implements module.LinkProvider: device→attribute and group→attribute.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	mapFK := func(err error) error {
		if database.IsForeignKeyViolation(err) {
			return httpx.NotFound("object")
		}
		return err
	}
	return map[auth.LinkKey]auth.LinkHandler{
		{Owner: auth.ObjDevice, Property: auth.ObjAttribute}: {
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidate()
				return mapFK(s.repo.linkDevice(ctx, tx, tenant, owner, property))
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidate()
				return s.repo.unlinkDevice(ctx, tx, tenant, owner, property)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.deviceLinks(ctx, tx, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.deviceOwners(ctx, tx, tenant, property)
			},
		},
		{Owner: auth.ObjGroup, Property: auth.ObjAttribute}: {
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidate()
				return mapFK(s.repo.linkGroup(ctx, tx, tenant, owner, property))
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error {
				defer s.invalidate()
				return s.repo.unlinkGroup(ctx, tx, tenant, owner, property)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.groupLinks(ctx, tx, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.groupOwners(ctx, tx, tenant, property)
			},
		},
	}
}

// ------------------------------------------------------------ resolution (TC-12-003)

// ResolvePlan returns the attributes applied to a device in execution order.
//
// Precedence: for every target key only the assignments from the most
// specific level are kept — device links first, then the device's group,
// then each ancestor towards the root. The surviving attributes run in
// upstream order (Traccar ComputedAttributesHandler: priority descending),
// so results of earlier attributes are visible to later ones (chaining) and,
// for several attributes of the same level writing the same key, the last
// executed (lowest priority) value is kept exactly like upstream. Ties are
// broken by target key and id for determinism.
func ResolvePlan(as []assignment) []*Attribute {
	best := map[uuid.UUID]assignment{}
	for _, a := range as {
		if cur, ok := best[a.Attr.ID]; !ok || a.Level < cur.Level {
			best[a.Attr.ID] = a
		}
	}
	minLevel := map[string]int{}
	for _, a := range best {
		if l, ok := minLevel[a.Attr.Attribute]; !ok || a.Level < l {
			minLevel[a.Attr.Attribute] = a.Level
		}
	}
	var kept []*Attribute
	for _, a := range best {
		if a.Level == minLevel[a.Attr.Attribute] {
			kept = append(kept, a.Attr)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Priority != kept[j].Priority {
			return kept[i].Priority > kept[j].Priority
		}
		if kept[i].Attribute != kept[j].Attribute {
			return kept[i].Attribute < kept[j].Attribute
		}
		return kept[i].ID.String() < kept[j].ID.String()
	})
	return kept
}

// planFor returns the cached execution plan of a device.
func (s *Service) planFor(ctx context.Context, dev contracts.DeviceRef) ([]*Attribute, error) {
	now := s.d.Now()
	var gid uuid.UUID
	if dev.GroupID != nil {
		gid = *dev.GroupID
	}
	epoch := s.epoch.Load()
	s.cacheMu.Lock()
	if e, ok := s.plans[dev.DeviceID]; ok && e.epoch == epoch && e.group == gid && now.Before(e.exp) {
		s.cacheMu.Unlock()
		return e.plan, nil
	}
	s.cacheMu.Unlock()
	var groups []uuid.UUID
	if dev.GroupID != nil && s.d.Directory != nil {
		var err error
		if groups, err = s.d.Directory.GroupAncestors(ctx, dev.TenantID, *dev.GroupID); err != nil {
			return nil, err
		}
	}
	var as []assignment
	err := s.d.DB.ReadTx(ctx, database.Tenant(dev.TenantID), func(tx pgx.Tx) error {
		var err error
		as, err = s.repo.assigned(ctx, tx, dev.TenantID, dev.DeviceID, groups)
		return err
	})
	if err != nil {
		return nil, err
	}
	plan := ResolvePlan(as)
	s.cacheMu.Lock()
	if len(s.plans) > 100000 {
		s.plans = map[uuid.UUID]planEntry{}
	}
	s.plans[dev.DeviceID] = planEntry{plan: plan, group: gid, epoch: epoch, exp: now.Add(s.d.CacheTTL)}
	s.cacheMu.Unlock()
	return plan, nil
}

func (s *Service) deviceAttributes(ctx context.Context, dev contracts.DeviceRef) map[string]any {
	if s.d.Directory == nil {
		return map[string]any{}
	}
	now := s.d.Now()
	s.cacheMu.Lock()
	if e, ok := s.devAttr[dev.DeviceID]; ok && now.Before(e.exp) {
		s.cacheMu.Unlock()
		return e.attrs
	}
	s.cacheMu.Unlock()
	attrs, err := s.d.Directory.EffectiveAttributes(ctx, dev.TenantID, dev.DeviceID)
	if err != nil {
		s.d.Log.WarnContext(ctx, "computed attributes: device attributes unavailable", "device", dev.DeviceID, "err", err)
		return map[string]any{}
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	s.cacheMu.Lock()
	if len(s.devAttr) > 100000 {
		s.devAttr = map[uuid.UUID]devAttrEntry{}
	}
	s.devAttr[dev.DeviceID] = devAttrEntry{attrs: attrs, exp: now.Add(s.d.CacheTTL)}
	s.cacheMu.Unlock()
	return attrs
}

// ------------------------------------------------------------ enricher (TC-12-005)

// EnricherName is the PositionEnricher name.
const EnricherName = "attributes.computed"

// Enricher evaluates assigned computed attributes during ingestion.
type Enricher struct{ s *Service }

// Enricher returns the contracts.PositionEnricher (Order 200).
func (s *Service) Enricher() *Enricher { return &Enricher{s} }

var _ contracts.PositionEnricher = (*Enricher)(nil)

// Name implements contracts.PositionEnricher.
func (e *Enricher) Name() string { return EnricherName }

// Order implements contracts.PositionEnricher.
func (e *Enricher) Order() int { return 200 }

// Enrich evaluates the device's computed attributes in plan order and writes
// coerced results to pos. Failures of single attributes are logged and
// skipped; the ingest pipeline is never failed (port of upstream
// ComputedAttributesHandler, which logs JexlException/ClassCastException).
func (e *Enricher) Enrich(ctx context.Context, dev contracts.DeviceRef, prev *contracts.Position, pos *contracts.Position) error {
	s := e.s
	if pos == nil {
		return nil
	}
	plan, err := s.planFor(ctx, dev)
	if err != nil {
		s.d.Log.WarnContext(ctx, "computed attributes: assignment lookup failed", "device", dev.DeviceID, "err", err)
		return nil
	}
	if len(plan) == 0 {
		return nil
	}
	if pos.Attributes == nil {
		pos.Attributes = map[string]any{}
	}
	in := Input{Position: pos, Previous: prev, Device: s.deviceAttributes(ctx, dev)}
	if n := InputSize(in); n > s.engine.Limits().MaxInputBytes {
		s.d.Log.WarnContext(ctx, "computed attributes skipped: input too large", "device", dev.DeviceID, "bytes", n)
		return nil
	}
	for _, a := range plan {
		prg, err := s.engine.Compile(a.Expression, a.Type)
		if err != nil {
			s.d.Log.WarnContext(ctx, "computed attribute does not compile", "attribute", a.ID, "err", err)
			continue
		}
		res, err := s.engine.Eval(ctx, prg, Activation(in))
		if err != nil {
			s.d.Log.DebugContext(ctx, "computed attribute evaluation failed", "attribute", a.ID, "key", a.Attribute, "err", err)
			continue
		}
		if err := ApplyResult(pos, a.Attribute, res.Value); err != nil {
			s.d.Log.DebugContext(ctx, "computed attribute result rejected", "attribute", a.ID, "key", a.Attribute, "err", err)
		}
	}
	return nil
}
