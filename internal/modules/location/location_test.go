package location

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/protocol"
	"trackcore/internal/testutil/pgtest"
)

var testPolicy = egress.Policy{AllowPrivate: true, Timeout: 2 * time.Second}

const nominatimBody = `{"display_name":"10, Main Street, Springfield, State, US","address":{"house_number":"10","road":"Main Street",
	"suburb":"Downtown","city":"Springfield","state":"State","postcode":"12345","country_code":"us","state_district":"County"}}`

// TC-22-004
func TestFormatAddress(t *testing.T) {
	a := Address{House: "10", Street: "Main Street", Settlement: "Springfield", State: "IL", Country: "US", Postcode: "62701", FormattedAddress: "full"}
	if got := FormatAddress("", a); got != "10 Main Street, Springfield, IL, US" {
		t.Fatalf("default: %q", got)
	}
	if got := FormatAddress("%h %r, %t, %s, %c", Address{Street: "Main Street", Country: "US"}); got != "Main Street, US" {
		t.Fatalf("missing parts: %q", got)
	}
	if got := FormatAddress("%p %t (%c)", a); got != "62701 Springfield (US)" {
		t.Fatalf("custom: %q", got)
	}
	if got := FormatAddress("%f", a); got != "full" {
		t.Fatalf("formatted: %q", got)
	}
	if got := FormatAddress("%h %r, %t", Address{Settlement: "Town"}); got != "Town" {
		t.Fatalf("leading separators: %q", got)
	}
}

