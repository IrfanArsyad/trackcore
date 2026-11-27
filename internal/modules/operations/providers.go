package operations

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/webassets"
)

// Side tells where an external dependency is contacted from.
type Side string

const (
	// ServerSide providers are contacted by the TrackCore process.
	ServerSide Side = "server"
	// BrowserSide providers are fetched by the user's browser (map tiles).
	BrowserSide Side = "browser"
	// Dynamic providers have tenant- or user-supplied endpoints (webhooks,
	// forwarders, push services) and are not probed.
	Dynamic Side = "dynamic"
)

// Provider is one external dependency. It never carries credentials.
type Provider struct {
	Name     string `json:"name"`
	Side     Side   `json:"side"`
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint,omitempty"` // host:port probed (server side only)
	Purpose  string `json:"purpose"`
	// Degradation documents what happens while the provider is unavailable
	// (TC-30-008): core tracking never depends on any external provider.
	Degradation string `json:"degradation"`
	// Offline documents how to run without it.
	Offline string `json:"offline"`
}

// ProviderStatus is the last probe result.
type ProviderStatus struct {
	Provider
	Up        *bool      `json:"up,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	LatencyMs int64      `json:"latencyMs,omitempty"`
	Error     string     `json:"error,omitempty"`
}

func endpointOf(raw string, defaultPorts map[string]int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		p, ok := defaultPorts[strings.ToLower(u.Scheme)]
		if !ok {
			return ""
		}
		port = strconv.Itoa(p)
	}
	return net.JoinHostPort(u.Hostname(), port)
}

var webPorts = map[string]int{"http": 80, "https": 443}

func hostPort(host string, port int) string {
	if strings.TrimSpace(host) == "" || port <= 0 {
		return ""
	}
	return net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port))
}

// Inventory lists every external provider TrackCore can use and whether
// the configuration enables it. Order is stable (by name).
func Inventory(c config.Config) []Provider {
	n := c.Notifications
	ps := []Provider{
		{Name: "geocoder", Side: ServerSide, Enabled: c.Geocoder.Enabled, Endpoint: endpointOf(c.Geocoder.URL, webPorts),
			Purpose:     "reverse geocoding of positions and on-request address lookups (" + c.Geocoder.Provider + ")",
			Degradation: "positions are stored without address; lookups return 503/empty address; results are cached and rate limited, failures never block ingestion",
			Offline:     "set geocoder.enabled=false or point geocoder.url at a self-hosted Nominatim inside the network"},
		{Name: "geolocation", Side: ServerSide, Enabled: c.Geolocation.Enabled, Endpoint: endpointOf(c.Geolocation.URL, webPorts),
			Purpose:     "cell/Wi-Fi (LBS) position resolution (" + c.Geolocation.Provider + ")",
			Degradation: "LBS-only positions stay without coordinates (invalid fix policy applies); GPS positions unaffected",
			Offline:     "set geolocation.enabled=false"},
		{Name: "mapMatching", Side: ServerSide, Enabled: c.MapMatching.Enabled, Endpoint: endpointOf(c.MapMatching.URL, webPorts),
			Purpose:     "snap history routes to roads (" + c.MapMatching.Provider + ")",
			Degradation: "history is shown with raw (unsnapped) points",
			Offline:     "set mapMatching.enabled=false or run OSRM locally"},
		{Name: "smtp", Side: ServerSide, Enabled: n.SMTP.Host != "", Endpoint: hostPort(n.SMTP.Host, n.SMTP.Port),
			Purpose:     "e-mail notifications, password reset and scheduled report delivery",
			Degradation: "deliveries are retried with backoff (notifications.maxAttempts) then marked failed; web notifications still work",
			Offline:     "use an SMTP relay inside the network or leave notifications.smtp.host empty"},
		{Name: "telegram", Side: ServerSide, Enabled: n.Telegram.Token.Get() != "", Endpoint: endpointOf(n.Telegram.APIURL, webPorts),
			Purpose: "Telegram notifications", Degradation: "deliveries retried then marked failed",
			Offline: "leave notifications.telegram.token empty"},
		{Name: "sms", Side: ServerSide, Enabled: n.SMS.URL != "", Endpoint: endpointOf(n.SMS.URL, webPorts),
			Purpose: "SMS notifications and SMS command channel (HTTP gateway)", Degradation: "SMS deliveries retried then failed; SMS commands rejected",
			Offline: "use an on-premise SMS gateway or leave notifications.sms.url empty"},
		{Name: "webPush", Side: Dynamic, Enabled: n.WebPush.VAPIDPublicKey != "" && n.WebPush.VAPIDPrivateKey.Get() != "",
			Purpose: "browser push notifications via the browser vendor's push service", Degradation: "push deliveries fail; in-app (WebSocket) notifications unaffected",
			Offline: "not available offline; leave VAPID keys empty"},
		{Name: "oidc", Side: ServerSide, Enabled: c.OIDC.Enabled, Endpoint: endpointOf(c.OIDC.Issuer, webPorts),
			Purpose: "single sign-on", Degradation: "OIDC login fails; local password login keeps working unless oidc.force=true",
			Offline: "use a self-hosted IdP or disable oidc; keep a local server admin"},
		{Name: "s3", Side: ServerSide, Enabled: c.Media.Storage == "s3", Endpoint: s3Endpoint(c.Media),
			Purpose: "media object storage", Degradation: "media uploads fail and device media cannot be stored (the ingest error is logged); positions are unaffected",
			Offline: "use media.storage=local or a MinIO instance inside the network"},
		{Name: "mapTiles", Side: BrowserSide, Enabled: c.Map.TileURL != "", Endpoint: browserOrigin(c.Map.TileURL),
			Purpose: "raster map tiles loaded by the browser", Degradation: "map background is blank; markers, history and reports still work",
			Offline: "serve tiles from a local tile server and set map.tileUrl (and the admin map.* settings)"},
		{Name: "mapStyle", Side: BrowserSide, Enabled: c.Map.StyleURL != "", Endpoint: browserOrigin(c.Map.StyleURL),
			Purpose: "vector style, glyphs and sprites loaded by the browser", Degradation: "vector basemap unavailable; raster tiles are used if configured",
			Offline: "self-host the style and its tiles/glyphs/sprites"},
		{Name: "forwarders", Side: Dynamic, Enabled: true,
			Purpose: "tenant-configured position/event forwarding targets (HTTP, TCP, UDP)", Degradation: "deliveries queue up in the bounded persistent queue, are retried with backoff and drop oldest beyond the per-forwarder bound",
			Offline: "destinations must be reachable inside the network; egress.allowPrivate/allowHosts control internal targets"},
	}
	for _, b := range c.Map.Basemaps {
		ext := strings.HasPrefix(b.URL, "http://") || strings.HasPrefix(b.URL, "https://")
		if b.Disabled || (!ext && len(b.Origins) == 0) {
			continue
		}
		ep := browserOrigin(b.URL)
		if !ext {
			ep = b.Origins[0]
		}
		ps = append(ps, Provider{Name: "basemap:" + b.ID, Side: BrowserSide, Enabled: true, Endpoint: ep,
			Purpose:     "selectable base map \"" + b.Name + "\" loaded by the browser",
			Degradation: "that base map is blank; users can switch to another base map; markers, history and reports still work",
			Offline:     "remove or disable it in map.basemaps, or point it at a local tile/style server"})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps
}

func s3Endpoint(m config.MediaConfig) string {
	ep := strings.TrimSpace(m.S3Endpoint)
	if ep == "" {
		return ""
	}
	if strings.Contains(ep, "://") {
		return endpointOf(ep, webPorts)
	}
	if _, _, err := net.SplitHostPort(ep); err == nil {
		return ep
	}
	if m.S3UseSSL {
		return net.JoinHostPort(ep, "443")
	}
	return net.JoinHostPort(ep, "80")
}

func browserOrigin(tmpl string) string {
	o, err := webassets.OriginOf(tmpl)
	if err != nil {
		return ""
	}
	return o
}

// MapOrigins returns the CSP origins for the configured map tile/style URLs.
func MapOrigins(m config.MapConfig) []string {
	var out []string
	add := func(t string) {
		if o, err := webassets.OriginOf(t); err == nil {
			for _, x := range out {
				if x == o {
					return
				}
			}
			out = append(out, o)
		}
	}
	add(m.TileURL)
	add(m.StyleURL)
	for _, b := range m.Basemaps {
		if b.Disabled {
			continue
		}
		if strings.HasPrefix(b.URL, "http://") || strings.HasPrefix(b.URL, "https://") {
			add(b.URL) // same-origin styles (e.g. /map-styles/vivid.json) need no entry
		}
		for _, o := range b.Origins {
			add(o)
		}
	}
	return out
}

// Finding is an offline-readiness observation.
type Finding struct {
	Provider string `json:"provider"`
	Message  string `json:"message"`
}

// OfflineFindings lists configuration that requires connectivity outside
// the local network. An empty result means the deployment runs fully
// offline (air-gapped): TrackCore itself needs only PostgreSQL.
func OfflineFindings(c config.Config) []Finding {
	var out []Finding
	for _, p := range Inventory(c) {
		if !p.Enabled || p.Side == Dynamic {
			continue
		}
		host := p.Endpoint
		if p.Side == BrowserSide {
			host = strings.TrimPrefix(strings.TrimPrefix(p.Endpoint, "https://"), "http://")
		} else if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host == "" || isLocalHost(host) {
			continue
		}
		out = append(out, Finding{Provider: p.Name, Message: p.Name + " uses external host " + host + "; " + p.Offline})
	}
	return out
}

// isLocalHost reports private/loopback addresses and single-label or
// internal names that resolve inside the deployment network.
func isLocalHost(host string) bool {
	host = strings.TrimPrefix(host, "*.")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	h := strings.ToLower(host)
	if !strings.Contains(h, ".") {
		return true // compose service names (db, minio, nominatim)
	}
	for _, suf := range []string{".local", ".lan", ".internal", ".home.arpa", ".localhost"} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}

// ProberOptions tune the prober.
type ProberOptions struct {
	Timeout time.Duration
	Dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	Log     *slog.Logger
	Now     func() time.Time
}

// Prober checks TCP reachability of enabled server-side providers. It only
// opens and closes a connection (no request, no credentials), so it is safe
// against rate limits and never leaks secrets. Endpoints come from operator
// configuration (trusted), so the tenant egress policy is not applied.
type Prober struct {
	opt ProberOptions

	mu     sync.RWMutex
	status map[string]ProviderStatus
	order  []string
}

// NewProber creates a prober for the inventory.
func NewProber(inv []Provider, o ProberOptions) *Prober {
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = func() time.Time { return time.Now().UTC() }
	}
	if o.Dial == nil {
		d := &net.Dialer{}
		o.Dial = d.DialContext
	}
	p := &Prober{opt: o, status: map[string]ProviderStatus{}}
	for _, pr := range inv {
		p.status[pr.Name] = ProviderStatus{Provider: pr}
		p.order = append(p.order, pr.Name)
	}
	return p
}

// Providers returns the inventory with the last probe results.
func (p *Prober) Providers() []ProviderStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]ProviderStatus, 0, len(p.order))
	for _, n := range p.order {
		out = append(out, p.status[n])
	}
	return out
}

// Probeable reports whether a provider is checked by ProbeAll.
func Probeable(pr Provider) bool { return pr.Enabled && pr.Side == ServerSide && pr.Endpoint != "" }

// ProbeAll probes every probeable provider concurrently and logs state
// transitions (warn on up→down, info on down→up).
func (p *Prober) ProbeAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, st := range p.Providers() {
		if !Probeable(st.Provider) {
			continue
		}
		wg.Add(1)
		go func(st ProviderStatus) {
			defer wg.Done()
			p.probe(ctx, st)
		}(st)
	}
	wg.Wait()
}

func (p *Prober) probe(ctx context.Context, prev ProviderStatus) {
	cctx, cancel := context.WithTimeout(ctx, p.opt.Timeout)
	defer cancel()
	start := time.Now()
	conn, err := p.opt.Dial(cctx, "tcp", prev.Endpoint)
	lat := time.Since(start).Milliseconds()
	if conn != nil {
		_ = conn.Close()
	}
	up := err == nil
	now := p.opt.Now()
	next := prev
	next.Up, next.CheckedAt, next.LatencyMs, next.Error = &up, &now, lat, ""
	if err != nil {
		next.Error = err.Error()
		if len(next.Error) > 300 {
			next.Error = next.Error[:300]
		}
	}
	p.mu.Lock()
	p.status[prev.Name] = next
	p.mu.Unlock()
	switch {
	case !up && (prev.Up == nil || *prev.Up):
		p.opt.Log.Warn("external provider unreachable", "provider", prev.Name, "endpoint", prev.Endpoint, "err", next.Error,
			"degradation", prev.Degradation)
	case up && prev.Up != nil && !*prev.Up:
		p.opt.Log.Info("external provider reachable again", "provider", prev.Name, "endpoint", prev.Endpoint, "latencyMs", lat)
	}
}
