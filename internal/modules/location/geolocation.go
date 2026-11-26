package location

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
	"trackcore/internal/protocol"
)

// LBS / Wi-Fi geolocation (TC-22-003) — ports of upstream
// org.traccar.geolocation.* and org.traccar.handler.GeolocationHandler
// (Traccar v6.17.0, Apache-2.0, commit 45ae7321).
//
// Providers:
//   - google:     Google Geolocation API (UniversalGeolocationProvider format)
//   - universal:  any Google-format endpoint (geolocation.url, ?key=)
//   - mls:        Mozilla Location Service compatible (Google format; MLS
//     itself was retired in 2024, so set geolocation.url to a
//     compatible server such as Ichnaea/BeaconDB)
//   - unwired:    Unwired Labs LocationAPI (token in body, own field names)
//   - opencellid: OpenCellID cell lookup (first serving cell, GET)

// ErrNoNetwork is returned when a position carries no usable network data.
var ErrNoNetwork = errors.New("location: no network information")

// Locator resolves network observations to coordinates.
type Locator interface {
	Name() string
	Locate(ctx context.Context, n protocol.Network) (lat, lon, accuracy float64, err error)
}

type httpLocator struct {
	name   string
	url    string
	key    string
	policy egress.Policy
	client *http.Client
}

// NewLocator builds the configured geolocation provider.
func NewLocator(cfg config.GeolocationConfig, policy egress.Policy) (Locator, error) {
	name := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Timeout.Duration > 0 && (policy.Timeout <= 0 || policy.Timeout > cfg.Timeout.Duration) {
		policy.Timeout = cfg.Timeout.Duration
	}
	l := &httpLocator{name: name, url: cfg.URL, key: cfg.Key.Get(), policy: policy, client: policy.Client()}
	switch name {
	case "google", "":
		l.name = "google"
		if l.url == "" {
			l.url = "https://www.googleapis.com/geolocation/v1/geolocate"
		}
	case "mls":
		if l.url == "" {
			l.url = "https://location.services.mozilla.com/v1/geolocate"
		}
	case "universal":
		if l.url == "" {
			return nil, errors.New("location: geolocation.url required for universal provider")
		}
	case "unwired":
		if l.url == "" {
			l.url = "https://us1.unwiredlabs.com/v2/process.php"
		}
	case "opencellid":
		if l.url == "" {
			l.url = "https://opencellid.org/cell/get"
		}
	default:
		return nil, fmt.Errorf("location: unknown geolocation provider %q (google|universal|mls|unwired|opencellid)", cfg.Provider)
	}
	if _, err := policy.ValidateURL(l.url); err != nil {
		return nil, fmt.Errorf("location: geolocation.url: %w", err)
	}
	return l, nil
}

func (l *httpLocator) Name() string { return l.name }

func (l *httpLocator) Locate(ctx context.Context, n protocol.Network) (float64, float64, float64, error) {
	switch l.name {
	case "unwired":
		return l.unwired(ctx, n)
	case "opencellid":
		return l.openCellID(ctx, n)
	default:
		return l.universal(ctx, n)
	}
}

func (l *httpLocator) do(ctx context.Context, method, u string, body any) (map[string]any, error) {
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	var req *http.Request
	var err error
	if rd != nil {
		req, err = http.NewRequestWithContext(ctx, method, u, rd)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, u, nil)
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := l.policy.Do(l.client, req)
	if err != nil {
		return nil, redact(err, l.key)
	}
	defer resp.Body.Close()
	b, err := l.policy.ReadBody(resp)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("location: geolocation status %d: invalid response", resp.StatusCode)
	}
	return m, nil
}

func num(m map[string]any, key string) (float64, bool) {
	switch v := m[key].(type) {
	case float64:
		return v, true
	case string:
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil
	}
	return 0, false
}

