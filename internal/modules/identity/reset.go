package identity

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Password reset (TC-02-003). POST /password/reset always answers 202 so
// that account existence is not revealed. Tokens are random, stored only as
// SHA-256, expire after security.resetTokenTtl and are single use;
// completing a reset revokes every session of the account and any other
// outstanding reset token. At most maxResetsPerHour mails are sent per
// account. Without a configured Mailer the request is logged at WARN
// (never the token).

const maxResetsPerHour = 3

var errResetInvalid = httpx.Invalid("token", "invalid or expired reset token")

func (s *Service) resetTTL() time.Duration {
	if d := s.cfg.Security.ResetTokenTTL.Duration; d > 0 {
		return d
	}
	return time.Hour
}

// RequestPasswordReset issues a reset token and mails it when possible.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if !validEmail(email) || (s.cfg.OIDC.Enabled && s.cfg.OIDC.Force) {
		return nil
	}
	var u *User
	var status string
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		u, status, err = s.repo.userByEmail(ctx, tx, email)
		return err
	})
	if database.IsNoRows(err) {
		s.auditAnon(ctx, uuid.Nil, uuid.Nil, "password.reset_request", audit.Failure, map[string]any{"reason": "unknown_account"})
		return nil
	}
	if err != nil {
		return err
	}
	now := s.now()
	if !u.Active(now) || status != TenantActive {
		s.auditAnon(ctx, u.TenantID, u.ID, "password.reset_request", audit.Denied, map[string]any{"reason": "account_unavailable"})
		return nil
	}
	token := randomToken(32)
	throttled := false
	err = s.d.DB.Tx(ctx, database.Tenant(u.TenantID), func(tx pgx.Tx) error {
		n, err := s.repo.countRecentResets(ctx, tx, u.TenantID, u.ID, now.Add(-time.Hour))
		if err != nil {
			return err
		}
		e := audit.Entry{TenantID: u.TenantID, ActorType: "anonymous", Action: "password.reset_request", ObjectType: "user", ObjectID: u.ID.String()}
		if n >= maxResetsPerHour {
			throttled = true
			e.Outcome, e.Details = audit.Denied, map[string]any{"reason": "throttled"}
			return audit.Record(ctx, tx, e)
		}
		if err := s.repo.insertReset(ctx, tx, u.TenantID, u.ID, hashToken(token), now, now.Add(s.resetTTL())); err != nil {
			return err
		}
		return audit.Record(ctx, tx, e)
	})
	if err != nil || throttled {
		return err
	}
	if s.d.Mailer == nil {
		s.log.Warn("password reset requested but mail is not configured; the user cannot receive the reset link", "userId", u.ID)
		return nil
	}
	if err := s.d.Mailer.SendMail(context.WithoutCancel(ctx), s.resetMail(u, token)); err != nil {
		s.log.Warn("identity: password reset mail failed", "userId", u.ID, "err", err)
	}
	return nil
}

func (s *Service) resetMail(u *User, token string) contracts.Mail {
	link := "/reset-password?token=" + url.QueryEscape(token)
	if base := strings.TrimRight(s.cfg.Server.PublicURL, "/"); base != "" {
		link = base + link
	}
	ttl := s.resetTTL().Round(time.Minute)
	subject, body := "Password reset", "Hello %s,\n\nA password reset was requested for your TrackCore account.\nOpen the link below within %s to choose a new password:\n\n%s\n\nIf you did not request this, you can ignore this message.\n"
	if u.Preferences.Language == "id" {
		subject = "Atur ulang kata sandi"
		body = "Halo %s,\n\nPermintaan atur ulang kata sandi untuk akun TrackCore Anda telah diterima.\nBuka tautan berikut dalam %s untuk membuat kata sandi baru:\n\n%s\n\nAbaikan pesan ini jika Anda tidak memintanya.\n"
	}
	return contracts.Mail{To: []string{u.Email}, Subject: subject, Text: fmt.Sprintf(body, u.Name, ttl.String(), link)}
}

// CompletePasswordReset sets a new password from a valid reset token.
func (s *Service) CompletePasswordReset(ctx context.Context, token, password string) error {
	var v httpx.Validation
	token = strings.TrimSpace(token)
	v.Check(token != "" && len(token) <= 128, "token", "required")
	checkPassword(&v, "password", &password, s.cfg.Security.PasswordMinLength)
	if err := v.Err(); err != nil {
		return err
	}
	hash := hashToken(token)
	var tenant uuid.UUID
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		tenant, err = s.repo.resetTenant(ctx, tx, hash)
		return err
	})
	if database.IsNoRows(err) {
		s.auditAnon(ctx, uuid.Nil, uuid.Nil, "password.reset", audit.Failure, map[string]any{"reason": "unknown_token"})
		return errResetInvalid
	}
	if err != nil {
		return err
	}
	newHash, err := s.hasher.Hash(password)
	if err != nil {
		return err
	}
	var user uuid.UUID
	var email string
	err = s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		t, uid, _, expires, used, err := s.repo.takeReset(ctx, tx, hash)
		if err != nil {
			return err
		}
		now := s.now()
		if used || !now.Before(expires) || t != tenant {
			return errResetInvalid
		}
		u, err := s.repo.getUserForUpdate(ctx, tx, tenant, uid)
		if err != nil {
			return err
		}
		if !u.Active(now) {
			return errResetInvalid
		}
		user, email = uid, u.Email
		if err := s.repo.setPassword(ctx, tx, tenant, uid, newHash); err != nil {
			return err
		}
		if err := s.repo.consumeResets(ctx, tx, tenant, uid, now); err != nil {
			return err
		}
		if _, err := s.repo.deleteUserSessions(ctx, tx, tenant, uid, uuid.Nil); err != nil {
			return err
		}
		e := audit.Entry{TenantID: tenant, ActorType: "anonymous", Action: "password.reset", ObjectType: "user", ObjectID: uid.String()}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return errResetInvalid
	}
	if err != nil {
		if err == errResetInvalid { //nolint:errorlint // sentinel identity
			s.auditAnon(ctx, tenant, uuid.Nil, "password.reset", audit.Failure, map[string]any{"reason": "expired_or_used"})
		}
		return err
	}
	s.clearFailures(ctx, email)
	s.publishSessionRevoked(tenant, user, "")
	return nil
}
