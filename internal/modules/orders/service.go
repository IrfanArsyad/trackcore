package orders

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the orders service.
type Deps struct {
	DB      *database.DB
	Access  auth.Access       // object permission graph (ObjOrder)
	Devices auth.DeviceAccess // device visibility for assignment
	Log     *slog.Logger
	Now     func() time.Time
}

// Service implements order CRUD, lifecycle and history (TC-19).
type Service struct {
	d    Deps
	repo repo
}

// NewService constructs the service.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{d: d}
}

func (s *Service) visible(ctx context.Context, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjOrder)
	if err != nil {
		return nil, err
	}
	if all {
		return nil, nil
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func (s *Service) checkDevice(ctx context.Context, p *auth.Principal, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, *id); err != nil {
		if auth.IsDenied(err) {
			return httpx.Invalid("deviceId", "device not found")
		}
		return err
	}
	return nil
}

func mapErr(err error) error {
	switch {
	case database.IsUniqueViolation(err, "orders_unique_id"):
		return httpx.Conflict("an order with this uniqueId already exists")
	case database.IsForeignKeyViolation(err):
		return httpx.Invalid("deviceId", "device not found")
	case database.IsNoRows(err):
		return httpx.NotFound("order")
	}
	return err
}

func apply(o *Order, in *OrderInput) {
	if in.UniqueID.Set {
		o.UniqueID = str(in.UniqueID)
	}
	if in.Description.Set {
		o.Description = str(in.Description)
	}
	if in.FromAddress.Set {
		o.FromAddress = str(in.FromAddress)
	}
	if in.ToAddress.Set {
		o.ToAddress = str(in.ToAddress)
	}
	if in.FromLatitude.Set {
		o.FromLatitude = in.FromLatitude.Value
	}
	if in.FromLongitude.Set {
		o.FromLongitude = in.FromLongitude.Value
	}
	if in.ToLatitude.Set {
		o.ToLatitude = in.ToLatitude.Value
	}
	if in.ToLongitude.Set {
		o.ToLongitude = in.ToLongitude.Value
	}
	if in.DeviceID.Set {
		o.DeviceID = in.DeviceID.Value
	}
	if in.Attributes.Set {
		o.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			o.Attributes = *in.Attributes.Value
		}
	}
}

func checkPairs(o *Order) error {
	var v httpx.Validation
	v.Check(pairComplete(o.FromLatitude, o.FromLongitude), "fromLatitude", "latitude and longitude must be set together")
	v.Check(pairComplete(o.ToLatitude, o.ToLongitude), "toLatitude", "latitude and longitude must be set together")
	return v.Err()
}

func strp(s string) *string { return &s }

// List returns a page of visible orders.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Order, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if f.Status != "" {
		ok := false
		for _, st := range Statuses {
			ok = ok || st == f.Status
		}
		if !ok {
			return nil, "", httpx.Invalid("status", "unknown status")
		}
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var out []*Order
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, f.Page), f.Page.Next(len(out)), nil
}

// Get returns one visible order.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Order, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjOrder, id); err != nil {
		return nil, err
	}
	var o *Order
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		o, err = s.repo.get(ctx, tx, p.TenantID, id, false)
		return err
	})
	return o, mapErr(err)
}

// Create creates an order (status pending, or assigned when a device is given)
// and links it to its creator.
func (s *Service) Create(ctx context.Context, in OrderInput) (*Order, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	o := &Order{TenantID: p.TenantID, Status: StatusPending, Attributes: map[string]any{}, CreatedBy: &p.UserID}
	if p.Method == auth.MethodSystem {
		o.CreatedBy = nil
	}
	apply(o, &in)
	if err := checkPairs(o); err != nil {
		return nil, err
	}
	if err := s.checkDevice(ctx, p, o.DeviceID); err != nil {
		return nil, err
	}
	if o.DeviceID != nil {
		o.Status = StatusAssigned
	}
	var created *Order
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, o); err != nil {
			return mapErr(err)
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjOrder, created.ID); err != nil {
			return err
		}
		if err := s.repo.addHistory(ctx, tx, p.TenantID, HistoryEntry{OrderID: created.ID, ActorID: actor(p),
			Action: "create", ToStatus: strp(created.Status), DeviceID: created.DeviceID}); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "order.create", "order", created.ID.String())
		e.Details = map[string]any{"uniqueId": created.UniqueID, "status": created.Status}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func actor(p *auth.Principal) *uuid.UUID {
	if p.UserID == uuid.Nil {
		return nil
	}
	id := p.UserID
	return &id
}

