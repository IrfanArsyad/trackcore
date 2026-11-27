package identity

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// TOTPIssuer is the issuer label shown by authenticator apps.
const TOTPIssuer = "TrackCore"

// maxTokensPerUser bounds API tokens per account.
const maxTokensPerUser = 100

func requireSession(ctx context.Context) (*auth.Principal, *authResult, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, nil, err
	}
	res, ok := resultFrom(ctx)
	if !ok || p.Method != auth.MethodSession || res.sess == nil {
		return nil, nil, errSessionRequired
	}
	return p, res, nil
}

func (s *Service) self(ctx context.Context, tx pgx.Tx, p *auth.Principal) (*User, error) {
	u, err := s.repo.getUser(ctx, tx, p.TenantID, p.UserID)
	if database.IsNoRows(err) {
		return nil, httpx.ErrUnauthenticated
	}
	return u, err
}

// CurrentSession returns the caller and, for cookie sessions, the CSRF token.
func (s *Service) CurrentSession(ctx context.Context) (*SessionInfo, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	info := &SessionInfo{Method: string(p.Method)}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		info.User, err = s.self(ctx, tx, p)
		return err
	})
	if err != nil {
		return nil, err
	}
	if res, ok := resultFrom(ctx); ok {
		switch {
		case res.sess != nil:
			info.Method = res.sess.Method
			info.CSRFToken = res.sess.csrf
			exp := res.sess.ExpiresAt
			info.ExpiresAt = &exp
			info.TOTPSetupRequired = res.sess.restricted
		case res.token != nil:
			exp := res.token.ExpiresAt
			info.ExpiresAt = &exp
		}
	}
	return info, nil
}

// GetAccount returns the caller's profile.
func (s *Service) GetAccount(ctx context.Context) (*User, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var u *User
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err = s.self(ctx, tx, p)
		return err
	})
	return u, err
}

// UpdateAccount changes the caller's name, phone and preferences. It is
// allowed for read-only accounts (personal settings only).
func (s *Service) UpdateAccount(ctx context.Context, in AccountInput) (*User, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var out *User
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		if in.Name.Set {
			u.Name = str(in.Name)
		}
		if in.Phone.Set {
			u.Phone = str(in.Phone)
		}
		if in.Preferences.Set {
			u.Preferences = Preferences{}
			if in.Preferences.Value != nil {
				u.Preferences = *in.Preferences.Value
			}
		}
		if out, err = s.repo.updateUser(ctx, tx, u); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "account.update", "user", p.UserID.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	s.publishUserChanged(p.TenantID, p.UserID, "update")
	return out, nil
}

// ChangePassword verifies the current password, stores the new one,
// revokes every other session and rotates the current one.
func (s *Service) ChangePassword(r *http.Request, in PasswordChange) (*issuedSession, error) {
	ctx := r.Context()
	p, res, err := requireSession(ctx)
	if err != nil {
		return nil, err
	}
	var v httpx.Validation
	v.Check(in.CurrentPassword != "", "currentPassword", "required")
	checkPassword(&v, "newPassword", &in.NewPassword, s.cfg.Security.PasswordMinLength)
	if err := v.Err(); err != nil {
		return nil, err
	}
	var u *User
	if err := s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err = s.self(ctx, tx, p)
		return err
	}); err != nil {
		return nil, err
	}
	if u.passwordHash == "" {
		return nil, httpx.Forbidden("no password is set for this account; use password reset")
	}
	if ok, _ := s.hasher.Verify(in.CurrentPassword, u.passwordHash, u.passwordSalt); !ok {
		s.recordFailure(ctx, u.Email, clientIP(r))
		s.auditAnon(ctx, p.TenantID, p.UserID, "password.change", audit.Failure, map[string]any{"reason": "invalid_current_password"})
		return nil, httpx.Invalid("currentPassword", "incorrect password")
	}
	hash, err := s.hasher.Hash(in.NewPassword)
	if err != nil {
		return nil, err
	}
	var iss *issuedSession
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.setPassword(ctx, tx, p.TenantID, p.UserID, hash); err != nil {
			return err
		}
		if _, err := s.repo.deleteUserSessions(ctx, tx, p.TenantID, p.UserID, uuid.Nil); err != nil {
			return err
		}
		var err error
		if iss, err = s.newSessionTx(ctx, tx, r, u, res.sess.Method, res.sess.restricted); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "password.change", "user", p.UserID.String()))
	})
	if err != nil {
		return nil, err
	}
	s.publishSessionRevoked(p.TenantID, p.UserID, "")
	return iss, nil
}