// TC-22-001: response parsing of every implemented provider (upstream fixtures shape).
func TestProviderParsers(t *testing.T) {
	cases := map[string]struct {
		body string
		want Address
	}{
		"nominatim": {nominatimBody, Address{House: "10", Street: "Main Street", Suburb: "Downtown", Settlement: "Springfield", District: "County",
			State: "State", Postcode: "12345", Country: "US", FormattedAddress: "10, Main Street, Springfield, State, US"}},
		"google": {`{"status":"OK","results":[{"formatted_address":"F","address_components":[
			{"short_name":"10","types":["street_number"]},{"short_name":"Main St","types":["route"]},
			{"short_name":"Town","types":["locality","political"]},{"short_name":"Cty","types":["administrative_area_level_2"]},
			{"short_name":"ST","types":["administrative_area_level_1"]},{"short_name":"US","types":["country"]},
			{"short_name":"99","types":["postal_code"]}]}]}`,
			Address{House: "10", Street: "Main St", Settlement: "Town", District: "Cty", State: "ST", Country: "US", Postcode: "99", FormattedAddress: "F"}},
		"opencage": {`{"results":[{"formatted":"F","components":{"house_number":12,"road":"R","suburb":"S","city":"C","county":"D","state":"ST","country_code":"de","postcode":"1"}}]}`,
			Address{House: "12", Street: "R", Suburb: "S", Settlement: "C", District: "D", State: "ST", Country: "DE", Postcode: "1", FormattedAddress: "F"}},
		"mapquest": {`{"results":[{"locations":[{"street":"R","adminArea5":"C","adminArea4":"D","adminArea3":"ST","adminArea1":"us","postalCode":"1"}]}]}`,
			Address{Street: "R", Settlement: "C", District: "D", State: "ST", Country: "US", Postcode: "1"}},
		"here": {`{"items":[{"address":{"label":"L","houseNumber":"1","street":"R","city":"C","district":"D","state":"ST","countryCode":"fra","postalCode":"75"}}]}`,
			Address{FormattedAddress: "L", House: "1", Street: "R", Settlement: "C", District: "D", State: "ST", Country: "FRA", Postcode: "75"}},
		"tomtom": {`{"addresses":[{"address":{"streetNumber":"1","street":"R","municipality":"C","municipalitySubdivision":"D","countrySubdivision":"ST","country":"nl","postalCode":"1"}}]}`,
			Address{House: "1", Street: "R", Settlement: "C", District: "D", State: "ST", Country: "NL", Postcode: "1"}},
		"geoapify": {`{"results":[{"formatted":"F","housenumber":"1","street":"R","suburb":"S","city":"C","district":"D","state":"ST","country_code":"it","postcode":"1"}]}`,
			Address{FormattedAddress: "F", House: "1", Street: "R", Suburb: "S", Settlement: "C", District: "D", State: "ST", Country: "IT", Postcode: "1"}},
		"geocodejson": {`{"features":[{"properties":{"label":"L","housenumber":"1","street":"R","city":"C","district":"D","state":"ST","countrycode":"at","postcode":"1"}}]}`,
			Address{FormattedAddress: "L", House: "1", Street: "R", Settlement: "C", District: "D", State: "ST", Country: "AT", Postcode: "1"}},
		"positionstack": {`{"data":[{"label":"L","number":"1","street":"R","neighbourhood":"S","locality":"C","region":"ST","country_code":"ESP","postal_code":"1"}]}`,
			Address{FormattedAddress: "L", House: "1", Street: "R", Suburb: "S", Settlement: "C", State: "ST", Country: "ESP", Postcode: "1"}},
		"bingmaps": {`{"resourceSets":[{"resources":[{"address":{"addressLine":"R","locality":"C","adminDistrict2":"D","adminDistrict":"ST","countryRegionIso2":"gb","postalCode":"1","formattedAddress":"F"}}]}]}`,
			Address{Street: "R", Settlement: "C", District: "D", State: "ST", Country: "GB", Postcode: "1", FormattedAddress: "F"}},
		"mapbox": {`{"features":[{"place_name":"F","address":"5","text":"R","place_type":["address"]},{"text":"C","place_type":["locality"]},
			{"text":"P","place_type":["place"]},{"text":"ST","place_type":["region"]},{"text":"Country","place_type":["country"]},{"text":"1","place_type":["postcode"]}]}`,
			Address{FormattedAddress: "F", House: "5", Street: "R", Settlement: "C", District: "P", State: "ST", Country: "Country", Postcode: "1"}},
		"maptiler": {`{"features":[{"place_name":"F","text":"R","place_type":["street"]},{"text":"C","place_type":["city"]},{"text":"Country","place_type":["country"]}]}`,
			Address{FormattedAddress: "F", Street: "R", Settlement: "C", Country: "Country"}},
	}
	for name, c := range cases {
		a, _, err := providers[name].parse([]byte(c.body))
		if err != nil || a == nil || *a != c.want {
			t.Fatalf("%s: got %+v err %v\nwant %+v", name, a, err, c.want)
		}
	}
	// empty results yield nil + provider error message (no panic on missing arrays)
	for name, p := range providers {
		if name == "custom" || p.offline != nil {
			continue
		}
		if a, _, err := p.parse([]byte(`{}`)); a != nil || err != nil {
			t.Fatalf("%s: empty object gave %+v %v", name, a, err)
		}
		if _, _, err := p.parse([]byte(`not json`)); err == nil {
			t.Fatalf("%s: invalid JSON accepted", name)
		}
	}
	if _, msg, _ := parseGoogle([]byte(`{"results":[],"error_message":"key invalid","status":"REQUEST_DENIED"}`)); msg != "key invalid" {
		t.Fatalf("google error: %q", msg)
	}
	// custom accepts nominatim, geocodejson, flat and plain text
	for body, want := range map[string]string{
		nominatimBody: "Springfield", `{"features":[{"properties":{"label":"X"}}]}`: "X", `{"address":"Flat 1"}`: "Flat 1", "Plain street 5\n": "Plain street 5",
	} {
		a, _, err := parseCustom([]byte(body))
		if err != nil || a == nil || !strings.Contains(a.FormattedAddress+a.Settlement, want) {
			t.Fatalf("custom %q: %+v %v", body, a, err)
		}
	}
	if len(UpstreamInventory) < 24 || !strings.HasPrefix(UpstreamInventory["pluscodes"], "implemented") {
		t.Fatal("inventory incomplete")
	}
}

