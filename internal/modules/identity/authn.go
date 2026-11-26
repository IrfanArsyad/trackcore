package identity

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Cookie and header names.
const (
	CookieName = "tc_session"
	CSRFHeader = "X-CSRF-Token"
	// APITokenPrefix marks API tokens (Authorization: Bearer tct_...).
	APITokenPrefix = "tct_"
)

// touchInterval throttles last_seen_at / last_used_at writes.
const touchInterval = time.Minute

var (
	errInvalidCredentials = &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "invalid email or password"}
	errTOTPRequired       = &httpx.Error{Status: http.StatusUnauthorized, Code: "totp_required", Message: "one-time code required"}
	errLockedOut          = &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many failed login attempts; try again later"}
	errTOTPSetupRequired  = &httpx.Error{Status: http.StatusForbidden, Code: "totp_setup_required", Message: "two-factor authentication must be enabled before continuing"}
	errSessionRequired    = httpx.Forbidden("this operation requires an interactive session")
)

// authResult is the resolved credential of a request.
type authResult struct {
	p      *auth.Principal
	user   *User
	sess   *Session  // cookie session, nil for API tokens
	token  *APIToken // API token, nil for sessions
	cookie bool
}

type resultKey struct{}

func withResult(ctx context.Context, r *authResult) context.Context {
	return context.WithValue(ctx, resultKey{}, r)
}

func resultFrom(ctx context.Context) (*authResult, bool) {
	r, ok := ctx.Value(resultKey{}).(*authResult)
	return r, ok && r != nil
}

func clientIP(r *http.Request) string {
	if ip := httpx.ClientIP(r.Context()); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func isUnsafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	}
	return true
}

func headerHasToken(v, token string) bool {
	for _, part := range strings.Split(v, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

// IsWebSocketUpgrade reports a WebSocket handshake request.
func IsWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") && headerHasToken(r.Header.Get("Connection"), "upgrade")
}

// authenticate resolves the request credential without CSRF/restriction checks.
func (s *Service) authenticate(r *http.Request) (*authResult, error) {
	ctx := r.Context()
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, cred, ok := strings.Cut(h, " ")
		cred = strings.TrimSpace(cred)
		if !ok || !strings.EqualFold(scheme, "Bearer") || cred == "" {
			return nil, httpx.ErrUnauthenticated
		}
		return s.authToken(ctx, cred)
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		return s.authSession(ctx, c.Value)
	}
	if IsWebSocketUpgrade(r) {
		if t := r.URL.Query().Get("token"); t != "" {
			return s.authToken(ctx, t)
		}
	}
	return nil, httpx.ErrUnauthenticated
}

func (s *Service) authSession(ctx context.Context, raw string) (*authResult, error) {
	if len(raw) > 128 {
		return nil, httpx.ErrUnauthenticated
	}
	var sess *Session
	var u *User
	var status string
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		sess, u, status, err = s.repo.sessionByHash(ctx, tx, hashToken(raw))
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if s.sessionExpired(sess, now) {
		_ = s.d.DB.Tx(ctx, database.Tenant(sess.TenantID), func(tx pgx.Tx) error {
			_, err := s.repo.deleteSession(ctx, tx, sess.TenantID, sess.ID)
			return err
		})
		return nil, httpx.ErrUnauthenticated
	}
	if !u.Active(now) || status != TenantActive {
		return nil, httpx.ErrUnauthenticated
	}
	if now.Sub(sess.LastSeenAt) >= touchInterval {
		if err := s.d.DB.Tx(ctx, database.Tenant(sess.TenantID), func(tx pgx.Tx) error {
			return s.repo.touchSession(ctx, tx, sess.TenantID, sess.ID, now)
		}); err != nil {
			return nil, err
		}
		sess.LastSeenAt = now
	}
	p := u.Principal(auth.MethodSession)
	p.SessionID = sess.ID.String()
	return &authResult{p: p, user: u, sess: sess, cookie: true}, nil
}

func (s *Service) sessionExpired(sess *Session, now time.Time) bool {
	if !now.Before(sess.ExpiresAt) {
		return true
	}
	idle := s.cfg.Security.SessionIdle.Duration
	return idle > 0 && now.Sub(sess.LastSeenAt) >= idle
}

