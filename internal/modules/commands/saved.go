package commands

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// ------------------------------------------------------------ discovery

// Types returns the command catalog. With a device, only types its
// protocol supports are returned (custom only when the protocol is still
// unknown); textChannel restricts to types deliverable by SMS.
func (s *Service) Types(ctx context.Context, deviceID *uuid.UUID, textChannel bool) ([]TypeInfo, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if deviceID == nil {
		return AllTypes(), nil
	}
	if err := s.d.Devices.CanReadDevice(ctx, p, *deviceID); err != nil {
		return nil, err
	}
	dev, err := s.d.Directory.Get(ctx, p.TenantID, *deviceID)
	if err != nil {
		return nil, err
	}
	out := []TypeInfo{}
	for _, t := range AllTypes() {
		if textChannel {
			if t.Type == TypeCustom || (s.d.Text != nil && dev.Protocol != "" && s.supported(dev.Protocol, t.Type)) {
				out = append(out, t)
			}
			continue
		}
		if s.supported(dev.Protocol, t.Type) {
			out = append(out, t)
		}
	}
	return out, nil
}

// ------------------------------------------------------------ saved commands

func (s *Service) visibleSaved(ctx context.Context, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjCommand)
	if err != nil || all {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func (s *Service) getSavedFor(ctx context.Context, p *auth.Principal, id uuid.UUID) (*SavedCommand, error) {
	if err := s.d.Access.CanRead(ctx, p, auth.ObjCommand, id); err != nil {
		return nil, err
	}
	var sc *SavedCommand
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		sc, err = s.repo.getSaved(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("saved command")
	}
	return sc, err
}

// ListSaved lists visible saved commands; with a device, only commands
// linked to it (directly or via its groups) and supported by its protocol
// (upstream GET /api/commands/send?deviceId).
func (s *Service) ListSaved(ctx context.Context, deviceID *uuid.UUID, page httpx.Page) ([]*SavedCommand, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	vis, err := s.visibleSaved(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var restrict []uuid.UUID
	proto := ""
	if deviceID != nil {
		if err := s.d.Devices.CanReadDevice(ctx, p, *deviceID); err != nil {
			return nil, "", err
		}
		dev, err := s.d.Directory.Get(ctx, p.TenantID, *deviceID)
		if err != nil {
			return nil, "", err
		}
		proto = dev.Protocol
		var groups []uuid.UUID
		if dev.GroupID != nil {
			if groups, err = s.d.Directory.GroupAncestors(ctx, p.TenantID, *dev.GroupID); err != nil {
				return nil, "", err
			}
		}
		err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
			restrict, err = s.repo.savedForDevice(ctx, tx, p.TenantID, *deviceID, groups)
			return err
		})
		if err != nil {
			return nil, "", err
		}
		if restrict == nil {
			restrict = []uuid.UUID{}
		}
	}
	var out []*SavedCommand
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.listSaved(ctx, tx, p.TenantID, vis, restrict, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	out = httpx.Trim(out, page)
	if deviceID != nil {
		filtered := out[:0]
		for _, sc := range out {
			if sc.TextChannel {
				if sc.Type == TypeCustom || (s.d.Text != nil && proto != "" && s.supported(proto, sc.Type)) {
					filtered = append(filtered, sc)
				}
			} else if s.supported(proto, sc.Type) {
				filtered = append(filtered, sc)
			}
		}
		out = filtered
	}
	return out, next, nil
}

// GetSaved returns one visible saved command.
func (s *Service) GetSaved(ctx context.Context, id uuid.UUID) (*SavedCommand, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return s.getSavedFor(ctx, p, id)
}

func applySaved(sc *SavedCommand, in *SavedInput) {
	if in.Description.Set {
		sc.Description = ostr(in.Description)
	}
	if in.Type.Set {
		sc.Type = ostr(in.Type)
	}
	if in.TextChannel.Set && in.TextChannel.Value != nil {
		sc.TextChannel = *in.TextChannel.Value
	}
	if in.Attributes.Set {
		sc.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			sc.Attributes = *in.Attributes.Value
		}
	}
}

