package identity

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
)

// TC-02-002: login, logout, session cookie attributes and rotation.
func TestLoginLogoutAndSessionRotation(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	u := e.user(ta, "op@example.org")
	c := e.client()

	r := c.login("OP@example.org ", testPassword) // email is case-insensitive and trimmed
	if r.status != http.StatusOK {
		t.Fatalf("login: %d %s", r.status, r.body)
	}
	var info SessionInfo
	r.decode(t, &info)
	if info.CSRFToken == "" || info.User == nil || info.User.ID != u.ID || info.Method != sessPassword || info.ExpiresAt == nil {
		t.Fatalf("login response: %s", r.body)
	}
	if strings.Contains(string(r.body), "password") && strings.Contains(string(r.body), "argon2") {
		t.Fatal("password hash leaked in response")
	}
	sc := r.h.Get("Set-Cookie")
	for _, want := range []string{CookieName + "=", "Path=/", "HttpOnly", "SameSite=Lax"} {
		if !strings.Contains(sc, want) {
			t.Fatalf("cookie %q missing %q", sc, want)
		}
	}
	if strings.Contains(sc, "Secure") {
		t.Fatalf("secure cookie with secureCookies=false: %q", sc)
	}
	first := c.sessionCookie()

	var cur SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &cur)
	if cur.CSRFToken != info.CSRFToken || cur.User.Email != "op@example.org" {
		t.Fatalf("GET /session: %+v", cur)
	}

	// rotation: logging in again replaces (and revokes) the previous session
	e.drain()
	if r := c.login("op@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("re-login: %d", r.status)
	}
	second := c.sessionCookie()
	if second == "" || second == first {
		t.Fatal("session token not rotated on login")
	}
	e.expectEvent(contracts.TopicSessionRevoked, nil)
	stale := e.client()
	stale.hc.Jar.SetCookies(mustURL(e.srv.URL+"/"), []*http.Cookie{{Name: CookieName, Value: first, Path: "/"}})
	stale.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)

	// logout requires CSRF
	csrf := c.csrf
	c.csrf = ""
	if r := c.expect(http.MethodDelete, "/session", nil, http.StatusForbidden); r.code() != "csrf_failed" {
		t.Fatalf("logout without csrf: %s", r.body)
	}
	c.csrf = csrf
	r = c.expect(http.MethodDelete, "/session", nil, http.StatusNoContent)
	if !strings.Contains(r.h.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout did not clear cookie: %q", r.h.Get("Set-Cookie"))
	}
	e.expectEvent(contracts.TopicSessionRevoked, func(ev eventbus.Envelope) bool {
		var p contracts.SessionRevoked
		_ = ev.Decode(&p)
		return p.UserID == u.ID && p.SessionID != ""
	})
	reuse := e.client()
	reuse.hc.Jar.SetCookies(mustURL(e.srv.URL+"/"), []*http.Cookie{{Name: CookieName, Value: second, Path: "/"}})
	reuse.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if e.auditCount("session.login", "success") != 2 || e.auditCount("session.logout", "success") != 1 {
		t.Fatal("login/logout not audited")
	}
}

// TC-02-006: generic error messages; identical responses for unknown and wrong.
func TestLoginGenericErrors(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	e.user(ta, "known@example.org")
	c := e.client()
	wrong := c.expect(http.MethodPost, "/session", LoginInput{Email: "known@example.org", Password: "wrong-password"}, http.StatusUnauthorized)
	unknown := c.expect(http.MethodPost, "/session", LoginInput{Email: "nobody@example.org", Password: "wrong-password"}, http.StatusUnauthorized)
	if wrong.code() != "invalid_credentials" || unknown.code() != wrong.code() {
		t.Fatalf("codes differ: %s / %s", wrong.body, unknown.body)
	}
	strip := func(b []byte) string { return string(b[:bytes.Index(b, []byte(`"requestId"`))]) }
	if strip(wrong.body) != strip(unknown.body) {
		t.Fatalf("bodies differ: %s / %s", wrong.body, unknown.body)
	}
	c.expect(http.MethodPost, "/session", LoginInput{Email: "", Password: ""}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/session", `{"email":"a@b.c","password":"x","extra":1}`, http.StatusUnprocessableEntity)
	c.expect(http.MethodPost, "/session", `not json`, http.StatusBadRequest)
	if e.auditCount("session.login", "failure") != 2 {
		t.Fatal("failed logins not audited")
	}
}

func TestSecureCookieAttribute(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) { c.Security.SecureCookies = true; c.Security.CookieDomain = "" }))
	ta := e.tenant("A")
	e.user(ta, "op@example.org")
	r := e.client().do(http.MethodPost, "/session", LoginInput{Email: "op@example.org", Password: testPassword})
	if r.status != http.StatusOK || !strings.Contains(r.h.Get("Set-Cookie"), "Secure") {
		t.Fatalf("secure cookie: %d %q", r.status, r.h.Get("Set-Cookie"))
	}
}