func (s *Service) authToken(ctx context.Context, raw string) (*authResult, error) {
	if !strings.HasPrefix(raw, APITokenPrefix) || len(raw) > 128 {
		return nil, httpx.ErrUnauthenticated
	}
	var k *APIToken
	var u *User
	var status string
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		k, u, status, err = s.repo.tokenByHash(ctx, tx, hashToken(raw))
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !now.Before(k.ExpiresAt) || !u.Active(now) || status != TenantActive {
		return nil, httpx.ErrUnauthenticated
	}
	if k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) >= touchInterval {
		if err := s.d.DB.Tx(ctx, database.Tenant(k.TenantID), func(tx pgx.Tx) error {
			return s.repo.touchToken(ctx, tx, k.TenantID, k.ID, now)
		}); err != nil {
			return nil, err
		}
		k.LastUsedAt = &now
	}
	p := u.Principal(auth.MethodToken)
	p.TokenID = k.ID
	return &authResult{p: p, user: u, token: k}, nil
}

// csrfValid compares the X-CSRF-Token header with the session's token in
// constant time.
func csrfValid(r *http.Request, sess *Session) bool {
	got := r.Header.Get(CSRFHeader)
	if got == "" || sess.csrf == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(sess.csrf)) == 1
}

// originAllowed rejects cross-origin WebSocket handshakes authenticated by
// cookie (cross-site WebSocket hijacking).
func (s *Service) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pu, err := url.Parse(s.cfg.Server.PublicURL); err == nil && pu.Host != "" && strings.EqualFold(pu.Host, u.Host) {
		return true
	}
	for _, a := range s.cfg.Security.AllowedOrigins {
		if strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

// restrictedAllowed lists the endpoints a TOTP-enrolment session may use.
func restrictedAllowed(r *http.Request) bool {
	p := strings.TrimRight(r.URL.Path, "/")
	return strings.HasSuffix(p, "/account/totp") || strings.HasSuffix(p, "/session")
}

// check applies CSRF, origin and restriction policy to a cookie session.
func (s *Service) check(r *http.Request, res *authResult) error {
	if !res.cookie {
		return nil
	}
	if isUnsafe(r.Method) && !csrfValid(r, res.sess) {
		return httpx.ErrCSRF
	}
	if IsWebSocketUpgrade(r) && !s.originAllowed(r) {
		return httpx.Forbidden("cross-origin WebSocket request rejected")
	}
	if res.sess.restricted && !restrictedAllowed(r) {
		return errTOTPSetupRequired
	}
	return nil
}

// Authenticate implements auth.Authenticator. Cookie sessions still
// enrolling TOTP are refused; CSRF is enforced by Middleware only.
func (s *Service) Authenticate(r *http.Request) (*auth.Principal, error) {
	res, err := s.authenticate(r)
	if err != nil {
		return nil, err
	}
	if res.sess != nil && res.sess.restricted {
		return nil, errTOTPSetupRequired
	}
	return res.p, nil
}

// Middleware implements auth.Authenticator.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := s.authenticate(r)
		if err == nil {
			err = s.check(r, res)
		}
		if err != nil {
			if err == httpx.ErrCSRF || err == errTOTPSetupRequired { //nolint:errorlint // sentinel identity
				s.auditRequestDenied(r, res, err)
			}
			httpx.WriteError(w, r, err)
			return
		}
		ctx := withResult(auth.WithPrincipal(r.Context(), res.p), res)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Optional implements auth.Authenticator: attaches the principal when the
// credential is valid and passes its policy, never rejects.
func (s *Service) Optional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if res, err := s.authenticate(r); err == nil && s.check(r, res) == nil {
			r = r.WithContext(withResult(auth.WithPrincipal(r.Context(), res.p), res))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) auditRequestDenied(r *http.Request, res *authResult, err error) {
	if res == nil {
		return
	}
	ctx := auth.WithPrincipal(r.Context(), res.p)
	e := audit.FromContext(ctx, "session.request_denied", "session", res.p.SessionID)
	e.Outcome = audit.Denied
	e.Details = map[string]any{"reason": httpx.AsError(err).Code, "method": r.Method, "path": r.URL.Path}
	if err := s.d.DB.Tx(ctx, res.p.Scope(), func(tx pgx.Tx) error { return audit.Record(ctx, tx, e) }); err != nil {
		s.log.Warn("identity: audit denied request", "err", err)
	}
}

// ------------------------------------------------------------ cookies

func (s *Service) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if d := expires.Sub(s.now()); d > 0 {
		maxAge = int(d.Seconds())
	}
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", Domain: s.cfg.Security.CookieDomain,
		Expires: expires.UTC(), MaxAge: maxAge, HttpOnly: true, Secure: s.cfg.Security.SecureCookies, SameSite: http.SameSiteLaxMode})
}

