package identity

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
)

// fakeIdP is a minimal OpenID provider: discovery, JWKS, authorize (auto
// consent) and token endpoints with RSA-signed ID tokens and PKCE checks.
type fakeIdP struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey

	mu         sync.Mutex
	codes      map[string]authReq
	claims     map[string]any
	nonceOver  string // replaces the nonce in the ID token when set
	wrongKey   bool   // sign with an unknown key
	audOver    string
	lastScopes string
}

type authReq struct {
	nonce, challenge, redirect string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{t: t, key: key, codes: map[string]authReq{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/jwks", "response_types_supported": []string{"code"},
			"id_token_signing_alg_values_supported": []string{"RS256"}, "subject_types_supported": []string{"public"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		pub := key.PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" {
			http.Error(w, "bad authorize request", http.StatusBadRequest)
			return
		}
		code := randomToken(16)
		f.mu.Lock()
		f.codes[code] = authReq{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
		f.lastScopes = q.Get("scope")
		f.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code="+code+"&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		req, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		claims := map[string]any{}
		for k, v := range f.claims {
			claims[k] = v
		}
		nonceOver, wrongKey, audOver := f.nonceOver, f.wrongKey, f.audOver
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != req.challenge {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		now := time.Now()
		claims["iss"], claims["aud"], claims["iat"], claims["exp"] = f.srv.URL, "trackcore", now.Unix(), now.Add(5*time.Minute).Unix()
		claims["nonce"] = req.nonce
		if nonceOver != "" {
			claims["nonce"] = nonceOver
		}
		if audOver != "" {
			claims["aud"] = audOver
		}
		signer := f.key
		if wrongKey {
			signer, _ = rsa.GenerateKey(rand.Reader, 2048)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": randomToken(16), "token_type": "Bearer", "expires_in": 300,
			"id_token": signJWT(t, signer, claims)})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func signJWT(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	p, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (f *fakeIdP) set(claims map[string]any) {
	f.mu.Lock()
	f.claims = claims
	f.mu.Unlock()
}

func newOIDCEnv(t *testing.T, mutate func(*config.OIDCConfig)) (*env, *fakeIdP) {
	idp := newFakeIdP(t)
	var e *env
	e = newEnv(t, func(c *config.Config, d *Deps) {
		c.OIDC = config.OIDCConfig{Enabled: true, Issuer: idp.srv.URL, ClientID: "trackcore",
			ClientSecret: config.SecretRef{Value: "client-secret"}, Scopes: []string{"openid", "profile", "email"}}
		if mutate != nil {
			mutate(&c.OIDC)
		}
	})
	// redirect URL must point at the TrackCore test server (known after start)
	e.s.cfg.OIDC.RedirectURL = e.srv.URL + "/api/v1/session/oidc/callback"
	e.s.oidc.cfg.RedirectURL = e.s.cfg.OIDC.RedirectURL
	return e, idp
}

// oidcLogin drives the browser side of the flow and returns the final
// redirect location of the callback.
func (c *client) oidcLogin(t *testing.T, returnTo string) (string, resp) {
	t.Helper()
	path := "/session/oidc/login"
	if returnTo != "" {
		path += "?returnTo=" + url.QueryEscape(returnTo)
	}
	r := c.expect(http.MethodGet, path, nil, http.StatusFound)
	authURL := r.h.Get("Location")
	res, err := c.hc.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("idp authorize: %d", res.StatusCode)
	}
	cb := c.do(http.MethodGet, res.Header.Get("Location"), nil)
	if cb.status != http.StatusFound {
		t.Fatalf("callback: %d %s", cb.status, cb.body)
	}
	return cb.h.Get("Location"), cb
}

// TC-02-004: OIDC login with state/nonce/PKCE, linking by subject.
func TestOIDCLoginAutoRegisterAndLink(t *testing.T) {
	e, idp := newOIDCEnv(t, func(o *config.OIDCConfig) { o.AutoRegister = true; o.AdminGroup = "tc-admins" })
	ta := e.tenant("Only")
	e.user(ta, "existing@example.org", role(auth.RoleAdmin))
	idp.set(map[string]any{"sub": "subject-1", "email": "Sso.User@example.org", "email_verified": true, "name": "SSO User",
		"groups": []string{"staff"}})
	c := e.client()
	loc, cb := c.oidcLogin(t, "/map?device=1")
	if loc != "/map?device=1" || !strings.Contains(strings.Join(cb.h.Values("Set-Cookie"), ";"), CookieName+"=") {
		t.Fatalf("oidc redirect %q cookie %q", loc, cb.h.Values("Set-Cookie"))
	}
	if !strings.Contains(idp.lastScopes, "groups") || !strings.Contains(idp.lastScopes, "openid") {
		t.Fatalf("scopes: %q", idp.lastScopes)
	}
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.Email != "sso.user@example.org" || info.User.Role != auth.RoleOperator || info.Method != sessOIDC || info.User.TenantID != ta {
		t.Fatalf("provisioned: %+v", info.User)
	}
	id := info.User.ID
	// second login links by (issuer, subject) even if the email changed; admin group promotes
	idp.set(map[string]any{"sub": "subject-1", "email": "renamed@example.org", "name": "SSO Renamed", "groups": []string{"tc-admins"}})
	c2 := e.client()
	if loc, _ := c2.oidcLogin(t, "https://evil.example/"); loc != "/" {
		t.Fatalf("open redirect: %q", loc)
	}
	c2.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.ID != id || info.User.Role != auth.RoleAdmin || info.User.Name != "SSO Renamed" {
		t.Fatalf("relogin: %+v", info.User)
	}
	// leaving the admin group demotes the provisioned account (another admin exists)
	idp.set(map[string]any{"sub": "subject-1", "email": "renamed@example.org", "groups": []string{}})
	c3 := e.client()
	c3.oidcLogin(t, "")
	c3.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.Role != auth.RoleOperator {
		t.Fatalf("not demoted: %+v", info.User)
	}
	if e.auditCount("session.login", "success") != 3 || e.auditCount("user.register", "success") != 1 {
		t.Fatal("oidc logins not audited")
	}
}

func TestOIDCLinkByVerifiedEmailOnly(t *testing.T) {
	e, idp := newOIDCEnv(t, func(o *config.OIDCConfig) { o.LinkByEmail = true })
	ta := e.tenant("A")
	u := e.user(ta, "member@example.org")
	// unverified email: no link, no auto-register
	idp.set(map[string]any{"sub": "s-unverified", "email": "member@example.org", "email_verified": false})
	if loc, _ := e.client().oidcLogin(t, ""); loc != "/login?error=oidc_account" {
		t.Fatalf("unverified link: %q", loc)
	}
	idp.set(map[string]any{"sub": "s-verified", "email": "MEMBER@example.org", "email_verified": "true"})
	c := e.client()
	if loc, _ := c.oidcLogin(t, ""); loc != "/" {
		t.Fatalf("verified link: %q", loc)
	}
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.ID != u.ID {
		t.Fatal("linked wrong account")
	}
	if e.auditCount("oidc.link", "success") != 1 {
		t.Fatal("link not audited")
	}
	// disabled linked account is refused
	e.db.Exec(t, `UPDATE users SET disabled=true WHERE id=$1`, u.ID)
	if loc, _ := e.client().oidcLogin(t, ""); loc != "/login?error=oidc_account" {
		t.Fatalf("disabled: %q", loc)
	}
}

func TestOIDCGroupPolicyAndForce(t *testing.T) {
	e, idp := newOIDCEnv(t, func(o *config.OIDCConfig) {
		o.AutoRegister, o.AllowGroup, o.AdminGroup, o.Force = true, "trackers", "tc-admins", true
	})
	ta := e.tenant("Only")
	e.user(ta, "pw@example.org")
	idp.set(map[string]any{"sub": "nogroup", "email": "nogroup@example.org", "email_verified": true, "groups": "other"})
	if loc, _ := e.client().oidcLogin(t, ""); loc != "/login?error=oidc_forbidden" {
		t.Fatalf("allowGroup: %q", loc)
	}
	idp.set(map[string]any{"sub": "admin", "email": "boss@example.org", "groups": []string{"tc-admins"}})
	c := e.client()
	if loc, _ := c.oidcLogin(t, ""); loc != "/" { // admins pass without allowGroup (upstream semantics)
		t.Fatalf("admin group: %q", loc)
	}
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.Role != auth.RoleAdmin {
		t.Fatalf("admin role: %+v", info.User)
	}
	// oidc.force disables password login
	if r := e.client().login("pw@example.org", testPassword); r.status != http.StatusForbidden {
		t.Fatalf("password login with force: %d", r.status)
	}
}

// State, nonce, binding cookie and signature failures.
func TestOIDCStateNonceAndSignatureFailures(t *testing.T) {
	e, idp := newOIDCEnv(t, func(o *config.OIDCConfig) { o.AutoRegister = true })
	ta := e.tenant("Only")
	e.user(ta, "x@example.org")
	idp.set(map[string]any{"sub": "s1", "email": "s1@example.org", "email_verified": true})

	start := func(c *client) string { // returns the IdP redirect to our callback
		r := c.expect(http.MethodGet, "/session/oidc/login", nil, http.StatusFound)
		res, err := c.hc.Get(r.h.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get("Location")
	}
	failCode := func(r resp) string {
		loc := r.h.Get("Location")
		if r.status != http.StatusFound || !strings.HasPrefix(loc, "/login?error=") {
			t.Fatalf("expected failure redirect, got %d %q", r.status, loc)
		}
		return strings.TrimPrefix(loc, "/login?error=")
	}

	// state mismatch
	c := e.client()
	cb := start(c)
	u, _ := url.Parse(cb)
	q := u.Query()
	q.Set("state", "forged-state")
	u.RawQuery = q.Encode()
	if code := failCode(c.do(http.MethodGet, u.String(), nil)); code != "oidc_state" {
		t.Fatalf("forged state: %s", code)
	}
	// callback replayed (state single use)
	c = e.client()
	cb = start(c)
	c.expect(http.MethodGet, cb, nil, http.StatusFound)
	if code := failCode(c.do(http.MethodGet, cb, nil)); code != "oidc_state" {
		t.Fatalf("replayed state: %s", code)
	}
	// state presented by a different browser (no binding cookie)
	victim := e.client()
	cb = start(victim)
	if code := failCode(e.client().do(http.MethodGet, cb, nil)); code != "oidc_state" {
		t.Fatalf("unbound state: %s", code)
	}
	// expired state
	c = e.client()
	cb = start(c)
	e.clock.Advance(11 * time.Minute)
	if code := failCode(c.do(http.MethodGet, cb, nil)); code != "oidc_state" {
		t.Fatalf("expired state: %s", code)
	}
	// nonce mismatch
	idp.mu.Lock()
	idp.nonceOver = "attacker-nonce"
	idp.mu.Unlock()
	c = e.client()
	if code := failCode(c.do(http.MethodGet, start(c), nil)); code != "oidc_nonce" {
		t.Fatalf("nonce mismatch: %s", code)
	}
	// bad signature / wrong audience
	idp.mu.Lock()
	idp.nonceOver, idp.wrongKey = "", true
	idp.mu.Unlock()
	c = e.client()
	if code := failCode(c.do(http.MethodGet, start(c), nil)); code != "oidc_failed" {
		t.Fatalf("bad signature: %s", code)
	}
	idp.mu.Lock()
	idp.wrongKey, idp.audOver = false, "someone-else"
	idp.mu.Unlock()
	c = e.client()
	if code := failCode(c.do(http.MethodGet, start(c), nil)); code != "oidc_failed" {
		t.Fatalf("wrong audience: %s", code)
	}
	// provider error and missing parameters
	if code := failCode(e.client().do(http.MethodGet, "/session/oidc/callback?error=access_denied", nil)); code != "oidc_denied" {
		t.Fatalf("provider error: %s", code)
	}
	if code := failCode(e.client().do(http.MethodGet, "/session/oidc/callback", nil)); code != "oidc_state" {
		t.Fatalf("missing params: %s", code)
	}
	if e.auditCount("session.login", "failure") < 8 {
		t.Fatalf("oidc failures not audited: %d", e.auditCount("session.login", "failure"))
	}
	// no session was created by any failure
	if n := e.count(`SELECT count(*) FROM sessions`); n != 1 { // only the successful replay-test login
		t.Fatalf("sessions after failures: %d", n)
	}
}

func TestOIDCDisabledAndUnavailable(t *testing.T) {
	e := newEnv(t)
	e.client().expect(http.MethodGet, "/session/oidc/login", nil, http.StatusNotFound)
	if loc := e.client().do(http.MethodGet, "/session/oidc/callback?state=a&code=b", nil).h.Get("Location"); loc != "/login?error=oidc_disabled" {
		t.Fatalf("disabled callback: %q", loc)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	e2 := newEnv(t, withConfig(func(c *config.Config) {
		c.OIDC = config.OIDCConfig{Enabled: true, Issuer: deadURL, ClientID: "x", RedirectURL: "http://127.0.0.1/cb"}
	}))
	e2.client().expect(http.MethodGet, "/session/oidc/login", nil, http.StatusServiceUnavailable)
}

// oidc.groupsClaim selects the claim carrying group names.
func TestOIDCCustomGroupsClaim(t *testing.T) {
	e, idp := newOIDCEnv(t, func(o *config.OIDCConfig) {
		o.AutoRegister, o.AdminGroup, o.GroupsClaim = true, "tc-admins", "roles"
	})
	ta := e.tenant("Only")
	e.user(ta, "x@example.org")
	// the default "groups" claim is ignored when another claim is configured
	idp.set(map[string]any{"sub": "s1", "email": "s1@example.org", "groups": []string{"tc-admins"}, "roles": []string{"staff"}})
	c := e.client()
	c.oidcLogin(t, "")
	var info SessionInfo
	c.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.Role != auth.RoleOperator {
		t.Fatalf("groups claim used instead of roles: %+v", info.User)
	}
	if !strings.Contains(idp.lastScopes, "roles") {
		t.Fatalf("scopes: %q", idp.lastScopes)
	}
	idp.set(map[string]any{"sub": "s1", "email": "s1@example.org", "roles": []string{"tc-admins"}})
	c2 := e.client()
	c2.oidcLogin(t, "")
	c2.expect(http.MethodGet, "/session", nil, http.StatusOK).decode(t, &info)
	if info.User.Role != auth.RoleAdmin {
		t.Fatalf("roles claim not honoured: %+v", info.User)
	}
}