// TC-02-006: CSRF for cookie sessions on unsafe methods; tokens exempt.
func TestCSRFProtection(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	u := e.user(ta, "op@example.org")
	c := e.loggedIn("op@example.org")
	csrf := c.csrf

	c.expect(http.MethodGet, "/probe", nil, http.StatusOK)
	c.csrf = ""
	if r := c.expect(http.MethodPost, "/probe", nil, http.StatusForbidden); r.code() != "csrf_failed" {
		t.Fatalf("no csrf: %s", r.body)
	}
	c.csrf = csrf + "x"
	c.expect(http.MethodPost, "/probe", nil, http.StatusForbidden)
	c.csrf = csrf
	c.expect(http.MethodPost, "/probe", nil, http.StatusOK)
	if e.auditCount("session.request_denied", "denied") != 2 {
		t.Fatal("csrf rejections not audited")
	}

	// Optional never rejects but drops the principal without a valid CSRF token
	c.csrf = ""
	var anon map[string]any
	c.expect(http.MethodPost, "/optional", nil, http.StatusOK).decode(t, &anon)
	if anon["anonymous"] != true {
		t.Fatalf("optional attached principal without csrf: %v", anon)
	}
	c.csrf = csrf
	var p auth.Principal
	c.expect(http.MethodPost, "/optional", nil, http.StatusOK).decode(t, &p)
	if p.UserID != u.ID {
		t.Fatalf("optional principal: %+v", p)
	}

	// Bearer API tokens are exempt from CSRF
	var tok CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "ci"}, http.StatusCreated).decode(t, &tok)
	b := e.client()
	b.bearer = tok.Token
	b.expect(http.MethodPost, "/probe", nil, http.StatusOK)

	// cross-origin WebSocket handshake with a session cookie is rejected
	c.header.Set("Upgrade", "websocket")
	c.header.Set("Connection", "Upgrade")
	c.header.Set("Origin", "https://evil.example")
	c.expect(http.MethodGet, "/probe", nil, http.StatusForbidden)
	c.header.Set("Origin", e.srv.URL)
	c.expect(http.MethodGet, "/probe", nil, http.StatusOK)

	// unauthenticated
	e.client().expect(http.MethodGet, "/probe", nil, http.StatusUnauthorized)
	bad := e.client()
	bad.header.Set("Authorization", "Basic Zm9vOmJhcg==")
	bad.expect(http.MethodGet, "/probe", nil, http.StatusUnauthorized)
}