func (s *Service) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", Domain: s.cfg.Security.CookieDomain,
		Expires: time.Unix(0, 0).UTC(), MaxAge: -1, HttpOnly: true, Secure: s.cfg.Security.SecureCookies, SameSite: http.SameSiteLaxMode})
}

// ------------------------------------------------------------ sessions

// issuedSession is a freshly created session including its secrets.
type issuedSession struct {
	sess  *Session
	token string
	user  *User
}

// newSessionTx creates a session for u inside a tenant transaction.
func (s *Service) newSessionTx(ctx context.Context, tx pgx.Tx, r *http.Request, u *User, method string, restricted bool) (*issuedSession, error) {
	now := s.now()
	ttl := s.cfg.Security.SessionTTL.Duration
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	token := randomToken(32)
	sess := &Session{TenantID: u.TenantID, UserID: u.ID, Method: method, IP: truncate(clientIP(r), 64),
		UserAgent: truncate(r.UserAgent(), 512), CreatedAt: now, ExpiresAt: now.Add(ttl), csrf: randomToken(32), restricted: restricted}
	created, err := s.repo.insertSession(ctx, tx, sess, hashToken(token))
	if err != nil {
		return nil, err
	}
	return &issuedSession{sess: created, token: token, user: u}, nil
}

// dropRequestSession deletes the session presented by the request cookie
// (rotation: a login never keeps a pre-existing session identifier).
func (s *Service) dropRequestSession(ctx context.Context, r *http.Request) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" || len(c.Value) > 128 {
		return
	}
	var old *Session
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		old, err = s.repo.deleteSessionByHash(ctx, tx, hashToken(c.Value))
		return err
	})
	if err == nil && old != nil {
		s.publishSessionRevoked(old.TenantID, old.UserID, old.ID.String())
	}
}

func (s *Service) finishLogin(w http.ResponseWriter, iss *issuedSession) *SessionInfo {
	s.setSessionCookie(w, iss.token, iss.sess.ExpiresAt)
	exp := iss.sess.ExpiresAt
	return &SessionInfo{User: iss.user, CSRFToken: iss.sess.csrf, Method: iss.sess.Method, ExpiresAt: &exp,
		TOTPSetupRequired: iss.sess.restricted}
}

func principalOf(iss *issuedSession) *auth.Principal {
	p := iss.user.Principal(auth.MethodSession)
	p.SessionID = iss.sess.ID.String()
	return p
}

// Login implements auth.Authenticator.
func (s *Service) Login(w http.ResponseWriter, r *http.Request, email, password, totpCode string) (*auth.Principal, error) {
	iss, err := s.passwordLogin(r, LoginInput{Email: email, Password: password, TOTP: totpCode})
	if err != nil {
		return nil, err
	}
	s.finishLogin(w, iss)
	return principalOf(iss), nil
}

// LoginToken implements auth.Authenticator (upstream GET /api/session?token=).
func (s *Service) LoginToken(w http.ResponseWriter, r *http.Request, token string) (*auth.Principal, error) {
	iss, err := s.tokenLogin(r, token)
	if err != nil {
		return nil, err
	}
	s.finishLogin(w, iss)
	return principalOf(iss), nil
}

func (s *Service) tokenLogin(r *http.Request, token string) (*issuedSession, error) {
	ctx := r.Context()
	res, err := s.authToken(ctx, strings.TrimSpace(token))
	if err != nil {
		s.auditAnon(ctx, uuid.Nil, uuid.Nil, "session.login_token", audit.Failure, map[string]any{"reason": "invalid_token"})
		return nil, err
	}
	if res.user.totpSecret == "" && s.cfg.Security.TOTPEnforce {
		return nil, errTOTPSetupRequired
	}
	s.dropRequestSession(ctx, r)
	var iss *issuedSession
	err = s.d.DB.Tx(ctx, database.Tenant(res.user.TenantID), func(tx pgx.Tx) error {
		var err error
		if iss, err = s.newSessionTx(ctx, tx, r, res.user, sessToken, false); err != nil {
			return err
		}
		e := audit.Entry{TenantID: res.user.TenantID, ActorType: "token", ActorID: res.user.ID, Action: "session.login_token",
			ObjectType: "session", ObjectID: iss.sess.ID.String(), Details: map[string]any{"tokenId": res.token.ID}}
		return audit.Record(ctx, tx, e)
	})
	return iss, err
}

