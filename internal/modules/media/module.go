// Package media implements TC-25: media ingestion from protocol decoders
// (contracts.MediaStore) and multipart upload, metadata, local and S3
// storage backends, authorized streaming with Range support, per-tenant
// quotas, retention and audit. See WIRING.md and VIDEO.md.
package media

import (
	"context"
	"time"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/module"
	"trackcore/internal/core/scheduler"
)

// Module wires the media service into the registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module (fails on invalid storage configuration).
func New(d Deps) (*Module, error) {
	s, err := NewService(d)
	if err != nil {
		return nil, err
	}
	return &Module{Service: s}, nil
}

var (
	_ module.Module      = (*Module)(nil)
	_ module.Router      = (*Module)(nil)
	_ module.JobProvider = (*Module)(nil)
)

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "media", Version: "1.0.0", Required: false,
		Dependencies: []string{"devices", "identity"},
		Permissions:  []string{"media:read", "media:write"},
		Routes:       []string{"/api/v1/media"},
		OwnedTables:  []string{"media", "media_orphans"},
		Description:  "Device media (photos, clips, audio): ingestion, storage, authorized streaming, quotas, retention",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) { handler{m.Service}.routes(r) }

// Jobs implements module.JobProvider.
func (m *Module) Jobs() []scheduler.Job {
	return []scheduler.Job{{
		Name: "media.retention", Every: time.Hour, Timeout: 30 * time.Minute,
		Run: func(ctx context.Context) error { _, err := m.Service.RunRetention(ctx); return err },
	}}
}