// TC-02-002: idle and absolute expiry.
func TestSessionIdleAndAbsoluteExpiry(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) {
		c.Security.SessionIdle = config.Duration{Duration: time.Hour}
		c.Security.SessionTTL = config.Duration{Duration: 3 * time.Hour}
	}))
	ta := e.tenant("A")
	e.user(ta, "op@example.org")

	idle := e.loggedIn("op@example.org")
	e.clock.Advance(61 * time.Minute)
	idle.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)

	abs := e.loggedIn("op@example.org")
	for i := 0; i < 3; i++ {
		e.clock.Advance(50 * time.Minute) // activity keeps the idle timer alive
		abs.expect(http.MethodGet, "/session", nil, http.StatusOK)
	}
	e.clock.Advance(40 * time.Minute) // 190 min > absolute TTL
	abs.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)

	// cleanup job removes expired rows
	if err := e.s.Cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM sessions`).Scan(&n)
	})
	if n != 0 {
		t.Fatalf("expired sessions not cleaned: %d", n)
	}
}

// TC-02-009: disabled/expired users and suspended tenants are rejected.
func TestDisabledExpiredAndSuspendedRejected(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	e.user(ta, "op@example.org")
	op := e.loggedIn("op@example.org")
	opID := mustUserID(t, op)

	// expiration in the past ends the session and blocks login
	past := e.clock.Now().Add(-time.Minute)
	if _, err := e.s.UpdateUser(ctxFor(admin), opID, UserInput{ExpirationTime: Some(past)}); err != nil {
		t.Fatal(err)
	}
	op.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if r := e.client().login("op@example.org", testPassword); r.status != http.StatusUnauthorized || r.code() != "invalid_credentials" {
		t.Fatalf("expired login: %d %s", r.status, r.body)
	}
	if _, err := e.s.UpdateUser(ctxFor(admin), opID, UserInput{ExpirationTime: Optional[time.Time]{Set: true}}); err != nil {
		t.Fatal(err)
	}
	op = e.loggedIn("op@example.org")

	// disabled
	if _, err := e.s.UpdateUser(ctxFor(admin), opID, UserInput{Disabled: Some(true)}); err != nil {
		t.Fatal(err)
	}
	op.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if r := e.client().login("op@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatalf("disabled login: %d", r.status)
	}
	if e.auditCount("session.login", "denied") < 2 {
		t.Fatal("denied logins not audited")
	}

	// suspended tenant
	adminC := e.loggedIn("admin@example.org")
	e.db.Exec(t, `UPDATE tenants SET status='suspended' WHERE id=$1`, ta)
	adminC.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if r := e.client().login("admin@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatalf("suspended tenant login: %d", r.status)
	}
}

func mustUserID(t *testing.T, c *client) uuid.UUID {
	t.Helper()
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	return info.User.ID
}

// TC-02-006: DB-backed lockout per account (also unknown) and per IP.
func TestBruteForceLockout(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) {
		c.Security.LoginMaxAttempts = 3
		c.Security.LoginLockout = config.Duration{Duration: 10 * time.Minute}
	}))
	ta := e.tenant("A")
	e.user(ta, "victim@example.org")
	e.user(ta, "other@example.org")
	attacker := e.client()
	attacker.header.Set("X-Forwarded-For", "203.0.113.7")
	for i := 0; i < 3; i++ {
		attacker.expect(http.MethodPost, "/session", LoginInput{Email: "victim@example.org", Password: "guess-" + string(rune('a'+i))}, http.StatusUnauthorized)
	}
	// even the correct password is refused while locked, from any IP
	legit := e.client()
	legit.header.Set("X-Forwarded-For", "198.51.100.20")
	r := legit.login("victim@example.org", testPassword)
	if r.status != http.StatusTooManyRequests || r.h.Get("Retry-After") == "" {
		t.Fatalf("locked account: %d %s", r.status, r.body)
	}
	if e.auditCount("session.login", "denied") != 1 {
		t.Fatal("lockout not audited")
	}
	// unknown accounts lock the same way (no enumeration)
	for i := 0; i < 3; i++ {
		legit.expect(http.MethodPost, "/session", LoginInput{Email: "ghost@example.org", Password: "x-password"}, http.StatusUnauthorized)
	}
	legit.expect(http.MethodPost, "/session", LoginInput{Email: "ghost@example.org", Password: "x-password"}, http.StatusTooManyRequests)

	// lock expires
	e.clock.Advance(11 * time.Minute)
	if r := legit.login("victim@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("after lockout: %d %s", r.status, r.body)
	}

	// per-IP lock: 3x max failures across many accounts from one address
	spray := e.client()
	spray.header.Set("X-Forwarded-For", "192.0.2.50")
	for i := 0; i < 9; i++ {
		spray.expect(http.MethodPost, "/session", LoginInput{Email: "user" + string(rune('a'+i)) + "@example.org", Password: "nope-nope"}, http.StatusUnauthorized)
	}
	if r := spray.login("other@example.org", testPassword); r.status != http.StatusTooManyRequests {
		t.Fatalf("ip lock: %d", r.status)
	}
	clean := e.client()
	clean.header.Set("X-Forwarded-For", "192.0.2.51")
	if r := clean.login("other@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("other ip must not be locked: %d", r.status)
	}
}

// Public endpoints are rate limited per IP with httpx.KeyedLimiter.
func TestPublicEndpointsRateLimited(t *testing.T) {
	e := newEnv(t)
	e.s.limStrict = httpx.NewKeyedLimiter(0.0001, 2, 100, time.Minute)
	h := e.router()
	codes := []int{}
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/password/reset", strings.NewReader(`{"email":"a@example.org"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
	}
	if codes[0] != http.StatusAccepted || codes[1] != http.StatusAccepted || codes[2] != http.StatusTooManyRequests {
		t.Fatalf("rate limit codes: %v", codes)
	}
}

