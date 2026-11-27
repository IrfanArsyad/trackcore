package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Bootstrap (TC-02-001). While no account exists, POST /setup creates the
// first tenant and server administrator. It requires the one-time setup
// token: security.setupToken when configured, otherwise a random token
// generated once and persisted to <server.dataDir>/setup-token (mode 0600).
// The token value is never logged: a single WARN line names where to find it
// (the configured source, or the token file path). After the first account
// exists /setup returns 409 and the generated token file is removed.

// SetupTokenFile is the file name of the generated setup token.
const SetupTokenFile = "setup-token"

var errSetupDone = httpx.Conflict("setup has already been completed")

func (s *Service) setupTokenPath() string {
	dir := s.cfg.Server.DataDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, SetupTokenFile)
}

// SetupRequired reports whether no user exists yet.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	var any bool
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		any, err = s.repo.anyUser(ctx, tx)
		return err
	})
	return !any, err
}

// ensureSetupToken resolves (and if necessary creates) the setup token.
func (s *Service) ensureSetupToken() (string, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupToken != "" {
		return s.setupToken, nil
	}
	if v := strings.TrimSpace(s.cfg.Security.SetupToken.Get()); v != "" {
		s.setupToken = v
		if !s.setupLogged {
			s.setupLogged = true
			attrs := []any{}
			switch ref := s.cfg.Security.SetupToken; {
			case ref.Env != "":
				attrs = append(attrs, "setupTokenEnv", ref.Env)
			case ref.File != "":
				attrs = append(attrs, "setupTokenFile", ref.File)
			}
			s.log.Warn("initial setup required: create the first administrator in the web UI or with POST /api/v1/setup using the configured security.setupToken (the value is not logged)", attrs...)
		}
		return v, nil
	}
	path := s.setupTokenPath()
	if b, err := os.ReadFile(path); err == nil {
		if v := strings.TrimSpace(string(b)); len(v) >= 16 {
			s.setupToken = v
			s.logSetupToken(path)
			return v, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("identity: read setup token: %w", err)
	}
	v := randomToken(24)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("identity: create data dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(v+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("identity: write setup token: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	s.setupToken = v
	s.logSetupToken(path)
	return v, nil
}

// logSetupToken announces exactly once where the generated one-time setup
// token is stored. The token value itself is never logged (logs are shipped
// and retained; the file is 0600 and removed after setup).
func (s *Service) logSetupToken(path string) {
	if s.setupLogged {
		return
	}
	s.setupLogged = true
	s.log.Warn("initial setup required: create the first administrator in the web UI or with POST /api/v1/setup; the generated setup token is in setupTokenFile (the value is not logged)",
		"setupTokenFile", path)
}

func (s *Service) clearSetupToken() {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.setupToken = ""
	if s.cfg.Security.SetupToken.Get() == "" {
		if err := os.Remove(s.setupTokenPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.log.Warn("identity: remove setup token file", "err", err)
		}
	}
}

// Setup creates the first tenant and server administrator.
func (s *Service) Setup(ctx context.Context, in SetupInput) (*User, error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return nil, err
	}
	if !required {
		return nil, errSetupDone
	}
	want, err := s.ensureSetupToken()
	if err != nil {
		return nil, err
	}
	got := strings.TrimSpace(in.SetupToken)
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		s.auditAnon(ctx, uuid.Nil, uuid.Nil, "setup.complete", audit.Denied, map[string]any{"reason": "invalid_setup_token"})
		return nil, httpx.Forbidden("invalid setup token")
	}
	u, err := s.createFirstAdmin(ctx, in.Email, in.Name, in.Password, in.TenantName, "setup")
	if err != nil {
		return nil, err
	}
	s.clearSetupToken()
	return u, nil
}

// BootstrapAdmin creates the first tenant and server administrator without
// a setup token (CLI subcommand). It fails with a conflict once any user exists.
func (s *Service) BootstrapAdmin(ctx context.Context, email, name, password, tenantName string) error {
	if _, err := s.createFirstAdmin(ctx, email, name, password, tenantName, "cli"); err != nil {
		return err
	}
	s.clearSetupToken()
	return nil
}

func (s *Service) createFirstAdmin(ctx context.Context, email, name, password, tenantName, via string) (*User, error) {
	email = normalizeEmail(email)
	name, tenantName = strings.TrimSpace(name), strings.TrimSpace(tenantName)
	var v httpx.Validation
	v.Check(validEmail(email), "email", "must be a valid email address")
	checkName(&v, "name", name)
	checkName(&v, "tenantName", tenantName)
	checkPassword(&v, "password", &password, s.cfg.Security.PasswordMinLength)
	if err := v.Err(); err != nil {
		return nil, err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return nil, err
	}
	var created *User
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, database.AdvisoryKey("identity.setup")); err != nil {
			return err
		}
		exists, err := s.repo.anyUser(ctx, tx)
		if err != nil {
			return err
		}
		if exists {
			return errSetupDone
		}
		t, err := s.repo.insertTenant(ctx, tx, &Tenant{Name: tenantName, Status: TenantActive, Attributes: map[string]any{}})
		if err != nil {
			return err
		}
		u := &User{TenantID: t.ID, Email: email, Name: name, Role: auth.RoleAdmin, ServerAdmin: true, DeviceLimit: -1,
			UserLimit: -1, Attributes: map[string]any{}, passwordHash: hash}
		if created, err = s.repo.insertUser(ctx, tx, u); err != nil {
			return mapUserUnique(err)
		}
		e := audit.Entry{TenantID: t.ID, ActorType: "system", ActorID: created.ID, Action: "setup.complete", ObjectType: "user",
			ObjectID: created.ID.String(), Details: map[string]any{"via": via, "tenantId": t.ID}}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.log.Info("initial administrator created", "userId", created.ID, "tenantId", created.TenantID, "via", via)
	return created, nil
}

