package poi

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
)

// Deps are the constructor dependencies of the POI service.
type Deps struct {
	DB     *database.DB
	Access auth.Access // object permission graph (ObjPOI)
	// Egress is the outbound URL policy applied to overlay layer URL
	// templates (static validation only; TrackCore never fetches tiles).
	Egress egress.Policy
	// AllowHTTPLayers permits plain-http layer templates (default https only).
	AllowHTTPLayers bool
	Log             *slog.Logger
	Now             func() time.Time
}

// Service implements POI CRUD, search, GeoJSON import/export and the
// tenant external overlay layer configuration (TC-20).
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
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjPOI)
	if err != nil || all {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func apply(p *POI, in *POIInput) {
	if in.Name.Set {
		p.Name = str(in.Name)
	}
	if in.Category.Set {
		p.Category = str(in.Category)
	}
	if in.Description.Set {
		p.Description = str(in.Description)
	}
	if in.Latitude.Set && in.Latitude.Value != nil {
		p.Latitude = *in.Latitude.Value
	}
	if in.Longitude.Set && in.Longitude.Value != nil {
		p.Longitude = *in.Longitude.Value
	}
	if in.Attributes.Set {
		p.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			p.Attributes = *in.Attributes.Value
		}
	}
}

// Search lists visible POIs filtered by text query, category and bbox.
func (s *Service) Search(ctx context.Context, f SearchFilter) ([]*POI, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := f.Validate(); err != nil {
		return nil, "", err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var out []*POI
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.search(ctx, tx, p.TenantID, vis, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return httpx.Trim(out, f.Page), f.Page.Next(len(out)), nil
}

// Get returns one visible POI.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*POI, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjPOI, id); err != nil {
		return nil, err
	}
	var out *POI
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("poi")
	}
	return out, err
}

// Create stores a POI and links it to its creator.
func (s *Service) Create(ctx context.Context, in POIInput) (*POI, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	item := &POI{TenantID: p.TenantID, Attributes: map[string]any{}}
	apply(item, &in)
	var created *POI
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, item); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjPOI, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "poi.create", "poi", created.ID.String())
		e.Details = map[string]any{"name": created.Name}
		return audit.Record(ctx, tx, e)
	})
	return created, err
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in POIInput) (*POI, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjPOI, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *POI
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		item, err := s.repo.get(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		apply(item, &in)
		if updated, err = s.repo.update(ctx, tx, item); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "poi.update", "poi", id.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("poi")
	}
	return updated, err
}

// Delete removes a POI.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjPOI, id); err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("poi")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjPOI, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "poi.delete", "poi", id.String()))
	})
}