func TestProviderURLs(t *testing.T) {
	u, _ := providers["nominatim"].buildURL("", "", "de", 52.5, 13.4)
	if !strings.HasPrefix(u, "https://nominatim.openstreetmap.org/reverse?") || !strings.Contains(u, "lat=52.500000") ||
		!strings.Contains(u, "lon=13.400000") || !strings.Contains(u, "accept-language=de") || strings.Contains(u, "key=") {
		t.Fatalf("nominatim: %s", u)
	}
	u, _ = providers["mapbox"].buildURL("", "tok", "", 52.5, 13.4)
	if !strings.Contains(u, "/13.400000,52.500000.json") {
		t.Fatalf("mapbox lon,lat order: %s", u)
	}
	u, _ = providers["google"].buildURL("", "k&x=1", "en", 1, 2)
	if !strings.Contains(u, "key=k%26x%3D1") || !strings.Contains(u, "latlng=1.000000%2C2.000000") {
		t.Fatalf("google escaping: %s", u)
	}
	u, err := expandTemplate("https://geo.example/r?q={lat},{lon}&l={lang}&k={key}", "a b", "pt-BR", 1.5, -2.25)
	if err != nil || u != "https://geo.example/r?q=1.500000,-2.250000&l=pt-BR&k=a+b" {
		t.Fatalf("template: %s %v", u, err)
	}
	if _, err := expandTemplate("https://geo.example/r", "", "", 0, 0); err == nil {
		t.Fatal("template without placeholders accepted")
	}
}

type geoServer struct {
	*httptest.Server
	hits  atomic.Int64
	delay time.Duration
	code  atomic.Int64
	mu    sync.Mutex
	last  *http.Request
}

func (g *geoServer) lastReq() *http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.last
}