func requireCommandWriter(ctx context.Context) (*auth.Principal, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanSendCommands() {
		return nil, httpx.Forbidden("command management is not permitted for this account")
	}
	return p, nil
}

// CreateSaved stores a saved command (schema-validated) linked to its creator.
func (s *Service) CreateSaved(ctx context.Context, in SavedInput) (*SavedCommand, error) {
	p, err := requireCommandWriter(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(true); err != nil {
		return nil, err
	}
	sc := &SavedCommand{TenantID: p.TenantID, Attributes: map[string]any{}}
	applySaved(sc, &in)
	if err := ValidateAttributes(sc.Type, sc.Attributes); err != nil {
		return nil, err
	}
	var created *SavedCommand
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insertSaved(ctx, tx, sc); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjCommand, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "command.saved.create", "saved_command", created.ID.String())
		e.Details = map[string]any{"type": created.Type}
		return audit.Record(ctx, tx, e)
	})
	return created, err
}

// UpdateSaved applies present fields.
func (s *Service) UpdateSaved(ctx context.Context, id uuid.UUID, in SavedInput) (*SavedCommand, error) {
	p, err := requireCommandWriter(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjCommand, id); err != nil {
		return nil, err
	}
	if err := in.Validate(false); err != nil {
		return nil, err
	}
	var updated *SavedCommand
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sc, err := s.repo.getSaved(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		applySaved(sc, &in)
		if err := ValidateAttributes(sc.Type, sc.Attributes); err != nil {
			return err
		}
		if updated, err = s.repo.updateSaved(ctx, tx, sc); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "command.saved.update", "saved_command", id.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("saved command")
	}
	return updated, err
}

// DeleteSaved removes a saved command (history keeps savedCommandId).
func (s *Service) DeleteSaved(ctx context.Context, id uuid.UUID) error {
	p, err := requireCommandWriter(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjCommand, id); err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteSaved(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("saved command")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjCommand, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "command.saved.delete", "saved_command", id.String()))
	})
}

// Links implements module.LinkProvider: device→command and group→command.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	mk := func(table, col, what string) auth.LinkHandler {
		return auth.LinkHandler{
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, cmd uuid.UUID) error {
				if _, err := s.repo.getSaved(ctx, tx, tenant, cmd); err != nil {
					if database.IsNoRows(err) {
						return httpx.NotFound("saved command")
					}
					return err
				}
				err := s.repo.link(ctx, tx, table, col, tenant, owner, cmd)
				if database.IsForeignKeyViolation(err) {
					return httpx.NotFound(what)
				}
				return err
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, cmd uuid.UUID) error {
				return s.repo.unlink(ctx, tx, table, col, tenant, owner, cmd)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.linked(ctx, tx, table, col, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.owners(ctx, tx, table, col, tenant, property)
			},
		}
	}
	return map[auth.LinkKey]auth.LinkHandler{
		{Owner: auth.ObjDevice, Property: auth.ObjCommand}: mk("command_devices", "device_id", "device"),
		{Owner: auth.ObjGroup, Property: auth.ObjCommand}:  mk("command_groups", "group_id", "group"),
	}
}

// SendSavedCommand sends a saved command on behalf of the system (used by
// the notifications "command" channel, upstream NotificatorCommand). The
// key makes repeated deliveries of the same notification idempotent; risky
// commands still require approval and safe-state validation.
func (s *Service) SendSavedCommand(ctx context.Context, tenant, savedCommandID, deviceID uuid.UUID, key string) (*Command, error) {
	if len(key) > 120 {
		key = key[:120]
	}
	key = strings.Map(func(r rune) rune {
		if r < 0x21 || r > 0x7e {
			return '_'
		}
		return r
	}, key)
	sctx := auth.WithPrincipal(ctx, auth.System(tenant))
	c, _, err := s.Send(sctx, SendInput{DeviceID: deviceID, SavedCommandID: &savedCommandID}, "auto:"+key)
	return c, err
}