// Logout implements auth.Authenticator: revokes the cookie session.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	defer s.clearSessionCookie(w)
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" || len(c.Value) > 128 {
		return nil
	}
	var old *Session
	err = s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		old, err = s.repo.deleteSessionByHash(ctx, tx, hashToken(c.Value))
		if database.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		e := audit.Entry{TenantID: old.TenantID, ActorType: "user", ActorID: old.UserID, Action: "session.logout",
			ObjectType: "session", ObjectID: old.ID.String()}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return err
	}
	if old != nil {
		s.publishSessionRevoked(old.TenantID, old.UserID, old.ID.String())
	}
	return nil
}

// Revalidate implements auth.Authenticator for long-lived connections
// (TC-02-012): it reloads the user and credential and fails when the user
// was disabled, expired, deleted, its tenant suspended, or its session or
// token revoked/expired. The returned principal reflects current role and
// flags.
func (s *Service) Revalidate(ctx context.Context, p *auth.Principal) (*auth.Principal, error) {
	if p == nil {
		return nil, httpx.ErrUnauthenticated
	}
	if p.Method == auth.MethodSystem {
		return p, nil
	}
	now := s.now()
	var fresh *auth.Principal
	err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUser(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		active, err := s.tenantActive(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		if !active || !u.Active(now) {
			return httpx.ErrUnauthenticated
		}
		switch p.Method {
		case auth.MethodSession:
			id, err := uuid.Parse(p.SessionID)
			if err != nil {
				return httpx.ErrUnauthenticated
			}
			sess, err := s.repo.getSession(ctx, tx, p.TenantID, id)
			if err != nil {
				return err
			}
			if sess.UserID != u.ID || s.sessionExpired(sess, now) || sess.restricted {
				return httpx.ErrUnauthenticated
			}
		case auth.MethodToken:
			k, err := s.repo.getToken(ctx, tx, p.TenantID, p.TokenID)
			if err != nil {
				return err
			}
			if k.UserID != u.ID || !now.Before(k.ExpiresAt) {
				return httpx.ErrUnauthenticated
			}
		default:
			return httpx.ErrUnauthenticated
		}
		fresh = u.Principal(p.Method)
		fresh.SessionID, fresh.TokenID = p.SessionID, p.TokenID
		return nil
	})
	if database.IsNoRows(err) {
		return nil, httpx.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return fresh, nil
}

// CSRFToken returns the CSRF token of the principal's cookie session (for
// adapters that render their own session responses).
func (s *Service) CSRFToken(ctx context.Context, p *auth.Principal) (string, error) {
	if p == nil || p.Method != auth.MethodSession {
		return "", nil
	}
	id, err := uuid.Parse(p.SessionID)
	if err != nil {
		return "", httpx.ErrUnauthenticated
	}
	var csrf string
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sess, err := s.repo.getSession(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		csrf = sess.csrf
		return nil
	})
	if database.IsNoRows(err) {
		return "", httpx.ErrUnauthenticated
	}
	return csrf, err
}

// auditAnon records an authentication event outside a principal context.
// Server-level entries (tenant uuid.Nil) are written in system scope.
func (s *Service) auditAnon(ctx context.Context, tenant, actor uuid.UUID, action, outcome string, details map[string]any) {
	scope := database.System()
	if tenant != uuid.Nil {
		scope = database.Tenant(tenant)
	}
	actorType := "anonymous"
	if actor != uuid.Nil {
		actorType = "user"
	}
	e := audit.Entry{TenantID: tenant, ActorType: actorType, ActorID: actor, Action: action, ObjectType: "user",
		Outcome: outcome, Details: details}
	if actor != uuid.Nil {
		e.ObjectID = actor.String()
	}
	if err := s.d.DB.Tx(context.WithoutCancel(ctx), scope, func(tx pgx.Tx) error { return audit.Record(ctx, tx, e) }); err != nil {
		s.log.Warn("identity: audit", "action", action, "err", err)
	}
}
