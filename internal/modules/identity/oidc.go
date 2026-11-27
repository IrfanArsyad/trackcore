package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// OIDC login (TC-02-004), authorisation code flow with state, nonce and
// PKCE (S256). The state, nonce and verifier are stored server side
// (oidc_states, 10 minute expiry, single use) and bound to the browser by a
// random cookie whose hash is stored with the state. Accounts are linked by
// (issuer, subject); optionally by verified email (oidc.linkByEmail) or
// auto-registered into oidc.defaultTenant (oidc.autoRegister). Group claims
// (claim `oidc.groupsClaim`) drive oidc.allowGroup (deny when missing) and
// oidc.adminGroup (admin role for provisioned accounts), following upstream
// org.traccar.database.OpenIdProvider.

const (
	oidcCookie         = "tc_oidc"
	oidcStateTTL       = 10 * time.Minute
	defaultGroupsClaim = "groups"
)

type oidcClient struct {
	cfg  config.OIDCConfig
	http *http.Client

	mu       sync.Mutex
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	oauth    *oauth2.Config
}

func newOIDCClient(cfg config.OIDCConfig, client *http.Client) *oidcClient {
	return &oidcClient{cfg: cfg, http: client}
}

func (c *oidcClient) ctx(ctx context.Context) context.Context {
	return context.WithValue(oidc.ClientContext(ctx, c.http), oauth2.HTTPClient, c.http)
}

// init performs discovery lazily so that an unreachable IdP never blocks startup.
func (c *oidcClient) init(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.provider != nil {
		return nil
	}
	dctx, cancel := context.WithTimeout(c.ctx(ctx), 15*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(dctx, c.cfg.Issuer)
	if err != nil {
		return fmt.Errorf("oidc discovery: %w", err)
	}
	scopes := append([]string(nil), c.cfg.Scopes...)
	if !hasString(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}
	if (c.cfg.AdminGroup != "" || c.cfg.AllowGroup != "") && !hasString(scopes, c.groupsClaim()) {
		scopes = append(scopes, c.groupsClaim())
	}
	c.provider = p
	c.verifier = p.Verifier(&oidc.Config{ClientID: c.cfg.ClientID})
	c.oauth = &oauth2.Config{ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret.Get(), Endpoint: p.Endpoint(),
		RedirectURL: c.cfg.RedirectURL, Scopes: scopes}
	return nil
}

// groupsClaim is the configured claim holding group names (oidc.groupsClaim).
func (c *oidcClient) groupsClaim() string {
	if g := strings.TrimSpace(c.cfg.GroupsClaim); g != "" {
		return g
	}
	return defaultGroupsClaim
}

func hasString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// oidcError is a callback failure; the browser is redirected to the login
// page with the code, the reason is audited.
type oidcError struct {
	code   string
	reason string
}

func (e *oidcError) Error() string { return e.code + ": " + e.reason }

func oidcFail(code, reason string) error { return &oidcError{code: code, reason: reason} }

// safeReturn accepts only same-site absolute paths.
func safeReturn(p string) string {
	if p == "" || len(p) > 512 || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") {
		return "/"
	}
	if u, err := url.Parse(p); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return p
}

func (s *Service) oidcCookiePath() string { return "/api/v1/session/oidc" }

// OIDCLoginURL creates a pending authorisation request, sets the binding
// cookie and returns the IdP authorisation URL.
func (s *Service) OIDCLoginURL(w http.ResponseWriter, r *http.Request) (string, error) {
	if s.oidc == nil {
		return "", httpx.NotFound("oidc")
	}
	ctx := r.Context()
	if err := s.oidc.init(ctx); err != nil {
		s.log.Warn("identity: oidc discovery failed", "err", err)
		return "", httpx.Unavailable("single sign-on provider unavailable")
	}
	state, nonce, binding := randomToken(32), randomToken(32), randomToken(32)
	verifier := oauth2.GenerateVerifier()
	returnTo := safeReturn(r.URL.Query().Get("returnTo"))
	now := s.now()
	if err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		return s.repo.insertState(ctx, tx, hashToken(state), hashToken(binding), nonce, verifier, returnTo, now.Add(oidcStateTTL))
	}); err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: binding, Path: s.oidcCookiePath(), MaxAge: int(oidcStateTTL.Seconds()),
		HttpOnly: true, Secure: s.cfg.Security.SecureCookies, SameSite: http.SameSiteLaxMode})
	return s.oidc.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