// UniversalGeolocationProvider: POST network JSON (Google format) to url?key=.
func (l *httpLocator) universal(ctx context.Context, n protocol.Network) (float64, float64, float64, error) {
	u, err := withQuery(l.url, [][2]string{{"key", l.key}})
	if err != nil {
		return 0, 0, 0, err
	}
	m, err := l.do(ctx, http.MethodPost, u, n)
	if err != nil {
		return 0, 0, 0, err
	}
	if e := obj(m, "error"); e != nil {
		return 0, 0, 0, fmt.Errorf("location: geolocation error: %s", truncate(str(e, "message"), 200))
	}
	loc := obj(m, "location")
	lat, ok1 := num(loc, "lat")
	lon, ok2 := num(loc, "lng")
	acc, _ := num(m, "accuracy")
	if !ok1 || !ok2 {
		return 0, 0, 0, errors.New("location: geolocation response without location")
	}
	return lat, lon, acc, nil
}

// UnwiredGeolocationProvider: mixin field names, token in the body.
func (l *httpLocator) unwired(ctx context.Context, n protocol.Network) (float64, float64, float64, error) {
	type cell struct {
		Radio string `json:"radio,omitempty"`
		MCC   int    `json:"mcc"`
		MNC   int    `json:"mnc"`
		LAC   int64  `json:"lac"`
		CID   int64  `json:"cid"`
	}
	type wifi struct {
		BSSID  string `json:"bssid"`
		Signal int    `json:"signal,omitempty"`
	}
	body := struct {
		Token string `json:"token"`
		MCC   int    `json:"mcc,omitempty"`
		MNC   int    `json:"mnc,omitempty"`
		Radio string `json:"radio,omitempty"`
		Cells []cell `json:"cells,omitempty"`
		Wifi  []wifi `json:"wifi,omitempty"`
	}{Token: l.key, MCC: n.HomeMCC, MNC: n.HomeMNC, Radio: n.RadioType}
	for _, c := range n.CellTowers {
		body.Cells = append(body.Cells, cell{Radio: c.RadioType, MCC: c.MCC, MNC: c.MNC, LAC: c.LAC, CID: c.CellID})
	}
	for _, w := range n.WifiPoints {
		body.Wifi = append(body.Wifi, wifi{BSSID: w.MAC, Signal: w.Signal})
	}
	m, err := l.do(ctx, http.MethodPost, l.url, body)
	if err != nil {
		return 0, 0, 0, err
	}
	if str(m, "status") != "ok" {
		return 0, 0, 0, fmt.Errorf("location: geolocation error: %s", truncate(str(m, "message"), 200))
	}
	lat, ok1 := num(m, "lat")
	lon, ok2 := num(m, "lon")
	acc, _ := num(m, "accuracy")
	if !ok1 || !ok2 {
		return 0, 0, 0, errors.New("location: geolocation response without location")
	}
	return lat, lon, acc, nil
}

// OpenCellIdGeolocationProvider: first serving cell, GET with query.
func (l *httpLocator) openCellID(ctx context.Context, n protocol.Network) (float64, float64, float64, error) {
	if len(n.CellTowers) == 0 {
		return 0, 0, 0, ErrNoNetwork
	}
	c := n.CellTowers[0]
	u, err := withQuery(l.url, [][2]string{{"format", "json"}, {"mcc", strconv.Itoa(c.MCC)}, {"mnc", strconv.Itoa(c.MNC)},
		{"lac", strconv.FormatInt(c.LAC, 10)}, {"cellid", strconv.FormatInt(c.CellID, 10)}, {"key", l.key}})
	if err != nil {
		return 0, 0, 0, err
	}
	m, err := l.do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	lat, ok1 := num(m, "lat")
	lon, ok2 := num(m, "lon")
	if ok1 && ok2 {
		return lat, lon, 0, nil
	}
	if e := str(m, "error"); e != "" {
		if code, ok := num(m, "code"); ok {
			e += " (" + strconv.Itoa(int(code)) + ")"
		}
		return 0, 0, 0, fmt.Errorf("location: geolocation error: %s", truncate(e, 200))
	}
	return 0, 0, 0, errors.New("location: coordinates are missing")
}

