package identity

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

func tokenFromMail(t *testing.T, m contracts.Mail) string {
	t.Helper()
	i := strings.Index(m.Text, "token=")
	if i < 0 {
		t.Fatalf("no token in mail: %q", m.Text)
	}
	raw := m.Text[i+len("token="):]
	if j := strings.IndexAny(raw, " \n"); j >= 0 {
		raw = raw[:j]
	}
	tok, err := url.QueryUnescape(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// TC-02-003: password reset with expiring single-use hashed tokens.
func TestPasswordResetFlow(t *testing.T) {
	var logs syncBuffer
	e := newEnv(t, withLog(&logs), withConfig(func(c *config.Config) {
		c.Server.PublicURL = "https://track.example.org"
		c.Security.ResetTokenTTL = config.Duration{Duration: 30 * time.Minute}
	}))
	ta := e.tenant("A")
	u := e.user(ta, "forgot@example.org")
	e.db.Exec(t, `UPDATE users SET preferences='{"language":"id"}' WHERE id=$1`, u.ID)
	session := e.loggedIn("forgot@example.org")
	c := e.client()

	// unknown and malformed emails still get 202 and no mail
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "ghost@example.org"}, http.StatusAccepted)
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "not-an-email"}, http.StatusAccepted)
	if _, n := e.mail.last(); n != 0 {
		t.Fatal("mail sent for unknown account")
	}
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "Forgot@example.org"}, http.StatusAccepted)
	m, n := e.mail.last()
	if n != 1 || m.To[0] != "forgot@example.org" || !strings.Contains(m.Text, "https://track.example.org/reset-password?token=") ||
		m.Subject != "Atur ulang kata sandi" {
		t.Fatalf("mail: %+v", m)
	}
	token := tokenFromMail(t, m)
	if strings.Contains(logs.String(), token) {
		t.Fatal("reset token logged")
	}

	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: "bogus", Password: "a-new-long-password"}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: token, Password: "short"}, http.StatusUnprocessableEntity)
	e.drain()
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: token, Password: "a-new-long-password"}, http.StatusNoContent)
	e.expectEvent(contracts.TopicSessionRevoked, nil)
	session.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized) // all sessions revoked
	if r := e.client().login("forgot@example.org", "a-new-long-password"); r.status != http.StatusOK {
		t.Fatal("new password rejected")
	}
	if r := e.client().login("forgot@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatal("old password accepted")
	}
	// single use
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: token, Password: "yet-another-password"}, http.StatusUnprocessableEntity)

	// expiry
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
	m, _ = e.mail.last()
	expired := tokenFromMail(t, m)
	e.clock.Advance(31 * time.Minute)
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: expired, Password: "yet-another-password"}, http.StatusUnprocessableEntity)

	// per-account throttle (3/hour)
	e.clock.Advance(2 * time.Hour)
	for i := 0; i < 4; i++ {
		c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
	}
	if _, n := e.mail.last(); n != 5 {
		t.Fatalf("throttle: %d mails", n)
	}
	if e.auditCount("password.reset", "success") != 1 || e.auditCount("password.reset_request", "denied") != 1 {
		t.Fatal("reset not audited")
	}

	// a newer reset invalidates outstanding tokens once used
	e.clock.Advance(2 * time.Hour)
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
	m, _ = e.mail.last()
	t1 := tokenFromMail(t, m)
	c.expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
	m, _ = e.mail.last()
	t2 := tokenFromMail(t, m)
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: t2, Password: "final-long-password"}, http.StatusNoContent)
	c.expect(http.MethodPost, "/password/update", ResetUpdate{Token: t1, Password: "other-long-password"}, http.StatusUnprocessableEntity)
}

// Without a Mailer the endpoint still answers 202 and warns (no token).
func TestPasswordResetWithoutMailer(t *testing.T) {
	var logs syncBuffer
	e := newEnv(t, withLog(&logs), withoutMailer())
	ta := e.tenant("A")
	u := e.user(ta, "forgot@example.org")
	e.client().expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
	out := logs.String()
	if !strings.Contains(out, "mail is not configured") || !strings.Contains(out, "level=WARN") || !strings.Contains(out, u.ID.String()) {
		t.Fatalf("missing warning: %s", out)
	}
	if strings.Contains(out, "token=") {
		t.Fatal("token logged")
	}
	// mailer failures do not change the response
	e2 := newEnv(t)
	e2.mail.err = errors.New("smtp down")
	tb := e2.tenant("B")
	e2.user(tb, "forgot@example.org")
	e2.client().expect(http.MethodPost, "/password/reset", ResetRequest{Email: "forgot@example.org"}, http.StatusAccepted)
}

// Disabled accounts and oidc.force never receive reset mails.
func TestPasswordResetRestrictions(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) {
		c.OIDC = config.OIDCConfig{Enabled: true, Force: true, Issuer: "https://idp.example.org", ClientID: "x", RedirectURL: "https://x/cb"}
	}))
	ta := e.tenant("A")
	e.user(ta, "sso@example.org")
	e.client().expect(http.MethodPost, "/password/reset", ResetRequest{Email: "sso@example.org"}, http.StatusAccepted)
	if _, n := e.mail.last(); n != 0 {
		t.Fatal("reset mail with oidc.force")
	}
	if r := e.client().login("sso@example.org", testPassword); r.status != http.StatusForbidden {
		t.Fatalf("password login with oidc.force: %d", r.status)
	}
	var info ServerInfo
	e.client().expect(http.MethodGet, "/server/info", nil, http.StatusOK).decode(t, &info)
	if !info.OIDCEnabled || !info.OIDCForce || info.Registration {
		t.Fatalf("server info: %+v", info)
	}

	e2 := newEnv(t)
	tb := e2.tenant("B")
	d := e2.user(tb, "off@example.org")
	e2.db.Exec(t, `UPDATE users SET disabled=true WHERE id=$1`, d.ID)
	e2.client().expect(http.MethodPost, "/password/reset", ResetRequest{Email: "off@example.org"}, http.StatusAccepted)
	if _, n := e2.mail.last(); n != 0 {
		t.Fatal("reset mail for disabled account")
	}
	if err := e2.s.CompletePasswordReset(context.Background(), "", "x"); err == nil {
		t.Fatal("empty token accepted")
	}
	_ = auth.RoleAdmin
}