// ------------------------------------------------------------ TOTP

// GenerateTOTP creates a pending secret (enabled only after verification).
func (s *Service) GenerateTOTP(ctx context.Context) (*TOTPSetup, error) {
	p, _, err := requireSession(ctx)
	if err != nil {
		return nil, err
	}
	var setup *TOTPSetup
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		if u.totpSecret != "" {
			return httpx.Conflict("two-factor authentication is already enabled")
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: TOTPIssuer, AccountName: u.Email, Period: totpPeriod,
			Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err != nil {
			return err
		}
		pending := key.Secret()
		if err := s.repo.setTOTP(ctx, tx, p.TenantID, p.UserID, nil, &pending, u.totpLastStep); err != nil {
			return err
		}
		setup = &TOTPSetup{Secret: pending, URL: key.URL(), QRCode: totpQRCode(key)}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "totp.generate", "user", p.UserID.String()))
	})
	return setup, err
}

// totpQRSize is the edge length in pixels of the enrolment QR code.
const totpQRSize = 240

// totpQRCode renders the otpauth URI as a PNG data URI with the QR encoder
// already bundled by github.com/pquerna/otp (github.com/boombuler/barcode,
// MIT). It returns "" on failure; the secret and URI stay the fallback.
func totpQRCode(key *otp.Key) string {
	img, err := key.Image(totpQRSize, totpQRSize)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// EnableTOTP verifies a code for the pending secret, enables TOTP and
// rotates the session (which also lifts a totpEnforce restriction).
func (s *Service) EnableTOTP(r *http.Request, in TOTPCode) (*issuedSession, error) {
	ctx := r.Context()
	p, res, err := requireSession(ctx)
	if err != nil {
		return nil, err
	}
	var iss *issuedSession
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		if u.totpSecret != "" {
			return httpx.Conflict("two-factor authentication is already enabled")
		}
		if u.totpPending == "" {
			return httpx.Conflict("generate a secret first (POST /account/totp)")
		}
		step, ok := verifyTOTP(u.totpPending, in.Code, 0, s.now())
		if !ok {
			return httpx.Invalid("code", "invalid one-time code")
		}
		secret := u.totpPending
		if err := s.repo.setTOTP(ctx, tx, p.TenantID, p.UserID, &secret, nil, step); err != nil {
			return err
		}
		if _, err := s.repo.deleteUserSessions(ctx, tx, p.TenantID, p.UserID, uuid.Nil); err != nil {
			return err
		}
		u.totpSecret, u.TOTPEnabled = secret, true
		if iss, err = s.newSessionTx(ctx, tx, r, u, res.sess.Method, false); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "totp.enable", "user", p.UserID.String()))
	})
	if err != nil {
		return nil, err
	}
	s.publishSessionRevoked(p.TenantID, p.UserID, "")
	return iss, nil
}

// DisableTOTP turns TOTP off after verifying a current code.
func (s *Service) DisableTOTP(ctx context.Context, in TOTPCode) error {
	p, _, err := requireSession(ctx)
	if err != nil {
		return err
	}
	if s.cfg.Security.TOTPEnforce {
		return httpx.Forbidden("two-factor authentication is mandatory on this server")
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u, err := s.repo.getUserForUpdate(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		if u.totpSecret == "" {
			return httpx.Conflict("two-factor authentication is not enabled")
		}
		if _, ok := verifyTOTP(u.totpSecret, in.Code, u.totpLastStep, s.now()); !ok {
			return httpx.Invalid("code", "invalid one-time code")
		}
		if err := s.repo.setTOTP(ctx, tx, p.TenantID, p.UserID, nil, nil, 0); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "totp.disable", "user", p.UserID.String()))
	})
}