// ---------------------------------------------------------------- enricher

// GeolocationEnricher resolves positions without a usable fix from their
// cell/Wi-Fi observations (contracts.PositionEnricher, Order 400). Port of
// upstream GeolocationHandler: applies to outdated positions, and to
// invalid ones when geolocation.processInvalidPositions; with
// geolocation.reuse an unchanged network reuses the previous coordinates.
// Resolved positions are marked approximate=true (provenance
// "geolocation" = provider name or "reuse").
type GeolocationEnricher struct {
	cfg     config.GeolocationConfig
	loc     Locator
	breaker *breaker
	limiter *rate.Limiter // geolocation.rateLimit (nil = unlimited)
	log     *slog.Logger
}

var _ contracts.PositionEnricher = (*GeolocationEnricher)(nil)

// NewGeolocationEnricher wraps a locator.
func NewGeolocationEnricher(cfg config.GeolocationConfig, loc Locator, log *slog.Logger, now func() time.Time) *GeolocationEnricher {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	e := &GeolocationEnricher{cfg: cfg, loc: loc, breaker: newBreaker(5, 30*time.Second, now), log: log}
	if cfg.RateLimit > 0 {
		e.limiter = rate.NewLimiter(rate.Limit(cfg.RateLimit), int(math.Ceil(cfg.RateLimit)))
	}
	return e
}

// Name implements contracts.PositionEnricher.
func (e *GeolocationEnricher) Name() string { return "location.geolocation" }

// Order implements contracts.PositionEnricher.
func (e *GeolocationEnricher) Order() int { return 400 }

// Enrich implements contracts.PositionEnricher.
func (e *GeolocationEnricher) Enrich(ctx context.Context, _ contracts.DeviceRef, prev *contracts.Position, pos *contracts.Position) error {
	if !(pos.Outdated || (e.cfg.ProcessInvalid && !pos.Valid)) || pos.Network == nil || emptyNetwork(pos.Network) {
		return nil
	}
	if e.cfg.RequireWifi && len(pos.Network.WifiPoints) == 0 { // upstream geolocation.requireWifi
		return nil
	}
	if e.cfg.Reuse && prev != nil && prev.Network != nil && reflect.DeepEqual(*prev.Network, *pos.Network) {
		applyLocation(pos, prev.Latitude, prev.Longitude, prev.Accuracy, "reuse")
		return nil
	}
	// non-blocking: ingestion never waits for a geolocation token
	if e.limiter != nil && !e.limiter.Allow() {
		return ErrRateLimited
	}
	if err := e.breaker.allow(); err != nil {
		return err
	}
	if e.cfg.Timeout.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.cfg.Timeout.Duration)
		defer cancel()
	}
	lat, lon, acc, err := e.loc.Locate(ctx, *pos.Network)
	if err != nil {
		if errors.Is(err, ErrNoNetwork) {
			e.breaker.success()
		} else {
			e.breaker.failure()
		}
		return err
	}
	e.breaker.success()
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return errors.New("location: geolocation returned invalid coordinates")
	}
	applyLocation(pos, lat, lon, acc, e.loc.Name())
	return nil
}

func emptyNetwork(n *protocol.Network) bool { return len(n.CellTowers) == 0 && len(n.WifiPoints) == 0 }

// applyLocation is upstream GeolocationHandler.updatePosition plus provenance.
func applyLocation(p *contracts.Position, lat, lon, acc float64, source string) {
	if p.Attributes == nil {
		p.Attributes = map[string]any{}
	}
	p.Attributes["approximate"] = true
	p.Attributes["geolocation"] = source
	p.Valid = true
	p.FixTime = p.DeviceTime
	p.Latitude, p.Longitude, p.Accuracy = lat, lon, acc
	p.Altitude, p.Speed, p.Course = 0, 0, 0
}