func newGeoServer(t *testing.T, body string) *geoServer {
	g := &geoServer{}
	g.code.Store(200)
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.hits.Add(1)
		g.mu.Lock()
		g.last = r
		g.mu.Unlock()
		if g.delay > 0 {
			select {
			case <-time.After(g.delay):
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(int(g.code.Load()))
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(g.Close)
	return g
}

func geocoderCfg(url string) config.GeocoderConfig {
	return config.GeocoderConfig{Enabled: true, Provider: "nominatim", URL: url, Language: "en", CacheSize: 100,
		CacheTTL: config.Duration{Duration: time.Hour}, Timeout: config.Duration{Duration: time.Second}}
}

// TC-22-002: cache hit, rounded coordinates, language in key.
func TestGeocoderCacheAndLanguage(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	g, err := NewGeocoder(geocoderCfg(srv.URL), testPolicy, GeocoderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := g.Reverse(context.Background(), 52.520001, 13.404999, "")
	if err != nil || a != "10 Main Street, Springfield, State, US" {
		t.Fatalf("reverse: %q %v", a, err)
	}
	if q := srv.lastReq().URL.Query(); q.Get("accept-language") != "en" || srv.lastReq().Header.Get("Accept-Language") != "en" {
		t.Fatalf("language not sent: %v", srv.lastReq().URL)
	}
	// within the rounding precision → cache hit
	if _, err := g.Reverse(context.Background(), 52.52003, 13.40502, ""); err != nil || srv.hits.Load() != 1 {
		t.Fatalf("cache miss for nearby point: hits=%d %v", srv.hits.Load(), err)
	}
	// another language is another cache entry
	if _, err := g.Reverse(context.Background(), 52.52, 13.405, "de"); err != nil || srv.hits.Load() != 2 || srv.lastReq().URL.Query().Get("accept-language") != "de" {
		t.Fatalf("language cache: %d", srv.hits.Load())
	}
	if st := g.Stats(); st["cacheHits"].(uint64) != 1 || st["breaker"] != "closed" {
		t.Fatalf("stats: %v", st)
	}
	if _, err := g.Reverse(context.Background(), 91, 0, ""); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid coordinates: %v", err)
	}
	if _, err := g.Reverse(context.Background(), 1, 1, "x; drop"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("invalid language: %v", err)
	}
	cfg := geocoderCfg(srv.URL)
	cfg.Enabled = false
	gd, _ := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	if _, err := gd.Reverse(context.Background(), 1, 1, ""); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
}

func TestGeocoderPersistentCache(t *testing.T) {
	db := pgtest.New(t)
	srv := newGeoServer(t, nominatimBody)
	g1, _ := NewGeocoder(geocoderCfg(srv.URL), testPolicy, GeocoderOptions{DB: db.DB})
	if _, err := g1.Reverse(context.Background(), 1, 2, ""); err != nil {
		t.Fatal(err)
	}
	// a fresh instance (restart) answers from the database cache
	g2, _ := NewGeocoder(geocoderCfg(srv.URL), testPolicy, GeocoderOptions{DB: db.DB})
	if a, err := g2.Reverse(context.Background(), 1, 2, ""); err != nil || a == "" || srv.hits.Load() != 1 {
		t.Fatalf("db cache: %q %v hits=%d", a, err, srv.hits.Load())
	}
	db.Exec(t, `UPDATE geocode_cache SET expires_at = now() - interval '1 second'`)
	if n, err := g2.PurgeCache(context.Background()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

func TestGeocoderTimeoutRateLimitBreaker(t *testing.T) {
	// timeout: provider slower than geocoder.timeout
	slow := newGeoServer(t, nominatimBody)
	slow.delay = 2 * time.Second
	cfg := geocoderCfg(slow.URL)
	cfg.Timeout = config.Duration{Duration: 100 * time.Millisecond}
	g, _ := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	start := time.Now()
	if _, err := g.Reverse(context.Background(), 1, 1, ""); err == nil || time.Since(start) > time.Second {
		t.Fatalf("timeout not enforced: %v after %v", err, time.Since(start))
	}

	// rate limit: 1 request/s, burst 1, deadline shorter than the wait
	fast := newGeoServer(t, nominatimBody)
	cfg = geocoderCfg(fast.URL)
	cfg.RateLimit = 1
	cfg.Timeout = config.Duration{Duration: 200 * time.Millisecond}
	g, _ = NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	if _, err := g.Reverse(context.Background(), 1, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Reverse(context.Background(), 2, 2, ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
	if fast.hits.Load() != 1 {
		t.Fatalf("rate limited request reached provider: %d", fast.hits.Load())
	}
	// cached answers are not rate limited
	if _, err := g.Reverse(context.Background(), 1, 1, ""); err != nil {
		t.Fatalf("cache hit rate limited: %v", err)
	}

	// circuit breaker: 3 failures open the circuit; calls fail fast; probe after cooldown
	failing := newGeoServer(t, `{"error":"down"}`)
	failing.code.Store(500)
	now := time.Now()
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	g, _ = NewGeocoder(geocoderCfg(failing.URL), testPolicy, GeocoderOptions{BreakerThreshold: 3, BreakerCooldown: time.Minute, Now: clock})
	for i := 0; i < 3; i++ {
		if _, err := g.Reverse(context.Background(), float64(i), 1, ""); err == nil {
			t.Fatal("500 accepted")
		}
	}
	if _, err := g.Reverse(context.Background(), 10, 1, ""); !errors.Is(err, ErrCircuitOpen) || failing.hits.Load() != 3 {
		t.Fatalf("breaker not open: %v hits=%d", err, failing.hits.Load())
	}
	mu.Lock()
	now = now.Add(2 * time.Minute)
	mu.Unlock()
	failing.code.Store(200)
	if _, err := g.Reverse(context.Background(), 11, 1, ""); !errors.Is(err, ErrNoAddress) {
		t.Fatalf("half-open probe: %v", err)
	}
	if g.breaker.state() != "closed" || failing.hits.Load() != 4 {
		t.Fatalf("half-open probe: state=%s hits=%d", g.breaker.state(), failing.hits.Load())
	}
}

// SSRF: without allowPrivate, loopback providers are blocked at validation and dial time.
func TestGeocoderSSRFBlocked(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	strict := egress.Policy{Timeout: time.Second}
	if _, err := NewGeocoder(geocoderCfg(srv.URL), strict, GeocoderOptions{}); !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("config validation: %v", err)
	}
	cfg := geocoderCfg("http://localhost/{lat}/{lon}")
	cfg.Provider = "custom"
	g, err := NewGeocoder(cfg, strict, GeocoderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Reverse(context.Background(), 1, 1, ""); !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("request to localhost: %v", err)
	}
	if srv.hits.Load() != 0 {
		t.Fatal("blocked request reached server")
	}
	if _, err := NewGeocoder(config.GeocoderConfig{Enabled: true, Provider: "bogus"}, testPolicy, GeocoderOptions{}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := NewGeocoder(config.GeocoderConfig{Enabled: true, Provider: "opencage"}, testPolicy, GeocoderOptions{}); err == nil {
		t.Fatal("missing key accepted")
	}
}

func TestGeocoderRedactsKey(t *testing.T) {
	cfg := geocoderCfg("http://127.0.0.1:1")
	cfg.Provider, cfg.Key = "opencage", config.SecretRef{Value: "supersecretkey"}
	g, err := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = g.Reverse(context.Background(), 1, 1, "")
	if err == nil || strings.Contains(err.Error(), "supersecretkey") {
		t.Fatalf("key leaked or no error: %v", err)
	}
}

// TC-22-003
func TestGeolocationProviders(t *testing.T) {
	var srvBody map[string]any
	var srvQuery string
	var mu sync.Mutex
	var replyV atomic.Value
	replyV.Store(`{"location":{"lat":1.5,"lng":2.5},"accuracy":120}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		mu.Lock()
		srvQuery, srvBody = r.URL.RawQuery, body
		mu.Unlock()
		_, _ = io.WriteString(w, replyV.Load().(string))
	}))
	defer srv.Close()
	n := protocol.Network{HomeMCC: 262, HomeMNC: 1, RadioType: "gsm", CellTowers: []protocol.CellTower{{MCC: 262, MNC: 1, LAC: 100, CellID: 200}},
		WifiPoints: []protocol.WifiAccessPoint{{MAC: "aa:bb:cc:dd:ee:ff", Signal: -60}}}
	key := config.SecretRef{Value: "k"}
	snap := func() (map[string]any, string) { mu.Lock(); defer mu.Unlock(); return srvBody, srvQuery }

	l, err := NewLocator(config.GeolocationConfig{Provider: "universal", URL: srv.URL, Key: key}, testPolicy)
	if err != nil {
		t.Fatal(err)
	}
	lat, lon, acc, err := l.Locate(context.Background(), n)
	got, gotQuery := snap()
	if err != nil || lat != 1.5 || lon != 2.5 || acc != 120 || gotQuery != "key=k" {
		t.Fatalf("universal: %v %v %v %v %s", lat, lon, acc, err, gotQuery)
	}
	if got["homeMobileCountryCode"] != 262.0 || got["cellTowers"].([]any)[0].(map[string]any)["cellId"] != 200.0 {
		t.Fatalf("google request format: %v", got)
	}
	replyV.Store(`{"error":{"code":404,"message":"notFound"}}`)
	if _, _, _, err := l.Locate(context.Background(), n); err == nil || !strings.Contains(err.Error(), "notFound") {
		t.Fatalf("universal error: %v", err)
	}

	l, _ = NewLocator(config.GeolocationConfig{Provider: "unwired", URL: srv.URL, Key: key}, testPolicy)
	replyV.Store(`{"status":"ok","lat":3,"lon":4,"accuracy":50}`)
	lat, lon, _, err = l.Locate(context.Background(), n)
	got, _ = snap()
	_ = got
	if err != nil || lat != 3 || lon != 4 || got["token"] != "k" || got["cells"].([]any)[0].(map[string]any)["cid"] != 200.0 ||
		got["wifi"].([]any)[0].(map[string]any)["bssid"] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("unwired: %v %v", got, err)
	}
	replyV.Store(`{"status":"error","message":"invalid token"}`)
	if _, _, _, err := l.Locate(context.Background(), n); err == nil {
		t.Fatal("unwired error accepted")
	}

	l, _ = NewLocator(config.GeolocationConfig{Provider: "opencellid", URL: srv.URL, Key: key}, testPolicy)
	replyV.Store(`{"lat":5,"lon":6}`)
	lat, lon, _, err = l.Locate(context.Background(), n)
	_, gotQuery = snap()
	if err != nil || lat != 5 || lon != 6 ||
		!strings.Contains(gotQuery, "cellid=200") || !strings.Contains(gotQuery, "mcc=262") {
		t.Fatalf("opencellid: %v %s", err, gotQuery)
	}
	replyV.Store(`{"error":"cell not found","code":1}`)
	if _, _, _, err := l.Locate(context.Background(), n); err == nil || !strings.Contains(err.Error(), "(1)") {
		t.Fatalf("opencellid error: %v", err)
	}
	if _, _, _, err := l.Locate(context.Background(), protocol.Network{}); !errors.Is(err, ErrNoNetwork) {
		t.Fatalf("no cells: %v", err)
	}
	if _, err := NewLocator(config.GeolocationConfig{Provider: "bogus"}, testPolicy); err == nil {
		t.Fatal("unknown provider")
	}
	if _, err := NewLocator(config.GeolocationConfig{Provider: "universal", URL: srv.URL}, egress.Policy{}); !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("ssrf: %v", err)
	}
}

type fakeLocator struct {
	calls int
	err   error
}

func (f *fakeLocator) Name() string { return "fake" }
func (f *fakeLocator) Locate(context.Context, protocol.Network) (float64, float64, float64, error) {
	f.calls++
	return 10, 20, 300, f.err
}

func TestGeolocationEnricher(t *testing.T) {
	loc := &fakeLocator{}
	e := NewGeolocationEnricher(config.GeolocationConfig{Enabled: true, ProcessInvalid: true, Reuse: true}, loc, nil, nil)
	if e.Order() != 400 || e.Name() == "" {
		t.Fatal("order")
	}
	n := &protocol.Network{CellTowers: []protocol.CellTower{{MCC: 1, MNC: 2, LAC: 3, CellID: 4}}}
	dt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	valid := &contracts.Position{Valid: true, Latitude: 1, Network: n, Attributes: map[string]any{}}
	_ = e.Enrich(context.Background(), contracts.DeviceRef{}, nil, valid)
	if loc.calls != 0 || valid.Latitude != 1 {
		t.Fatal("valid position geolocated")
	}
	inv := &contracts.Position{Valid: false, DeviceTime: dt, Speed: 5, Network: n, Attributes: map[string]any{}}
	if err := e.Enrich(context.Background(), contracts.DeviceRef{}, nil, inv); err != nil {
		t.Fatal(err)
	}
	if !inv.Valid || inv.Latitude != 10 || inv.Longitude != 20 || inv.Accuracy != 300 || inv.Speed != 0 ||
		inv.Attributes["approximate"] != true || inv.Attributes["geolocation"] != "fake" || !inv.FixTime.Equal(dt) {
		t.Fatalf("not updated: %+v", inv)
	}
	// reuse: same network as previous → no provider call
	again := &contracts.Position{Valid: false, Network: &protocol.Network{CellTowers: n.CellTowers}, Attributes: map[string]any{}}
	_ = e.Enrich(context.Background(), contracts.DeviceRef{}, inv, again)
	if loc.calls != 1 || again.Attributes["geolocation"] != "reuse" || again.Latitude != 10 {
		t.Fatalf("reuse: calls=%d %+v", loc.calls, again)
	}
	// outdated positions are processed even without processInvalidPositions
	e2 := NewGeolocationEnricher(config.GeolocationConfig{Enabled: true}, loc, nil, nil)
	od := &contracts.Position{Valid: true, Outdated: true, Network: n, Attributes: map[string]any{}}
	_ = e2.Enrich(context.Background(), contracts.DeviceRef{}, nil, od)
	if od.Latitude != 10 {
		t.Fatal("outdated not geolocated")
	}
	invNoProc := &contracts.Position{Valid: false, Network: n, Attributes: map[string]any{}}
	_ = e2.Enrich(context.Background(), contracts.DeviceRef{}, nil, invNoProc)
	if invNoProc.Latitude != 0 {
		t.Fatal("invalid processed without processInvalidPositions")
	}
	// provider failure → error (logged by pipeline), position untouched; breaker opens
	loc.err = errors.New("down")
	for i := 0; i < 6; i++ {
		p := &contracts.Position{Valid: false, Network: &protocol.Network{CellTowers: []protocol.CellTower{{CellID: int64(i)}}}, Attributes: map[string]any{}}
		err := e.Enrich(context.Background(), contracts.DeviceRef{}, nil, p)
		if err == nil || p.Valid {
			t.Fatal("failure applied")
		}
		if i == 5 && !errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("breaker: %v", err)
		}
	}
}

// TC-22-005
func TestOSRMMatcherProvenanceAndChunking(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/match/v1/driving/") {
			http.Error(w, "bad path", 404)
			return
		}
		coords := strings.Split(strings.TrimPrefix(r.URL.Path, "/match/v1/driving/"), ";")
		if r.URL.Query().Get("timestamps") == "" {
			http.Error(w, "no timestamps", 400)
			return
		}
		tps := make([]any, len(coords))
		for i := range coords {
			if i == 1 {
				tps[i] = nil // unmatched point
				continue
			}
			tps[i] = map[string]any{"location": []float64{100 + float64(i), 50}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "Ok", "tracepoints": tps})
	}))
	defer srv.Close()
	m, err := NewOSRMMatcher(config.MapMatchingConfig{Enabled: true, Provider: "osrm", URL: srv.URL}, testPolicy)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var ps []contracts.Position
	for i := 0; i < 150; i++ {
		ps = append(ps, contracts.Position{ID: int64(i), Latitude: 1, Longitude: 2, FixTime: base.Add(time.Duration(i) * time.Second), Attributes: map[string]any{"k": 1}})
	}
	out, err := m.MatchPositions(context.Background(), ps)
	if err != nil || len(out) != 150 || requests.Load() != 2 {
		t.Fatalf("match: %v len=%d requests=%d", err, len(out), requests.Load())
	}
	if out[0].Attributes["matched"] != "osrm" || out[0].Attributes["rawLatitude"] != 1.0 || out[0].Longitude != 100 || out[0].Latitude != 50 {
		t.Fatalf("provenance: %+v", out[0])
	}
	if _, ok := out[1].Attributes["matched"]; ok || out[1].Latitude != 1 {
		t.Fatalf("unmatched point changed: %+v", out[1])
	}
	if ps[0].Latitude != 1 || ps[0].Attributes["matched"] != nil {
		t.Fatal("input mutated")
	}
	if mm, err := NewOSRMMatcher(config.MapMatchingConfig{}, testPolicy); mm != nil || err != nil {
		t.Fatal("disabled matcher must be nil")
	}
	if _, err := NewOSRMMatcher(config.MapMatchingConfig{Enabled: true, URL: srv.URL}, egress.Policy{}); !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("ssrf: %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":"InvalidInput","message":"bad"}`)
	}))
	defer bad.Close()
	mb, _ := NewOSRMMatcher(config.MapMatchingConfig{Enabled: true, URL: bad.URL}, testPolicy)
	if _, err := mb.MatchPositions(context.Background(), ps[:3]); err == nil {
		t.Fatal("osrm error accepted")
	}
}

type fakeReader struct {
	contracts.PositionReader
	mu      sync.Mutex
	prev    *contracts.Position
	updated map[int64]string
}

func (f *fakeReader) Previous(context.Context, uuid.UUID, uuid.UUID, time.Time) (*contracts.Position, error) {
	return f.prev, nil
}
func (f *fakeReader) UpdateAddress(_ context.Context, _ uuid.UUID, id int64, _ time.Time, a string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updated[id] = a
	return nil
}

func envelope(t *testing.T, tenant uuid.UUID, pc contracts.PositionCreated) eventbus.Envelope {
	e, err := eventbus.New(contracts.TopicPositionCreated, 1, tenant, time.Now(), pc)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestGeocodingConsumer(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	reader := &fakeReader{updated: map[int64]string{}}
	cfg := geocoderCfg(srv.URL)
	cfg.ReuseDistance = 50
	m := New(Deps{Positions: reader, Egress: testPolicy, Geocoder: cfg})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	cs := m.Consumers()
	if len(cs) != 1 || cs[0].Topics[0] != contracts.TopicPositionCreated {
		t.Fatalf("consumers: %+v", cs)
	}
	tenant := uuid.New()
	h := cs[0].Handler
	p := contracts.Position{ID: 1, TenantID: tenant, DeviceID: uuid.New(), Valid: true, Latitude: 1, Longitude: 1, Distance: 500}
	if err := h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: true})); err != nil {
		t.Fatal(err)
	}
	if reader.updated[1] == "" {
		t.Fatal("address not stored")
	}
	// not latest / invalid → skipped
	p.ID = 2
	_ = h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: false}))
	p.ID, p.Valid = 3, false
	_ = h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: true}))
	if reader.updated[2] != "" || reader.updated[3] != "" {
		t.Fatal("skipped positions geocoded")
	}
	// reuse distance: previous address reused without a provider call
	addr := "Reused St"
	reader.prev = &contracts.Position{Address: &addr}
	hits := srv.hits.Load()
	p.ID, p.Valid, p.Distance, p.Latitude = 4, true, 10, 40
	_ = h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: true}))
	if reader.updated[4] != addr || srv.hits.Load() != hits {
		t.Fatalf("reuse: %q", reader.updated[4])
	}
	// provider failure never fails the event (no backlog)
	srv.code.Store(500)
	reader.prev = nil
	p.ID, p.Latitude = 5, 60
	if err := h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: true})); err != nil {
		t.Fatalf("provider failure returned: %v", err)
	}
	// tenant mismatch is permanent
	err := h(context.Background(), envelope(t, uuid.New(), contracts.PositionCreated{Position: p, Latest: true}))
	var perm outbox.PermanentError
	if !errors.As(err, &perm) {
		t.Fatalf("tenant mismatch: %v", err)
	}
	cfg.IgnorePositions = true
	if len(New(Deps{Positions: reader, Egress: testPolicy, Geocoder: cfg}).Consumers()) != 0 {
		t.Fatal("ignorePositions must disable the consumer")
	}
}