// ServerInfo returns the public server document.
func (s *Service) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return nil, err
	}
	m := s.cfg.Map
	// enabled basemap catalogue for anonymous pages (public share, login);
	// same shape as tracking map-config layers
	basemaps := []map[string]any{}
	for _, b := range m.Basemaps {
		if b.Disabled || b.ID == "" || b.URL == "" {
			continue
		}
		basemaps = append(basemaps, map[string]any{"id": b.ID, "name": b.Name, "type": b.Type, "url": b.URL,
			"attribution": b.Attribution, "maxZoom": b.MaxZoom, "dark": b.Dark, "preview": b.Preview,
			"basemap": true, "default": b.ID == m.DefaultBasemap})
	}
	return &ServerInfo{
		Version: s.d.Version, SetupRequired: required, Registration: s.registrationOpen(ctx),
		OIDCEnabled: s.cfg.OIDC.Enabled, OIDCForce: s.cfg.OIDC.Enabled && s.cfg.OIDC.Force,
		TOTPEnforce: s.cfg.Security.TOTPEnforce, PasswordMinLength: s.cfg.Security.PasswordMinLength,
		Map: map[string]any{"defaultLatitude": m.DefaultLatitude, "defaultLongitude": m.DefaultLongitude,
			"defaultZoom": m.DefaultZoom, "styleUrl": m.StyleURL, "tileUrl": m.TileURL, "attribution": m.Attribution,
			"defaultBasemap": m.DefaultBasemap, "basemaps": basemaps},
		Languages: append([]string(nil), Languages...),
	}, nil
}

// resolveTenant finds a tenant by UUID or (case-insensitive) name.
func (s *Service) resolveTenant(ctx context.Context, tx pgx.Tx, ref string) (*Tenant, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, pgx.ErrNoRows
	}
	if id, err := uuid.Parse(ref); err == nil {
		return s.repo.getTenant(ctx, tx, id)
	}
	return s.repo.tenantByName(ctx, tx, ref)
}

// defaultTenant resolves the tenant receiving self-registered and
// auto-provisioned users: the first configured reference (UUID or name),
// otherwise the only tenant when exactly one exists.
func (s *Service) defaultTenant(ctx context.Context, tx pgx.Tx, refs ...string) (*Tenant, error) {
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" {
			continue
		}
		t, err := s.resolveTenant(ctx, tx, ref)
		if database.IsNoRows(err) {
			return nil, httpx.Unavailable("the configured default tenant does not exist")
		}
		if err != nil {
			return nil, err
		}
		if t.Status != TenantActive {
			return nil, httpx.Unavailable("the default tenant is suspended")
		}
		return t, nil
	}
	n, err := s.repo.countTenants(ctx, tx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, httpx.Unavailable("no default tenant configured")
	}
	rows, err := s.repo.listTenants(ctx, tx, "", 1, 0)
	if err != nil || len(rows) == 0 {
		return nil, httpx.Unavailable("no default tenant configured")
	}
	if rows[0].Status != TenantActive {
		return nil, httpx.Unavailable("the default tenant is suspended")
	}
	return rows[0], nil
}

// Register performs self-registration when security.registration is on.
// New accounts are operators without any linked objects in the default
// tenant (security.registrationTenant, then oidc.defaultTenant, then
// tracking.defaultTenant, then the single
// existing tenant).
func (s *Service) Register(ctx context.Context, in RegisterInput) (*User, error) {
	if !s.registrationOpen(ctx) {
		return nil, httpx.Forbidden("registration is disabled")
	}
	email, name := normalizeEmail(in.Email), strings.TrimSpace(in.Name)
	var v httpx.Validation
	v.Check(validEmail(email), "email", "must be a valid email address")
	checkName(&v, "name", name)
	checkPassword(&v, "password", &in.Password, s.cfg.Security.PasswordMinLength)
	if err := v.Err(); err != nil {
		return nil, err
	}
	if required, err := s.SetupRequired(ctx); err != nil {
		return nil, err
	} else if required {
		return nil, httpx.Conflict("initial setup has not been completed")
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return nil, err
	}
	var tenant uuid.UUID
	if err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		t, err := s.defaultTenant(ctx, tx, s.registrationTenant(ctx), s.cfg.Security.RegistrationTenant, s.cfg.OIDC.DefaultTenant, s.cfg.Tracking.DefaultTenant)
		if err != nil {
			return err
		}
		tenant = t.ID
		return nil
	}); err != nil {
		return nil, err
	}
	var created *User
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		role := s.registrationRole(ctx)
		deviceLimit, userLimit := s.quotasFor(ctx, role)
		u := &User{TenantID: tenant, Email: email, Name: name, Role: role, DeviceLimit: deviceLimit, UserLimit: userLimit,
			Attributes: map[string]any{}, passwordHash: hash}
		var err error
		if created, err = s.repo.insertUser(ctx, tx, u); err != nil {
			return mapUserUnique(err)
		}
		e := audit.Entry{TenantID: tenant, ActorType: "anonymous", Action: "user.register", ObjectType: "user", ObjectID: created.ID.String()}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.publishUserChanged(tenant, created.ID, "create")
	return created, nil
}
