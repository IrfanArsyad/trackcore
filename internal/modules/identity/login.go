package identity

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Brute-force protection (TC-02-006). Failures are counted per account
// (any submitted email, registered or not, so lockout never reveals account
// existence) and per client IP inside a sliding window of
// security.loginLockout; reaching security.loginMaxAttempts locks the key
// for security.loginLockout. The IP threshold is ipAttemptFactor times
// larger so that shared NAT addresses are not locked by a single user.
const ipAttemptFactor = 3

func acctKey(email string) string { return "acct:" + truncate(email, 254) }
func ipKey(ip string) string      { return "ip:" + truncate(ip, 64) }

func (s *Service) maxAttempts() int {
	if n := s.cfg.Security.LoginMaxAttempts; n > 0 {
		return n
	}
	return 10
}

func (s *Service) lockout() time.Duration {
	if d := s.cfg.Security.LoginLockout.Duration; d > 0 {
		return d
	}
	return 15 * time.Minute
}

// lockedOut reports whether either key is currently locked.
func (s *Service) lockedOut(ctx context.Context, email, ip string) (bool, error) {
	var locked bool
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		m, err := s.repo.attempts(ctx, tx, []string{acctKey(email), ipKey(ip)})
		if err != nil {
			return err
		}
		now := s.now()
		for _, a := range m {
			if a.lockedUntil != nil && now.Before(*a.lockedUntil) {
				locked = true
			}
		}
		return nil
	})
	return locked, err
}

func (s *Service) recordFailure(ctx context.Context, email, ip string) {
	now := s.now()
	err := s.d.DB.Tx(context.WithoutCancel(ctx), database.System(), func(tx pgx.Tx) error {
		if err := s.repo.recordFailure(ctx, tx, acctKey(email), s.maxAttempts(), s.lockout(), now); err != nil {
			return err
		}
		return s.repo.recordFailure(ctx, tx, ipKey(ip), s.maxAttempts()*ipAttemptFactor, s.lockout(), now)
	})
	if err != nil {
		s.log.Warn("identity: record login failure", "err", err)
	}
}

func (s *Service) clearFailures(ctx context.Context, email string) {
	if err := s.d.DB.Tx(context.WithoutCancel(ctx), database.System(), func(tx pgx.Tx) error {
		return s.repo.clearAttempts(ctx, tx, acctKey(email))
	}); err != nil {
		s.log.Warn("identity: clear login failures", "err", err)
	}
}

// passwordLogin verifies credentials and TOTP and creates a new session
// (TC-02-002). Every failure returns the same generic error; the audit log
// records the precise reason.
func (s *Service) passwordLogin(r *http.Request, in LoginInput) (*issuedSession, error) {
	ctx := r.Context()
	if s.cfg.OIDC.Enabled && s.cfg.OIDC.Force {
		return nil, httpx.Forbidden("password login is disabled; use single sign-on")
	}
	email := normalizeEmail(in.Email)
	var v httpx.Validation
	v.Check(email != "" && len(email) <= 254, "email", "required")
	v.Check(in.Password != "" && len(in.Password) <= 1024, "password", "required")
	v.Check(len(in.TOTP) <= 16, "totp", "invalid")
	if err := v.Err(); err != nil {
		return nil, err
	}
	ip := clientIP(r)
	locked, err := s.lockedOut(ctx, email, ip)
	if err != nil {
		return nil, err
	}
	if locked {
		s.auditAnon(ctx, uuid.Nil, uuid.Nil, "session.login", audit.Denied, map[string]any{"reason": "locked_out"})
		return nil, errLockedOut
	}
	var u *User
	var status string
	err = s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		u, status, err = s.repo.userByEmail(ctx, tx, email)
		return err
	})
	if err != nil && !database.IsNoRows(err) {
		return nil, err
	}
	ok, rehash := false, false
	if u != nil && u.passwordHash != "" {
		ok, rehash = s.hasher.Verify(in.Password, u.passwordHash, u.passwordSalt)
	} else {
		s.hasher.Verify(in.Password, s.dummyHash, "") // equalise timing for unknown accounts
	}
	if !ok {
		s.recordFailure(ctx, email, ip)
		if u != nil {
			s.auditAnon(ctx, u.TenantID, u.ID, "session.login", audit.Failure, map[string]any{"reason": "invalid_password"})
		} else {
			s.auditAnon(ctx, uuid.Nil, uuid.Nil, "session.login", audit.Failure, map[string]any{"reason": "unknown_account"})
		}
		return nil, errInvalidCredentials
	}
	now := s.now()
	if !u.Active(now) || status != TenantActive {
		reason := "account_disabled"
		switch {
		case status != TenantActive:
			reason = "tenant_suspended"
		case u.Expired(now):
			reason = "account_expired"
		}
		s.auditAnon(ctx, u.TenantID, u.ID, "session.login", audit.Denied, map[string]any{"reason": reason})
		return nil, errInvalidCredentials
	}
	var totpStep int64
	restricted := false
	if u.totpSecret != "" {
		if strings.TrimSpace(in.TOTP) == "" {
			return nil, errTOTPRequired
		}
		step, valid := verifyTOTP(u.totpSecret, in.TOTP, u.totpLastStep, now)
		if !valid {
			s.recordFailure(ctx, email, ip)
			s.auditAnon(ctx, u.TenantID, u.ID, "session.login", audit.Failure, map[string]any{"reason": "invalid_totp"})
			return nil, errInvalidCredentials
		}
		totpStep = step
	} else if s.cfg.Security.TOTPEnforce {
		restricted = true
	}
	var newHash string
	if rehash {
		if newHash, err = s.hasher.Hash(in.Password); err != nil {
			return nil, err
		}
	}
	s.dropRequestSession(ctx, r)
	var iss *issuedSession
	err = s.d.DB.Tx(ctx, database.Tenant(u.TenantID), func(tx pgx.Tx) error {
		if newHash != "" {
			if err := s.repo.setPassword(ctx, tx, u.TenantID, u.ID, newHash); err != nil {
				return err
			}
		}
		if totpStep > 0 {
			if err := s.repo.setTOTPStep(ctx, tx, u.TenantID, u.ID, totpStep); err != nil {
				return err
			}
		}
		if err := s.repo.setLastLogin(ctx, tx, u.TenantID, u.ID, now); err != nil {
			return err
		}
		var err error
		if iss, err = s.newSessionTx(ctx, tx, r, u, sessPassword, restricted); err != nil {
			return err
		}
		e := audit.Entry{TenantID: u.TenantID, ActorType: "user", ActorID: u.ID, Action: "session.login",
			ObjectType: "session", ObjectID: iss.sess.ID.String(),
			Details: map[string]any{"method": sessPassword, "rehashed": newHash != "", "totp": totpStep > 0, "restricted": restricted}}
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	u.LastLoginAt = &now
	u.HasPassword = true
	s.clearFailures(ctx, email)
	return iss, nil
}

// ------------------------------------------------------------ TOTP (TC-02 / pquerna/otp)

const totpPeriod = 30

var totpOpts = totp.ValidateOpts{Period: totpPeriod, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

// verifyTOTP accepts the current, previous or next 30 s step, rejecting any
// step not newer than lastStep (replay protection). It returns the matched step.
func verifyTOTP(secret, code string, lastStep int64, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		st := cur + d
		if st <= lastStep {
			continue
		}
		want, err := totp.GenerateCodeCustom(secret, time.Unix(st*totpPeriod, 0).UTC(), totpOpts)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return st, true
		}
	}
	return 0, false
}