// TC-02-003: legacy upstream hashes are transparently upgraded on login.
func TestLegacyHashUpgradedOnLogin(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	u := e.user(ta, "legacy@example.org")
	hashed, salt, err := LegacyHash("migrated-password", 1000)
	if err != nil {
		t.Fatal(err)
	}
	e.db.Exec(t, `UPDATE users SET password_hash=$1, password_salt=$2 WHERE id=$3`, hashed, salt, u.ID)
	if r := e.client().login("legacy@example.org", "migrated-password"); r.status != http.StatusOK {
		t.Fatalf("legacy login: %d %s", r.status, r.body)
	}
	var stored string
	var storedSalt *string
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT password_hash, password_salt FROM users WHERE id=$1`, u.ID).Scan(&stored, &storedSalt)
	})
	if !strings.HasPrefix(stored, "$argon2id$") || storedSalt != nil {
		t.Fatalf("not rehashed: %q %v", stored, storedSalt)
	}
	if r := e.client().login("legacy@example.org", "migrated-password"); r.status != http.StatusOK {
		t.Fatalf("login after rehash: %d", r.status)
	}
	if r := e.client().login("legacy@example.org", "wrong-password"); r.status != http.StatusUnauthorized {
		t.Fatalf("wrong after rehash: %d", r.status)
	}
}

// TOTP enrolment, login with code, replay protection, disable.
func TestTOTPEnrolmentAndLogin(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	u := e.user(ta, "mfa@example.org")
	c := e.loggedIn("mfa@example.org")
	c.expect(http.MethodPut, "/account/totp", TOTPCode{Code: "123456"}, http.StatusConflict) // nothing pending

	var setup TOTPSetup
	c.expect(http.MethodPost, "/account/totp", nil, http.StatusOK).decode(t, &setup)
	if setup.Secret == "" || !strings.HasPrefix(setup.URL, "otpauth://totp/") {
		t.Fatalf("setup: %+v", setup)
	}
	c.expect(http.MethodPut, "/account/totp", TOTPCode{Code: "000000"}, http.StatusUnprocessableEntity)
	code, _ := totp.GenerateCode(setup.Secret, e.clock.Now())
	before := c.sessionCookie()
	var info SessionInfo
	c.expect(http.MethodPut, "/account/totp", TOTPCode{Code: code}, http.StatusOK).decode(t, &info)
	if c.sessionCookie() == before || !info.User.TOTPEnabled {
		t.Fatal("session not rotated / totp not enabled")
	}
	c.csrf = info.CSRFToken
	c.expect(http.MethodGet, "/account", nil, http.StatusOK)
	c.expect(http.MethodPost, "/account/totp", nil, http.StatusConflict)

	// login requires the code
	n := e.client()
	if r := n.login("mfa@example.org", testPassword); r.status != http.StatusUnauthorized || r.code() != "totp_required" {
		t.Fatalf("missing code: %d %s", r.status, r.body)
	}
	if r := n.do(http.MethodPost, "/session", LoginInput{Email: "mfa@example.org", Password: testPassword, TOTP: "999999"}); r.status != http.StatusUnauthorized || r.code() != "invalid_credentials" {
		t.Fatalf("wrong code: %d %s", r.status, r.body)
	}
	// the enrolment code was consumed: same step is a replay
	if r := n.do(http.MethodPost, "/session", LoginInput{Email: "mfa@example.org", Password: testPassword, TOTP: code}); r.status != http.StatusUnauthorized {
		t.Fatalf("replayed code accepted: %d", r.status)
	}
	e.clock.Advance(30 * time.Second)
	code2, _ := totp.GenerateCode(setup.Secret, e.clock.Now())
	if r := n.do(http.MethodPost, "/session", LoginInput{Email: "mfa@example.org", Password: testPassword, TOTP: code2}); r.status != http.StatusOK {
		t.Fatalf("valid code: %d %s", r.status, r.body)
	}
	if r := n.do(http.MethodPost, "/session", LoginInput{Email: "mfa@example.org", Password: testPassword, TOTP: code2}); r.status != http.StatusUnauthorized {
		t.Fatalf("code reuse accepted: %d", r.status)
	}

	// disable requires a fresh valid code
	c.expect(http.MethodDelete, "/account/totp", TOTPCode{Code: "000000"}, http.StatusUnprocessableEntity)
	e.clock.Advance(30 * time.Second)
	code3, _ := totp.GenerateCode(setup.Secret, e.clock.Now())
	c.expect(http.MethodDelete, "/account/totp", TOTPCode{Code: code3}, http.StatusNoContent)
	if r := e.client().login("mfa@example.org", testPassword); r.status != http.StatusOK {
		t.Fatalf("login after disable: %d", r.status)
	}
	for _, a := range []string{"totp.generate", "totp.enable", "totp.disable"} {
		if e.auditCount(a, "success") != 1 {
			t.Fatalf("%s not audited", a)
		}
	}
	// API tokens cannot manage TOTP
	var tok CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "t"}, http.StatusCreated).decode(t, &tok)
	b := e.client()
	b.bearer = tok.Token
	b.expect(http.MethodPost, "/account/totp", nil, http.StatusForbidden)
	_ = u
}

// security.totpEnforce: sessions without TOTP are restricted to enrolment.
func TestTOTPEnforcedRestrictsSession(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) { c.Security.TOTPEnforce = true }))
	ta := e.tenant("A")
	e.user(ta, "new@example.org")
	c := e.client()
	r := c.login("new@example.org", testPassword)
	var info SessionInfo
	r.decode(t, &info)
	if r.status != http.StatusOK || !info.TOTPSetupRequired {
		t.Fatalf("restricted login: %d %s", r.status, r.body)
	}
	if r := c.expect(http.MethodGet, "/account", nil, http.StatusForbidden); r.code() != "totp_setup_required" {
		t.Fatalf("restricted access: %s", r.body)
	}
	c.expect(http.MethodGet, "/session", nil, http.StatusOK)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: c.sessionCookie()})
	if _, err := e.s.Authenticate(req); !errors.Is(err, errTOTPSetupRequired) {
		t.Fatalf("Authenticate restricted: %v", err)
	}
	var setup TOTPSetup
	c.expect(http.MethodPost, "/account/totp", nil, http.StatusOK).decode(t, &setup)
	code, _ := totp.GenerateCode(setup.Secret, e.clock.Now())
	info = SessionInfo{}
	c.expect(http.MethodPut, "/account/totp", TOTPCode{Code: code}, http.StatusOK).decode(t, &info)
	c.csrf = info.CSRFToken
	if info.TOTPSetupRequired {
		t.Fatal("restriction not lifted")
	}
	c.expect(http.MethodGet, "/account", nil, http.StatusOK)
	e.clock.Advance(30 * time.Second)
	code, _ = totp.GenerateCode(setup.Secret, e.clock.Now())
	c.expect(http.MethodDelete, "/account/totp", TOTPCode{Code: code}, http.StatusForbidden)
}

// TC-02-005: API token issuance, expiry bound, revocation, last use.
func TestAPITokens(t *testing.T) {
	e := newEnv(t, withConfig(func(c *config.Config) { c.Security.TokenMaxTTL = config.Duration{Duration: 30 * 24 * time.Hour} }))
	ta, tb := e.tenant("A"), e.tenant("B")
	e.user(ta, "owner@example.org")
	e.user(ta, "peer@example.org")
	e.user(tb, "foreign@example.org")
	c := e.loggedIn("owner@example.org")

	now := e.clock.Now()
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: ""}, http.StatusUnprocessableEntity)
	tooLong := now.Add(31 * 24 * time.Hour)
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "x", ExpiresAt: &tooLong}, http.StatusUnprocessableEntity)
	past := now.Add(-time.Hour)
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "x", ExpiresAt: &past}, http.StatusUnprocessableEntity)

	exp := now.Add(48 * time.Hour)
	var tok CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "integration", ExpiresAt: &exp}, http.StatusCreated).decode(t, &tok)
	if !strings.HasPrefix(tok.Token, APITokenPrefix) || !strings.HasPrefix(tok.Token, tok.Prefix) || !tok.ExpiresAt.Equal(exp) {
		t.Fatalf("token: %+v", tok)
	}
	var def CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "default"}, http.StatusCreated).decode(t, &def)
	if !def.ExpiresAt.Equal(now.Add(30 * 24 * time.Hour)) {
		t.Fatalf("default expiry: %v", def.ExpiresAt)
	}
	list := c.expect(http.MethodGet, "/tokens", nil, http.StatusOK)
	if strings.Contains(string(list.body), tok.Token) || !strings.Contains(string(list.body), tok.Prefix) {
		t.Fatal("token list leaks secret or misses prefix")
	}
	var stored []byte
	_ = e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT token_hash FROM api_tokens WHERE id=$1`, tok.ID).Scan(&stored)
	})
	if !bytes.Equal(stored, hashToken(tok.Token)) {
		t.Fatal("token not stored as SHA-256 hash")
	}

	b := e.client()
	b.bearer = tok.Token
	var info SessionInfo
	b.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.Method != string(auth.MethodToken) || info.CSRFToken != "" {
		t.Fatalf("bearer session: %+v", info)
	}
	b.expect(http.MethodPost, "/tokens", TokenInput{Name: "minted"}, http.StatusForbidden) // tokens cannot mint tokens
	var listed struct{ Items []APIToken }
	c.expect(http.MethodGet, "/tokens", nil, http.StatusOK).decode(t, &listed)
	for _, k := range listed.Items {
		if k.ID == tok.ID && k.LastUsedAt == nil {
			t.Fatal("last_used_at not recorded")
		}
	}

	// ?token= only for WebSocket upgrades
	q := e.client()
	q.expect(http.MethodGet, "/probe?token="+tok.Token, nil, http.StatusUnauthorized)
	q.header.Set("Upgrade", "websocket")
	q.header.Set("Connection", "keep-alive, Upgrade")
	q.expect(http.MethodGet, "/probe?token="+tok.Token, nil, http.StatusOK)

	// other users (same tenant / other tenant) cannot revoke it
	e.loggedIn("peer@example.org").expect(http.MethodDelete, "/tokens/"+tok.ID.String(), nil, http.StatusNotFound)
	e.loggedIn("foreign@example.org").expect(http.MethodDelete, "/tokens/"+tok.ID.String(), nil, http.StatusNotFound)
	b.expect(http.MethodGet, "/session", nil, http.StatusOK)

	e.drain()
	c.expect(http.MethodDelete, "/tokens/"+tok.ID.String(), nil, http.StatusNoContent)
	e.expectEvent(contracts.TopicSessionRevoked, func(ev eventbus.Envelope) bool {
		var p contracts.SessionRevoked
		_ = ev.Decode(&p)
		return p.TokenID != nil && *p.TokenID == tok.ID && p.SessionID == ""
	})
	b.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	c.expect(http.MethodDelete, "/tokens/"+tok.ID.String(), nil, http.StatusNotFound)

	// expiry
	d := e.client()
	d.bearer = def.Token
	d.expect(http.MethodGet, "/session", nil, http.StatusOK)
	e.clock.Advance(31 * 24 * time.Hour)
	d.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	if e.auditCount("token.create", "success") != 2 || e.auditCount("token.revoke", "success") != 1 {
		t.Fatal("token events not audited")
	}
}