// Update applies present fields. Device (re)assignment requires device
// visibility; removing the device of an assigned order moves it back to
// pending, and orders in a terminal status are immutable.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in OrderInput) (*Order, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjOrder, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	if in.DeviceID.Set {
		if err := s.checkDevice(ctx, p, in.DeviceID.Value); err != nil {
			return nil, err
		}
	}
	var updated *Order
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		o, err := s.repo.get(ctx, tx, p.TenantID, id, true)
		if err != nil {
			return mapErr(err)
		}
		if Terminal(o.Status) {
			return httpx.Conflict("order is " + o.Status + " and can no longer be modified")
		}
		before := *o
		apply(o, &in)
		if err := checkPairs(o); err != nil {
			return err
		}
		deviceChanged := !sameUUID(before.DeviceID, o.DeviceID)
		if deviceChanged {
			switch {
			case o.DeviceID == nil && o.Status == StatusInProgress:
				return httpx.Conflict("an order in progress cannot be unassigned; cancel it instead")
			case o.DeviceID == nil:
				o.Status = StatusPending
			case o.Status == StatusPending:
				o.Status = StatusAssigned
			}
		}
		if updated, err = s.repo.update(ctx, tx, o); err != nil {
			return mapErr(err)
		}
		h := HistoryEntry{OrderID: id, ActorID: actor(p), Action: "update", DeviceID: updated.DeviceID}
		if deviceChanged {
			h.Action = "assign"
			if updated.DeviceID == nil {
				h.Action, h.DeviceID = "unassign", before.DeviceID
			}
		}
		if before.Status != updated.Status {
			h.FromStatus, h.ToStatus = strp(before.Status), strp(updated.Status)
		}
		if err := s.repo.addHistory(ctx, tx, p.TenantID, h); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "order.update", "order", id.String())
		e.Details = map[string]any{"status": updated.Status, "deviceChanged": deviceChanged}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func sameUUID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Transition moves an order along the validated lifecycle.
func (s *Service) Transition(ctx context.Context, id uuid.UUID, in TransitionInput) (*Order, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjOrder, id); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var updated *Order
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		o, err := s.repo.get(ctx, tx, p.TenantID, id, true)
		if err != nil {
			return mapErr(err)
		}
		from := o.Status
		if !CanTransition(from, in.Status) {
			ce := *httpx.ErrConflict
			ce.Message = "transition " + from + " → " + in.Status + " is not allowed"
			return ce.WithDetails(map[string]any{"from": from, "to": in.Status, "allowed": allowed(from)})
		}
		if in.Status == StatusAssigned && o.DeviceID == nil {
			return httpx.Invalid("deviceId", "assign a device before moving the order to assigned")
		}
		if in.Status == StatusInProgress && o.DeviceID == nil {
			return httpx.Invalid("deviceId", "order has no assigned device")
		}
		if o.DeviceID != nil && (in.Status == StatusAssigned || in.Status == StatusInProgress) {
			// the assignee must still be visible to the acting user
			if err := s.checkDevice(ctx, p, o.DeviceID); err != nil {
				return err
			}
		}
		if in.Status == StatusPending {
			o.DeviceID = nil // unassign
		}
		o.Status = in.Status
		if updated, err = s.repo.update(ctx, tx, o); err != nil {
			return mapErr(err)
		}
		if err := s.repo.addHistory(ctx, tx, p.TenantID, HistoryEntry{OrderID: id, ActorID: actor(p), Action: "transition",
			FromStatus: strp(from), ToStatus: strp(in.Status), DeviceID: updated.DeviceID, Note: in.Note}); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "order.transition", "order", id.String())
		e.Details = map[string]any{"from": from, "to": in.Status}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func allowed(from string) []string {
	out := append([]string{}, transitions[from]...)
	return out
}

// Delete removes an order and its history.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjOrder, id); err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("order")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjOrder, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "order.delete", "order", id.String()))
	})
}

// History returns the transition history of a visible order.
func (s *Service) History(ctx context.Context, id uuid.UUID, page httpx.Page) ([]HistoryEntry, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjOrder, id); err != nil {
		return nil, "", err
	}
	var out []HistoryEntry
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if _, err := s.repo.get(ctx, tx, p.TenantID, id, false); err != nil {
			return mapErr(err)
		}
		out, err = s.repo.history(ctx, tx, p.TenantID, id, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}