// ------------------------------------------------------------ sessions

// ListSessions returns the caller's active sessions.
func (s *Service) ListSessions(ctx context.Context) ([]*Session, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var out []*Session
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.listSessions(ctx, tx, p.TenantID, p.UserID, s.now())
		return err
	})
	for _, x := range out {
		x.Current = x.ID.String() == p.SessionID
	}
	return out, err
}

// RevokeSession deletes one of the caller's sessions.
func (s *Service) RevokeSession(ctx context.Context, id uuid.UUID) error {
	p, err := auth.Require(ctx)
	if err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteOwnSession(ctx, tx, p.TenantID, p.UserID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("session")
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "session.revoke", "session", id.String()))
	})
	if err != nil {
		return err
	}
	s.publishSessionRevoked(p.TenantID, p.UserID, id.String())
	return nil
}

// ------------------------------------------------------------ API tokens (TC-02-005)

// ListTokens returns the caller's API tokens (never the secret).
func (s *Service) ListTokens(ctx context.Context) ([]*APIToken, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var out []*APIToken
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.listTokens(ctx, tx, p.TenantID, p.UserID)
		return err
	})
	return out, err
}

// CreateToken issues an API token; the secret is returned only once. Only
// interactive sessions may create tokens (a token cannot mint tokens).
func (s *Service) CreateToken(ctx context.Context, in TokenInput) (*CreatedToken, error) {
	p, _, err := requireSession(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	maxTTL := s.cfg.Security.TokenMaxTTL.Duration
	if maxTTL <= 0 {
		maxTTL = 365 * 24 * time.Hour
	}
	name := strings.TrimSpace(in.Name)
	var v httpx.Validation
	v.Check(name != "", "name", "required")
	v.Check(utf8.RuneCountInString(name) <= 100, "name", "at most 100 characters")
	expires := now.Add(maxTTL)
	if in.ExpiresAt != nil {
		expires = in.ExpiresAt.UTC()
		v.Check(expires.After(now), "expiresAt", "must be in the future")
		v.Check(!expires.After(now.Add(maxTTL)), "expiresAt", "exceeds the maximum token lifetime of "+maxTTL.String())
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	secret := APITokenPrefix + randomToken(32)
	var created *APIToken
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.countTokens(ctx, tx, p.TenantID, p.UserID)
		if err != nil {
			return err
		}
		if n >= maxTokensPerUser {
			return httpx.ErrQuotaExceeded.WithDetails(map[string]int{"maxTokens": maxTokensPerUser})
		}
		k := &APIToken{TenantID: p.TenantID, UserID: p.UserID, Name: name, Prefix: secret[:len(APITokenPrefix)+6],
			CreatedAt: now, ExpiresAt: expires}
		if created, err = s.repo.insertToken(ctx, tx, k, hashToken(secret)); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "token.create", "token", created.ID.String())
		e.Details = map[string]any{"name": name, "expiresAt": expires}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	return &CreatedToken{APIToken: *created, Token: secret}, nil
}

// RevokeToken deletes one of the caller's API tokens.
func (s *Service) RevokeToken(ctx context.Context, id uuid.UUID) error {
	p, err := auth.Require(ctx)
	if err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteToken(ctx, tx, p.TenantID, p.UserID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("token")
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "token.revoke", "token", id.String()))
	})
	if err != nil {
		return err
	}
	// WebSocket connections authenticated by this token fail Revalidate.
	s.publishTokenRevoked(p.TenantID, p.UserID, id)
	return nil
}