type oidcClaims struct {
	Email             string `json:"email"`
	EmailVerified     any    `json:"email_verified"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
	Groups            any    `json:"-"` // read from the configured oidc.groupsClaim
}

// decodeClaims reads the standard claims plus the configured groups claim.
func decodeClaims(claims func(any) error, groupsClaim string) (oidcClaims, error) {
	var c oidcClaims
	if err := claims(&c); err != nil {
		return c, err
	}
	var raw map[string]any
	if err := claims(&raw); err != nil {
		return c, err
	}
	c.Groups = raw[groupsClaim]
	return c, nil
}

func (c *oidcClaims) verified() bool {
	switch v := c.EmailVerified.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

func (c *oidcClaims) groups() []string {
	switch v := c.Groups.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, g := range v {
			if s, ok := g.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func (c *oidcClaims) displayName() string {
	for _, n := range []string{c.Name, c.PreferredUsername, c.Email} {
		if n = strings.TrimSpace(n); n != "" {
			return truncate(n, 200)
		}
	}
	return "User"
}

// OIDCCallback completes the flow and returns the redirect target. On
// failure the target is /login?error=<code>.
func (s *Service) OIDCCallback(w http.ResponseWriter, r *http.Request) string {
	iss, returnTo, err := s.oidcCallback(w, r)
	if err != nil {
		code, reason := "oidc_failed", err.Error()
		var oe *oidcError
		if errors.As(err, &oe) {
			code, reason = oe.code, oe.reason
		}
		s.log.Info("identity: oidc login failed", "reason", reason)
		s.auditAnon(r.Context(), uuid.Nil, uuid.Nil, "session.login", audit.Failure, map[string]any{"method": sessOIDC, "reason": reason})
		return "/login?error=" + url.QueryEscape(code)
	}
	s.finishLogin(w, iss)
	return returnTo
}

func (s *Service) oidcCallback(w http.ResponseWriter, r *http.Request) (*issuedSession, string, error) {
	if s.oidc == nil {
		return nil, "", oidcFail("oidc_disabled", "oidc not enabled")
	}
	ctx := r.Context()
	// the binding cookie is single use
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: "", Path: s.oidcCookiePath(), MaxAge: -1, HttpOnly: true,
		Secure: s.cfg.Security.SecureCookies, SameSite: http.SameSiteLaxMode})
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		return nil, "", oidcFail("oidc_denied", "provider error: "+truncate(e, 64))
	}
	state, code := q.Get("state"), q.Get("code")
	if state == "" || code == "" || len(state) > 128 || len(code) > 4096 {
		return nil, "", oidcFail("oidc_state", "missing state or code")
	}
	var binding []byte
	var nonce, verifier, returnTo string
	var expires time.Time
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		binding, nonce, verifier, returnTo, expires, err = s.repo.takeState(ctx, tx, hashToken(state))
		return err
	})
	if database.IsNoRows(err) {
		return nil, "", oidcFail("oidc_state", "unknown or reused state")
	}
	if err != nil {
		return nil, "", err
	}
	if !s.now().Before(expires) {
		return nil, "", oidcFail("oidc_state", "expired state")
	}
	c, cerr := r.Cookie(oidcCookie)
	if cerr != nil || subtle.ConstantTimeCompare(hashToken(c.Value), binding) != 1 {
		return nil, "", oidcFail("oidc_state", "state not bound to this browser")
	}
	if err := s.oidc.init(ctx); err != nil {
		return nil, "", oidcFail("oidc_unavailable", err.Error())
	}
	octx := s.oidc.ctx(ctx)
	tok, err := s.oidc.oauth.Exchange(octx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, "", oidcFail("oidc_failed", "code exchange failed")
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return nil, "", oidcFail("oidc_failed", "no id_token in token response")
	}
	idt, err := s.oidc.verifier.Verify(octx, raw)
	if err != nil {
		return nil, "", oidcFail("oidc_failed", "id_token verification failed")
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(nonce)) != 1 {
		return nil, "", oidcFail("oidc_nonce", "nonce mismatch")
	}
	claims, err := decodeClaims(idt.Claims, s.oidc.groupsClaim())
	if err != nil {
		return nil, "", oidcFail("oidc_failed", "invalid claims")
	}
	if (claims.Email == "" || (claims.Groups == nil && (s.cfg.OIDC.AdminGroup != "" || s.cfg.OIDC.AllowGroup != ""))) &&
		s.oidc.provider.UserInfoEndpoint() != "" {
		if ui, err := s.oidc.provider.UserInfo(octx, oauth2.StaticTokenSource(tok)); err == nil && ui.Subject == idt.Subject {
			if extra, err := decodeClaims(ui.Claims, s.oidc.groupsClaim()); err == nil {
				if claims.Email == "" {
					claims.Email, claims.EmailVerified = extra.Email, extra.EmailVerified
				}
				if claims.Groups == nil {
					claims.Groups = extra.Groups
				}
				if claims.Name == "" {
					claims.Name = extra.Name
				}
			}
		}
	}
	groups := claims.groups()
	var isAdmin *bool
	if g := s.cfg.OIDC.AdminGroup; g != "" {
		v := hasString(groups, g)
		isAdmin = &v
	}
	if g := s.cfg.OIDC.AllowGroup; g != "" && !hasString(groups, g) && (isAdmin == nil || !*isAdmin) {
		return nil, "", oidcFail("oidc_forbidden", "required group missing")
	}
	u, err := s.oidcAccount(ctx, idt.Issuer, idt.Subject, &claims, isAdmin)
	if err != nil {
		return nil, "", err
	}
	now := s.now()
	var status string
	if err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		t, err := s.repo.getTenant(ctx, tx, u.TenantID)
		if err == nil {
			status = t.Status
		}
		return err
	}); err != nil {
		return nil, "", err
	}
	if !u.Active(now) || status != TenantActive {
		return nil, "", oidcFail("oidc_account", "account disabled, expired or tenant suspended")
	}
	s.dropRequestSession(ctx, r)
	var iss *issuedSession
	err = s.d.DB.Tx(ctx, database.Tenant(u.TenantID), func(tx pgx.Tx) error {
		if err := s.repo.setLastLogin(ctx, tx, u.TenantID, u.ID, now); err != nil {
			return err
		}
		if err := s.repo.touchIdentity(ctx, tx, idt.Issuer, idt.Subject, normalizeEmail(claims.Email), now); err != nil {
			return err
		}
		var err error
		if iss, err = s.newSessionTx(ctx, tx, r, u, sessOIDC, false); err != nil {
			return err
		}
		e := audit.Entry{TenantID: u.TenantID, ActorType: "user", ActorID: u.ID, Action: "session.login", ObjectType: "session",
			ObjectID: iss.sess.ID.String(), Details: map[string]any{"method": sessOIDC, "issuer": idt.Issuer}}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, "", err
	}
	return iss, returnTo, nil
}

// oidcAccount resolves (and links or provisions) the local account.
func (s *Service) oidcAccount(ctx context.Context, issuer, subject string, c *oidcClaims, isAdmin *bool) (*User, error) {
	email := normalizeEmail(c.Email)
	var tenant, user uuid.UUID
	var provisioned, found bool
	var byEmail *User
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		tenant, user, provisioned, err = s.repo.identityUser(ctx, tx, issuer, subject)
		if err == nil {
			found = true
			return nil
		}
		if !database.IsNoRows(err) {
			return err
		}
		if s.cfg.OIDC.LinkByEmail && c.verified() && validEmail(email) {
			byEmail, _, err = s.repo.userByEmail(ctx, tx, email)
			if database.IsNoRows(err) {
				return nil
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	switch {
	case found:
		return s.syncOIDCUser(ctx, tenant, user, provisioned, c, isAdmin)
	case byEmail != nil:
		err := s.d.DB.Tx(ctx, database.Tenant(byEmail.TenantID), func(tx pgx.Tx) error {
			if err := s.repo.insertIdentity(ctx, tx, byEmail.TenantID, byEmail.ID, issuer, subject, email, false, s.now()); err != nil {
				if database.IsUniqueViolation(err) {
					return oidcFail("oidc_account", "account already linked to another identity")
				}
				return err
			}
			e := audit.Entry{TenantID: byEmail.TenantID, ActorType: "user", ActorID: byEmail.ID, Action: "oidc.link",
				ObjectType: "user", ObjectID: byEmail.ID.String(), Details: map[string]any{"issuer": issuer, "via": "email"}}
			return audit.Record(ctx, tx, e)
		})
		if err != nil {
			return nil, err
		}
		return byEmail, nil
	case s.cfg.OIDC.AutoRegister:
		return s.provisionOIDCUser(ctx, issuer, subject, email, c, isAdmin)
	}
	return nil, oidcFail("oidc_account", "no linked account")
}

func (s *Service) provisionOIDCUser(ctx context.Context, issuer, subject, email string, c *oidcClaims, isAdmin *bool) (*User, error) {
	if !validEmail(email) {
		return nil, oidcFail("oidc_account", "provider returned no usable email")
	}
	var tenant uuid.UUID
	if err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		t, err := s.defaultTenant(ctx, tx, s.cfg.OIDC.DefaultTenant)
		if err != nil {
			return oidcFail("oidc_account", "no default tenant for auto-registration")
		}
		tenant = t.ID
		return nil
	}); err != nil {
		return nil, err
	}
	role := auth.RoleOperator
	if isAdmin != nil && *isAdmin {
		role = auth.RoleAdmin
	}
	deviceLimit, userLimit := s.quotasFor(ctx, role)
	var created *User
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		created, err = s.repo.insertUser(ctx, tx, &User{TenantID: tenant, Email: email, Name: c.displayName(), Role: role,
			DeviceLimit: deviceLimit, UserLimit: userLimit, Attributes: map[string]any{}})
		if database.IsUniqueViolation(err, "users_email_key") {
			return oidcFail("oidc_account", "email already registered to an unlinked account")
		}
		if err != nil {
			return err
		}
		if err := s.repo.insertIdentity(ctx, tx, tenant, created.ID, issuer, subject, email, true, s.now()); err != nil {
			return err
		}
		e := audit.Entry{TenantID: tenant, ActorType: "user", ActorID: created.ID, Action: "user.register", ObjectType: "user",
			ObjectID: created.ID.String(), Details: map[string]any{"method": sessOIDC, "issuer": issuer, "role": role}}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.publishUserChanged(tenant, created.ID, "create")
	return created, nil
}

// syncOIDCUser refreshes name and (for provisioned accounts) the admin role
// from the admin group, never demoting the last active admin.
func (s *Service) syncOIDCUser(ctx context.Context, tenant, id uuid.UUID, provisioned bool, c *oidcClaims, isAdmin *bool) (*User, error) {
	var out *User
	roleChanged := false
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		before := u.Role
		if provisioned {
			if name := c.displayName(); name != "User" {
				u.Name = name
			}
			if isAdmin != nil {
				switch {
				case *isAdmin && u.Role != auth.RoleAdmin:
					u.Role, u.UserLimit = auth.RoleAdmin, -1
				case !*isAdmin && u.Role == auth.RoleAdmin:
					n, err := s.repo.countOtherActiveAdmins(ctx, tx, tenant, id, s.now())
					if err != nil {
						return err
					}
					if n > 0 {
						u.Role = auth.RoleOperator
					}
				}
			}
		}
		roleChanged = before != u.Role
		if out, err = s.repo.updateUser(ctx, tx, u); err != nil {
			return err
		}
		if roleChanged {
			e := audit.Entry{TenantID: tenant, ActorType: "system", Action: "user.update", ObjectType: "user", ObjectID: id.String(),
				Details: map[string]any{"fields": []string{"role"}, "role": u.Role, "via": "oidc.adminGroup"}}
			return audit.Record(ctx, tx, e)
		}
		return nil
	})
	if database.IsNoRows(err) {
		return nil, oidcFail("oidc_account", "linked account no longer exists")
	}
	if err != nil {
		return nil, err
	}
	if roleChanged {
		s.publishPermissions(tenant, []uuid.UUID{id}, false)
		s.publishUserChanged(tenant, id, "update")
	}
	return out, nil
}