// Upstream GET /api/session?token= exchange.
func TestLoginTokenCreatesSession(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	e.user(ta, "owner@example.org")
	c := e.loggedIn("owner@example.org")
	var tok CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "x"}, http.StatusCreated).decode(t, &tok)

	rec := httptest.NewRecorder()
	p, err := e.s.LoginToken(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil), tok.Token)
	if err != nil || p.Method != auth.MethodSession || p.SessionID == "" {
		t.Fatalf("LoginToken: %+v %v", p, err)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), CookieName) {
		t.Fatal("no session cookie")
	}
	if _, err := e.s.LoginToken(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), "tct_bogus"); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("bogus token: %v", err)
	}
	// Login (interface method) sets the cookie too
	rec = httptest.NewRecorder()
	if p, err := e.s.Login(rec, httptest.NewRequest(http.MethodPost, "/", nil), "owner@example.org", testPassword, ""); err != nil || p.Email != "owner@example.org" {
		t.Fatalf("Login: %v", err)
	}
	if csrf, err := e.s.CSRFToken(context.Background(), p); err != nil || csrf == "" {
		t.Fatalf("CSRFToken: %q %v", csrf, err)
	}
}

// TC-02-012: Revalidate reflects current flags and ends revoked access.
func TestRevalidateForLongLivedConnections(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	admin := e.user(ta, "admin@example.org", role(auth.RoleAdmin))
	op := e.user(ta, "op@example.org")
	c := e.loggedIn("op@example.org")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: c.sessionCookie()})
	p, err := e.s.Authenticate(req)
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := e.s.Revalidate(context.Background(), p); err != nil || fresh.Readonly {
		t.Fatalf("revalidate: %+v %v", fresh, err)
	}

	e.drain()
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Readonly: Some(true)}); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicUserChanged, func(ev eventbus.Envelope) bool {
		var x contracts.UserChanged
		_ = ev.Decode(&x)
		return x.UserID == op.ID && x.Op == "update" && ev.Tenant() == ta
	})
	fresh, err := e.s.Revalidate(context.Background(), p)
	if err != nil || !fresh.Readonly || fresh.SessionID != p.SessionID {
		t.Fatalf("flags not refreshed: %+v %v", fresh, err)
	}

	// role change revokes sessions
	e.drain()
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Role: Some(auth.RoleViewer)}); err != nil {
		t.Fatal(err)
	}
	e.expectEvent(contracts.TopicSessionRevoked, func(ev eventbus.Envelope) bool {
		var x contracts.SessionRevoked
		_ = ev.Decode(&x)
		return x.UserID == op.ID && x.SessionID == ""
	})
	if _, err := e.s.Revalidate(context.Background(), p); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("revoked session revalidated: %v", err)
	}

	// token principal: disabled user / revoked token
	c = e.loggedIn("op@example.org")
	var tok CreatedToken
	c.expect(http.MethodPost, "/tokens", TokenInput{Name: "ws"}, http.StatusCreated).decode(t, &tok)
	treq := httptest.NewRequest(http.MethodGet, "/", nil)
	treq.Header.Set("Authorization", "Bearer "+tok.Token)
	tp, err := e.s.Authenticate(treq)
	if err != nil || tp.Method != auth.MethodToken || tp.Role != auth.RoleViewer {
		t.Fatalf("token principal: %+v %v", tp, err)
	}
	if _, err := e.s.Revalidate(context.Background(), tp); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Disabled: Some(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Revalidate(context.Background(), tp); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("disabled user revalidated: %v", err)
	}
	if _, err := e.s.UpdateUser(ctxFor(admin), op.ID, UserInput{Disabled: Some(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Revalidate(context.Background(), tp); err != nil {
		t.Fatalf("re-enabled: %v", err)
	}
	e.db.Exec(t, `DELETE FROM api_tokens WHERE id=$1`, tok.ID)
	if _, err := e.s.Revalidate(context.Background(), tp); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("revoked token revalidated: %v", err)
	}
	// suspended tenant and deleted user
	ap := admin.Principal(auth.MethodSession)
	ap.SessionID = uuid.NewString()
	if _, err := e.s.Revalidate(context.Background(), ap); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("unknown session revalidated: %v", err)
	}
	if _, err := e.s.Revalidate(context.Background(), nil); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("nil principal: %v", err)
	}
	sys := auth.System(ta)
	if got, err := e.s.Revalidate(context.Background(), sys); err != nil || got != sys {
		t.Fatalf("system principal: %v", err)
	}
}