func TestGeocodeHandler(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	cfg := geocoderCfg(srv.URL)
	m := New(Deps{Egress: testPolicy, Geocoder: cfg})
	p := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleViewer, Language: "fr"}
	call := func(target string, withPrincipal bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		if withPrincipal {
			r = r.WithContext(auth.WithPrincipal(r.Context(), p))
		}
		w := httptest.NewRecorder()
		m.handleGeocode(w, r)
		return w
	}
	if w := call("/location/geocode?lat=1&lon=2", false); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	for _, q := range []string{"lat=91&lon=0", "lat=x&lon=0", "lat=1", "lat=1&lon=2&lang=%3Cscript%3E"} {
		if w := call("/location/geocode?"+q, true); w.Code != 422 {
			t.Fatalf("%s: %d", q, w.Code)
		}
	}
	w := call("/location/geocode?lat=1&lon=2", true)
	var resp GeocodeResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Address == "" || resp.Provider != "nominatim" || resp.Language != "fr" {
		t.Fatalf("geocode: %d %s", w.Code, w.Body)
	}
	if srv.lastReq().URL.Query().Get("accept-language") != "fr" {
		t.Fatal("user language not used")
	}
	cfg.Enabled = false
	md := New(Deps{Egress: testPolicy, Geocoder: cfg})
	r := httptest.NewRequest("GET", "/location/geocode?lat=1&lon=2", nil).WithContext(auth.WithPrincipal(context.Background(), p))
	rec := httptest.NewRecorder()
	md.handleGeocode(rec, r)
	if rec.Code != 503 {
		t.Fatalf("disabled: %d", rec.Code)
	}
	srv.code.Store(500)
	if w := call("/location/geocode?lat=5&lon=5", true); w.Code != 503 {
		t.Fatalf("provider down: %d", w.Code)
	}
	bad := New(Deps{Egress: testPolicy, Geocoder: config.GeocoderConfig{Enabled: true, Provider: "bogus"}})
	if err := bad.Start(context.Background()); err == nil {
		t.Fatal("invalid provider config must fail Start")
	}
}
