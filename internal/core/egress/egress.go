// Package egress builds outbound HTTP clients that enforce the SSRF policy:
// only http/https, no private/loopback/link-local/metadata destinations
// unless explicitly allowed, and the policy is checked on the resolved IP at
// dial time (defeats DNS rebinding and redirects to internal hosts).
package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Policy configures allowed destinations.
type Policy struct {
	AllowPrivate     bool
	AllowHosts       []string // exact host names or IP/CIDR always allowed
	DenyHosts        []string // exact host names or IP/CIDR always denied
	Timeout          time.Duration
	MaxResponseBytes int64
	MaxRedirects     int
}

// ErrBlocked is returned for disallowed destinations.
var ErrBlocked = errors.New("egress: destination not allowed")

var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
	"::/128", "::1/128", "64:ff9b::/96", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
)

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func matchList(list []string, host string, ip netip.Addr) bool {
	for _, item := range list {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if host != "" && (item == host || (strings.HasPrefix(item, "*.") && strings.HasSuffix(host, item[1:]))) {
			return true
		}
		if ip.IsValid() {
			if p, err := netip.ParsePrefix(item); err == nil && p.Contains(ip) {
				return true
			}
			if a, err := netip.ParseAddr(item); err == nil && a.Unmap() == ip {
				return true
			}
		}
	}
	return false
}

// IPAllowed checks one resolved address against the policy.
func (p Policy) IPAllowed(host string, ip netip.Addr) bool {
	ip = ip.Unmap()
	host = strings.ToLower(host)
	if matchList(p.DenyHosts, host, ip) {
		return false
	}
	if matchList(p.AllowHosts, host, ip) {
		return true
	}
	if p.AllowPrivate {
		return !ip.IsUnspecified() && !ip.IsMulticast()
	}
	for _, b := range blockedPrefixes {
		if b.Contains(ip) {
			return false
		}
	}
	return ip.IsGlobalUnicast()
}

// ValidateURL performs static checks (scheme, host present, no credentials
// to internal hosts) before any request is attempted.
func (p Policy) ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL", ErrBlocked)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q", ErrBlocked, u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("%w: missing host", ErrBlocked)
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".internal") || h == "metadata.google.internal" {
		if !matchList(p.AllowHosts, h, netip.Addr{}) && !p.AllowPrivate {
			return nil, fmt.Errorf("%w: host %q", ErrBlocked, h)
		}
	}
	if ip, err := netip.ParseAddr(h); err == nil && !p.IPAllowed(h, ip) {
		return nil, fmt.Errorf("%w: address %s", ErrBlocked, ip)
	}
	return u, nil
}

// Dialer returns a DialContext enforcing the policy on resolved addresses.
func (p Policy) Dialer() func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		var lastErr error = fmt.Errorf("%w: %s resolves to no allowed address", ErrBlocked, host)
		for _, ip := range ips {
			if !p.IPAllowed(host, ip) {
				continue
			}
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return c, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}

// Client returns an http.Client enforcing the policy.
func (p Policy) Client() *http.Client {
	if p.Timeout <= 0 {
		p.Timeout = 10 * time.Second
	}
	if p.MaxRedirects <= 0 {
		p.MaxRedirects = 3
	}
	tr := &http.Transport{
		Proxy:                 nil, // never route through env proxies implicitly
		DialContext:           p.Dialer(),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          50,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: p.Timeout,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   p.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= p.MaxRedirects {
				return errors.New("egress: too many redirects")
			}
			if _, err := p.ValidateURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

// ReadBody reads at most MaxResponseBytes from resp.
func (p Policy) ReadBody(resp *http.Response) ([]byte, error) {
	max := p.MaxResponseBytes
	if max <= 0 {
		max = 4 << 20
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("egress: response too large")
	}
	return b, nil
}

// Do validates the URL then performs the request.
func (p Policy) Do(c *http.Client, req *http.Request) (*http.Response, error) {
	if _, err := p.ValidateURL(req.URL.String()); err != nil {
		return nil, err
	}
	return c.Do(req)
}