// Password change: current password required, sessions rotated/revoked.
func TestPasswordChange(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	e.user(ta, "op@example.org")
	c := e.loggedIn("op@example.org")
	other := e.loggedIn("op@example.org")

	c.expect(http.MethodPut, "/account/password", PasswordChange{CurrentPassword: "wrong-password", NewPassword: "another-long-pass"}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPut, "/account/password", PasswordChange{CurrentPassword: testPassword, NewPassword: "short"}, http.StatusUnprocessableEntity)
	before := c.sessionCookie()
	var info SessionInfo
	c.expect(http.MethodPut, "/account/password", PasswordChange{CurrentPassword: testPassword, NewPassword: "another-long-pass"}, http.StatusOK).decode(t, &info)
	if c.sessionCookie() == before {
		t.Fatal("session not rotated")
	}
	c.csrf = info.CSRFToken
	c.expect(http.MethodGet, "/account", nil, http.StatusOK)
	other.expect(http.MethodGet, "/account", nil, http.StatusUnauthorized)
	if r := e.client().login("op@example.org", testPassword); r.status != http.StatusUnauthorized {
		t.Fatal("old password still valid")
	}
	if r := e.client().login("op@example.org", "another-long-pass"); r.status != http.StatusOK {
		t.Fatal("new password rejected")
	}
	if e.auditCount("password.change", "success") != 1 || e.auditCount("password.change", "failure") != 1 {
		t.Fatal("password change not audited")
	}
}

