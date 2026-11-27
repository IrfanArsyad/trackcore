package identity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
)

const resetTestSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

func (e *env) enableTOTP(u *User) {
	e.t.Helper()
	secret := resetTestSecret
	err := e.db.Tx(context.Background(), database.Tenant(u.TenantID), func(tx pgx.Tx) error {
		return e.s.repo.setTOTP(context.Background(), tx, u.TenantID, u.ID, &secret, nil, 0)
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// loggedInTOTP signs in a user whose TOTP secret is resetTestSecret.
func (e *env) loggedInTOTP(email string) *client {
	e.t.Helper()
	code, _ := totp.GenerateCode(resetTestSecret, e.clock.Now())
	c := e.client()
	r := c.do(http.MethodPost, "/session", LoginInput{Email: email, Password: testPassword, TOTP: code})
	if r.status != http.StatusOK {
		e.t.Fatalf("totp login %s: %d %s", email, r.status, r.body)
	}
	var info SessionInfo
	r.decode(e.t, &info)
	c.csrf = info.CSRFToken
	return c
}

// Administrative 2FA reset (DELETE /users/{id}/totp): permission-checked
// like user updates, tenant-scoped (no IDOR), audited, revokes sessions.
func TestAdminResetsUserTOTP(t *testing.T) {
	e := newEnv(t)
	ta, tb := e.tenant("A"), e.tenant("B")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	mgr := e.user(ta, "manager@example.org", role(auth.RoleManager))
	e.user(ta, "operator@example.org")
	mfa := e.user(ta, "mfa@example.org")
	team := e.user(ta, "team@example.org")
	plain := e.user(ta, "plain@example.org")
	root := e.user(ta, "root@example.org", role(auth.RoleAdmin), serverAdmin())
	e.user(tb, "admin-b@example.org", role(auth.RoleAdmin))
	for _, u := range []*User{mfa, team, root} {
		e.enableTOTP(u)
	}
	e.link(ta, mgr.ID, auth.ObjUser, team.ID)

	victim := e.loggedInTOTP("mfa@example.org")
	victim.expect(http.MethodGet, "/session", nil, http.StatusOK)

	path := func(u *User) string { return "/users/" + u.ID.String() + "/totp" }
	// unauthenticated, other tenant (IDOR), unprivileged and unmanaged callers
	e.client().expect(http.MethodDelete, path(mfa), nil, http.StatusUnauthorized)
	e.loggedIn("admin-b@example.org").expect(http.MethodDelete, path(mfa), nil, http.StatusNotFound)
	e.loggedIn("operator@example.org").expect(http.MethodDelete, path(mfa), nil, http.StatusNotFound)
	m := e.loggedIn("manager@example.org")
	m.expect(http.MethodDelete, path(mfa), nil, http.StatusNotFound)
	m.expect(http.MethodDelete, "/users/"+uuid.NewString()+"/totp", nil, http.StatusNotFound)
	if r := m.do(http.MethodDelete, "/users/not-a-uuid/totp", nil); r.status < 400 || r.status >= 500 {
		t.Fatalf("malformed id: %d", r.status)
	}
	if e.auditCount("user.totp_reset", "success") != 0 {
		t.Fatal("denied reset audited as success")
	}

	a := e.loggedIn("admin@example.org")
	a.expect(http.MethodDelete, path(admin), nil, http.StatusForbidden) // self
	a.expect(http.MethodDelete, path(plain), nil, http.StatusConflict)  // nothing to reset
	a.expect(http.MethodDelete, path(root), nil, http.StatusForbidden)  // server admin
	a.expect(http.MethodDelete, path(mfa), nil, http.StatusNoContent)
	m.expect(http.MethodDelete, path(team), nil, http.StatusNoContent) // manager of the user

	victim.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized) // sessions revoked
	var info SessionInfo
	e.client().login("mfa@example.org", testPassword).decode(t, &info) // no second factor any more
	if info.User == nil || info.User.TOTPEnabled {
		t.Fatalf("totp still enabled: %+v", info.User)
	}
	if n := e.auditCount("user.totp_reset", "success"); n != 2 {
		t.Fatalf("audit entries: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM users WHERE id = ANY($1) AND (totp_secret IS NOT NULL AND totp_secret <> '')`,
		[]uuid.UUID{mfa.ID, team.ID}); n != 0 {
		t.Fatalf("secrets not cleared: %d", n)
	}
}

// Enrolment returns a scannable QR code next to the manual secret/URI, and
// a restricted (totpEnforce) session can still read and end its session.
func TestTOTPEnrolmentQRCodeAndRestrictedSessionEndpoints(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) { c.Security.TOTPEnforce = true }))
	ta := e.tenant("A")
	e.user(ta, "new@example.org")
	c := e.client()
	if r := c.login("new@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("login: %d", r.status)
	}
	var setup TOTPSetup
	c.expect(http.MethodPost, "/account/totp", nil, http.StatusOK).decode(t, &setup)
	if !strings.HasPrefix(setup.QRCode, "data:image/png;base64,") || len(setup.QRCode) < 200 || setup.Secret == "" || setup.URL == "" {
		t.Fatalf("setup: %+v", setup)
	}
	if r := c.expect(http.MethodGet, "/probe", nil, http.StatusForbidden); r.code() != "totp_setup_required" {
		t.Fatalf("restricted code: %s", r.body)
	}
	c.expect(http.MethodDelete, "/session", nil, http.StatusNoContent)
	c.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
}
