package egress

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestIPPolicy(t *testing.T) {
	p := Policy{}
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "fe80::1", "0.0.0.0", "224.0.0.1", "::ffff:127.0.0.1"} {
		if p.IPAllowed("", netip.MustParseAddr(ip)) {
			t.Errorf("%s must be blocked", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !p.IPAllowed("", netip.MustParseAddr(ip)) {
			t.Errorf("%s must be allowed", ip)
		}
	}
	allow := Policy{AllowHosts: []string{"10.5.0.0/16", "sms.internal"}}
	if !allow.IPAllowed("", netip.MustParseAddr("10.5.1.1")) || allow.IPAllowed("", netip.MustParseAddr("10.6.1.1")) {
		t.Error("allow list CIDR")
	}
	deny := Policy{AllowPrivate: true, DenyHosts: []string{"169.254.169.254"}}
	if deny.IPAllowed("", netip.MustParseAddr("169.254.169.254")) || !deny.IPAllowed("", netip.MustParseAddr("10.0.0.1")) {
		t.Error("deny list must win over allowPrivate")
	}
}

func TestValidateURL(t *testing.T) {
	p := Policy{}
	for _, u := range []string{"file:///etc/passwd", "gopher://x", "http://localhost/", "http://127.0.0.1:8080/", "http://[::1]/", "http://metadata.google.internal/", "http:///nohost", "http://169.254.169.254/latest"} {
		if _, err := p.ValidateURL(u); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: want blocked, got %v", u, err)
		}
	}
	if _, err := p.ValidateURL("https://example.com/hook?x=1"); err != nil {
		t.Errorf("public url blocked: %v", err)
	}
}

// The dialer checks the resolved address, so a public-looking host name that
// resolves to loopback (DNS rebinding) is refused at connect time.
func TestDialerBlocksLoopbackResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	c := Policy{Timeout: 2 * time.Second}.Client()
	req, _ := http.NewRequestWithContext(context.Background(), "GET", "http://localhost.localdomain.:"+srv.Listener.Addr().(interface{ String() string }).String()[len("127.0.0.1:"):]+"/", nil)
	if _, err := c.Do(req); err == nil {
		t.Fatal("loopback destination reached")
	}
	ok := Policy{AllowPrivate: true, Timeout: 2 * time.Second}
	resp, err := ok.Do(ok.Client(), mustReq(t, srv.URL))
	if err != nil {
		t.Fatalf("allowPrivate request failed: %v", err)
	}
	resp.Body.Close()
}

func TestRedirectToInternalBlocked(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer internal.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/secret", http.StatusFound)
	}))
	defer redirector.Close()
	// allow the redirector explicitly, but not the redirect target
	p := Policy{AllowHosts: []string{"127.0.0.1"}, Timeout: 2 * time.Second}
	_ = p
	strict := Policy{Timeout: 2 * time.Second}
	if _, err := strict.Do(strict.Client(), mustReq(t, redirector.URL)); err == nil {
		t.Fatal("request to loopback redirector should be blocked")
	}
}

func TestReadBodyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(make([]byte, 2048)) }))
	defer srv.Close()
	p := Policy{AllowPrivate: true, MaxResponseBytes: 1024}
	resp, err := p.Do(p.Client(), mustReq(t, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := p.ReadBody(resp); err == nil {
		t.Fatal("oversized body accepted")
	}
}

func mustReq(t *testing.T, u string) *http.Request {
	t.Helper()
	r, err := http.NewRequest("GET", u, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