// Session list and revoke (own sessions only).
func TestSessionsListAndRevoke(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	e.user(ta, "op@example.org")
	e.user(ta, "peer@example.org")
	a := e.loggedIn("op@example.org")
	b := e.loggedIn("op@example.org")
	var list struct{ Items []Session }
	a.expect(http.MethodGet, "/sessions", nil, http.StatusOK).decode(t, &list)
	if len(list.Items) != 2 {
		t.Fatalf("sessions: %d", len(list.Items))
	}
	var otherID uuid.UUID
	current := 0
	for _, s := range list.Items {
		if s.Current {
			current++
		} else {
			otherID = s.ID
		}
	}
	if current != 1 || otherID == uuid.Nil {
		t.Fatalf("current marker: %+v", list.Items)
	}
	e.loggedIn("peer@example.org").expect(http.MethodDelete, "/sessions/"+otherID.String(), nil, http.StatusNotFound)
	b.expect(http.MethodGet, "/session", nil, http.StatusOK)
	a.expect(http.MethodDelete, "/sessions/"+otherID.String(), nil, http.StatusNoContent)
	b.expect(http.MethodGet, "/session", nil, http.StatusUnauthorized)
	a.expect(http.MethodDelete, "/sessions/"+uuid.NewString(), nil, http.StatusNotFound)
	a.expect(http.MethodDelete, "/sessions/not-a-uuid", nil, http.StatusNotFound)
}

