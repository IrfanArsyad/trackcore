package admin

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// ModuleView is one entry of GET /admin/modules.
type ModuleView struct {
	ID           string     `json:"id"`
	Version      string     `json:"version"`
	Description  string     `json:"description,omitempty"`
	Required     bool       `json:"required"`
	Dependencies []string   `json:"dependencies"`
	Dependents   []string   `json:"dependents"`
	Permissions  []string   `json:"permissions"`
	Routes       []string   `json:"routes"`
	OwnedTables  []string   `json:"ownedTables"`
	Enabled      bool       `json:"enabled"` // effective in the running process
	Running      bool       `json:"running"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
	Error        string     `json:"error,omitempty"`
	// DesiredEnabled is the state applied at the next start.
	DesiredEnabled  bool `json:"desiredEnabled"`
	PinnedByConfig  bool `json:"pinnedByConfig"`
	RestartRequired bool `json:"restartRequired"`
}

// ModuleChange is the PUT /admin/modules/{id} response.
type ModuleChange struct {
	ID              string `json:"id"`
	Enabled         bool   `json:"enabled"`
	RestartRequired bool   `json:"restartRequired"`
}

// ModuleService implements TC-26-005 on top of the static module registry.
// Desired state is persisted in module_state and applied at the next start
// (LoadDisabled → Registry.SetDisabled); `modules.<id>` entries in the
// configuration file pin a module and cannot be changed through the API.
type ModuleService struct {
	db     *database.DB
	reg    *module.Registry
	pinned map[string]bool
}

func (s *ModuleService) persisted(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, enabled FROM module_state`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var en bool
			if err := rows.Scan(&id, &en); err != nil {
				return err
			}
			out[id] = en
		}
		return rows.Err()
	})
	return out, err
}

// LoadDisabled returns the module ids that must be disabled at startup:
// persisted admin choices overlaid with config pins. It performs no
// authorization (used by cmd wiring before Registry.SetDisabled).
func (s *ModuleService) LoadDisabled(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if s.db != nil {
		p, err := s.persisted(ctx)
		if err != nil {
			return nil, fmt.Errorf("admin: load module state: %w", err)
		}
		for id, en := range p {
			if !en {
				out[id] = true
			}
		}
	}
	for id, en := range s.pinned {
		if en {
			delete(out, id)
		} else {
			out[id] = true
		}
	}
	return out, nil
}

func (s *ModuleService) desired(states []module.State, persisted map[string]bool) map[string]bool {
	d := make(map[string]bool, len(states))
	for _, st := range states {
		en := st.Enabled
		if v, ok := persisted[st.Manifest.ID]; ok {
			en = v
		}
		if v, ok := s.pinned[st.Manifest.ID]; ok {
			en = v
		}
		d[st.Manifest.ID] = en
	}
	return d
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// List returns every registered module with runtime and desired state.
func (s *ModuleService) List(ctx context.Context) ([]ModuleView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	if s.reg == nil {
		return nil, httpx.Unavailable("module registry not configured")
	}
	persisted, err := s.persisted(ctx)
	if err != nil {
		return nil, err
	}
	states := s.reg.States()
	desired := s.desired(states, persisted)
	out := make([]ModuleView, 0, len(states))
	for _, st := range states {
		m := st.Manifest
		v := ModuleView{ID: m.ID, Version: m.Version, Description: m.Description, Required: m.Required,
			Dependencies: nonNil(m.Dependencies), Dependents: nonNil(st.Dependents), Permissions: nonNil(m.Permissions),
			Routes: nonNil(m.Routes), OwnedTables: nonNil(m.OwnedTables), Enabled: st.Enabled, Running: st.Running,
			Error: st.Error, DesiredEnabled: desired[m.ID]}
		if st.Running {
			t := st.StartedAt
			v.StartedAt = &t
		}
		_, v.PinnedByConfig = s.pinned[m.ID]
		v.RestartRequired = v.DesiredEnabled != v.Enabled
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// SetEnabled persists the desired state of an optional module after
// validating the dependency graph against the desired (not only running)
// set, so a sequence of changes pending a restart stays consistent.
func (s *ModuleService) SetEnabled(ctx context.Context, id string, enabled bool) (ModuleChange, error) {
	p, err := auth.RequireServerAdmin(ctx)
	if err != nil {
		return ModuleChange{}, err
	}
	if s.reg == nil {
		return ModuleChange{}, httpx.Unavailable("module registry not configured")
	}
	mod, ok := s.reg.Get(id)
	if !ok {
		return ModuleChange{}, httpx.NotFound("module")
	}
	if _, pinned := s.pinned[id]; pinned {
		return ModuleChange{}, httpx.Conflict(fmt.Sprintf("module %s is pinned by configuration (modules.%s)", id, id))
	}
	man := mod.Manifest()
	persisted, err := s.persisted(ctx)
	if err != nil {
		return ModuleChange{}, err
	}
	states := s.reg.States()
	desired := s.desired(states, persisted)
	pending := false
	var dependents []string
	for _, st := range states {
		if desired[st.Manifest.ID] != st.Enabled {
			pending = true
		}
		if st.Manifest.ID == id {
			dependents = st.Dependents
		}
	}
	if enabled {
		var missing []string
		for _, d := range man.Dependencies {
			if !desired[d] {
				missing = append(missing, d)
			}
		}
		if len(missing) > 0 {
			return ModuleChange{}, conflictWith(fmt.Sprintf("module %s requires disabled modules", id), map[string]any{"disabledDependencies": missing})
		}
		if !pending {
			if err := s.reg.CanEnable(id); err != nil {
				return ModuleChange{}, httpx.Conflict(err.Error())
			}
		}
	} else {
		if man.Required {
			return ModuleChange{}, httpx.Conflict(fmt.Sprintf("module %s is required and cannot be disabled", id))
		}
		var active []string
		for _, d := range dependents {
			if desired[d] {
				active = append(active, d)
			}
		}
		if len(active) > 0 {
			return ModuleChange{}, conflictWith(fmt.Sprintf("module %s is required by enabled modules", id), map[string]any{"enabledDependents": active})
		}
		if !pending {
			if err := s.reg.CanDisable(id); err != nil {
				return ModuleChange{}, httpx.Conflict(err.Error())
			}
		}
	}
	var actor any
	if p.UserID != uuid.Nil {
		actor = p.UserID
	}
	action := "module.disable"
	if enabled {
		action = "module.enable"
	}
	err = s.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO module_state (id, enabled, updated_at, updated_by) VALUES ($1,$2,now(),$3)
			ON CONFLICT (id) DO UPDATE SET enabled=EXCLUDED.enabled, updated_at=now(), updated_by=EXCLUDED.updated_by`, id, enabled, actor); err != nil {
			return err
		}
		return recordServerAudit(ctx, tx, action, "module", id, "success", map[string]any{"previous": desired[id], "enabled": enabled})
	})
	if err != nil {
		return ModuleChange{}, err
	}
	return ModuleChange{ID: id, Enabled: enabled, RestartRequired: enabled != s.reg.Enabled(id)}, nil
}