// Account profile and preferences.
func TestAccountUpdate(t *testing.T) {
	e := newEnv(t)
	ta := e.tenant("A")
	u := e.user(ta, "op@example.org")
	e.db.Exec(t, `UPDATE users SET readonly=true WHERE id=$1`, u.ID)
	c := e.loggedIn("op@example.org")
	c.expect(http.MethodPut, "/account", map[string]any{"preferences": map[string]any{"language": "fr"}}, http.StatusUnprocessableEntity)
	c.expect(http.MethodPut, "/account", map[string]any{"role": "admin"}, http.StatusUnprocessableEntity)
	var got User
	c.expect(http.MethodPut, "/account", map[string]any{"name": "Operator One", "phone": "+620000",
		"preferences": map[string]any{"language": "id", "timezone": "Asia/Jakarta", "speedUnit": "kmh", "theme": "dark"}}, http.StatusOK).decode(t, &got)
	if got.Name != "Operator One" || got.Preferences.Language != "id" || got.Role != auth.RoleOperator {
		t.Fatalf("account update: %+v", got)
	}
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: c.sessionCookie()})
	p, err := e.s.Authenticate(req)
	if err != nil || p.Language != "id" || p.Timezone != "Asia/Jakarta" || !p.Readonly {
		t.Fatalf("principal preferences: %+v %v", p, err)
	}
	if e.auditCount("account.update", "success") != 1 {
		t.Fatal("account update not audited")
	}
	e.client().expect(http.MethodGet, "/account", nil, http.StatusUnauthorized)
}
