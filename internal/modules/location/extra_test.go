package location

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/protocol"
)

// TC-22-001: remaining upstream geocoders, end to end over HTTP.
func TestExtraProvidersOverHTTP(t *testing.T) {
	cases := []struct {
		provider, body, want, pathOrQuery string
	}{
		{"gisgraphy", `{"result":[{"streetName":"Rue X","city":"Paris","state":"IDF","countryCode":"FR","formatedFull":"Rue X, Paris"}]}`,
			"Rue X, Paris, IDF, FR", "lng=2.350000"},
		{"ban", `{"features":[{"properties":{"label":"8 Bd du Port","housenumber":"8","street":"Bd du Port","city":"Amiens","postcode":"80000"}}]}`,
			"8 Bd du Port, Amiens, FR", "lon=2.350000"},
		{"geocodefarm", `{"RESULTS":{"result":{"0":{"formatted_address":"F","house_number":"1","street_name":"Main","locality":"Town","admin_1":"ST","country":"US","postal_code":"1"}}}}`,
			"1 Main, Town, ST, US", "lat=48.850000"},
		{"geocodexyz", `{"stnumber":"5","staddress":"High St","city":"Leeds","region":"England","prov":"GB","postal":"LS1"}`,
			"5 High St, Leeds, England, GB", "geoit=JSON"},
		{"mapmyindia", `{"results":[{"formatted_address":"F","house_number":"","house_name":"Tower A","street":"MG Road","locality":"","sublocality":"Indiranagar","city":"","village":"Bengaluru","district":"Bangalore","state":"Karnataka","pincode":"560038"}]}`,
			"Tower A MG Road, Bengaluru, Karnataka", "/k/rev_geocode"},
		{"autonavi", `{"status":"1","regeocode":{"formatted_address":"F","addressComponent":{"building":{"name":[]},"streetNumber":{"street":"Jianguo Rd"},"township":"T","district":"Chaoyang","city":"Beijing","province":"Beijing","country":"China"},"pois":[{"name":"Mall"}]}}`,
			"Mall Jianguo Rd, Beijing, Beijing, China", "extensions=all"},
		{"baidu", `{"status":0,"result":{"formatted_address":"F","pois":[{"name":"Poi"}],"addressComponent":{"street":"S","town":"T","district":"D","city":"C","province":"P","country":"CN"}}}`,
			"Poi S, C, P, CN", "coordtype=gcj02ll"},
		{"tencent", `{"status":0,"result":{"address":"F","pois":[{"title":"Poi"}],"address_component":{"street":"S","district":"D","city":"C","province":"P","nation":"China"},"address_reference":{"town":{"title":"T"}}}}`,
			"Poi S, C, P, China", "get_poi=1"},
		{"mygeocode", `{"result":{"formatted":"F","components":{"house_number":"9","road":"R","city":"C","state":"S","postcode":"1","country_code":"de"}}}`,
			"9 R, C, S, DE", "lon=2.350000"},
		{"factual", `{"response":{"data":{"street_number":{"name":"1"},"street_name":{"name":"R"},"locality":{"name":"C"},"region":{"name":"S"},"country":{"name":"US"}}}}`,
			"1 R, C, S, US", "KEY=k"},
	}
	for _, c := range cases {
		var mu sync.Mutex
		var got string
		body := c.body
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			got = r.URL.Path + "?" + r.URL.RawQuery
			mu.Unlock()
			_, _ = io.WriteString(w, body)
		}))
		cfg := geocoderCfg(srv.URL)
		cfg.Provider, cfg.Key = c.provider, config.SecretRef{Value: "k"}
		g, err := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
		if err != nil {
			t.Fatalf("%s: %v", c.provider, err)
		}
		a, err := g.Reverse(context.Background(), 48.85, 2.35, "")
		mu.Lock()
		q := got
		mu.Unlock()
		srv.Close()
		if err != nil || a != c.want || !strings.Contains(q, c.pathOrQuery) {
			t.Fatalf("%s: %q %v (request %s)", c.provider, a, err, q)
		}
	}
	// error messages are surfaced (upstream parseError)
	if _, msg, _ := parseAutoNavi([]byte(`{"status":"0","info":"INVALID_USER_KEY"}`)); msg != "INVALID_USER_KEY" {
		t.Fatalf("autonavi error: %q", msg)
	}
	if _, msg, _ := parseBaidu([]byte(`{"status":101,"message":"AK missing"}`)); msg != "AK missing" {
		t.Fatalf("baidu error: %q", msg)
	}
	for name, s := range UpstreamInventory {
		if !strings.HasPrefix(s, "implemented") {
			t.Fatalf("%s still %q", name, s)
		}
		if _, ok := providers[name]; !ok {
			t.Fatalf("%s in inventory but not registered", name)
		}
	}
}

func TestPlusCodesAndGCJ02(t *testing.T) {
	// reference vectors from the Open Location Code test data
	for _, v := range []struct {
		lat, lon float64
		code     string
	}{
		{47.365590, 8.524997, "8FVC9G8F+6X"},
		{20.3700625, 2.7821875, "7FG49QCJ+2V"},
		{-41.2730625, 174.7859063, "4VCPPQGP+Q9"},
		{90, 1, "CFX3X2X2+X2"},
	} {
		if got := PlusCode(v.lat, v.lon); got != v.code {
			t.Fatalf("PlusCode(%v,%v) = %s want %s", v.lat, v.lon, got, v.code)
		}
	}
	cfg := geocoderCfg("")
	cfg.Provider = "pluscodes"
	g, err := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if a, err := g.Reverse(context.Background(), 47.365590, 8.524997, ""); err != nil || a != "8FVC9G8F+6X" {
		t.Fatalf("pluscodes geocoder: %q %v", a, err)
	}
	// GCJ-02 shifts Beijing by several hundred metres (upstream CoordinateUtil)
	lat, lon := WGS84ToGCJ02(39.9042, 116.4074)
	if math.Abs(lat-39.9056) > 0.001 || math.Abs(lon-116.4136) > 0.001 {
		t.Fatalf("gcj02: %v %v", lat, lon)
	}
}

func TestCachePrecisionConfig(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	cfg := geocoderCfg(srv.URL)
	cfg.CachePrecision = 2 // ≈1.1 km cells
	g, _ := NewGeocoder(cfg, testPolicy, GeocoderOptions{})
	_, _ = g.Reverse(context.Background(), 52.521, 13.401, "")
	_, _ = g.Reverse(context.Background(), 52.518, 13.404, "")
	if srv.hits.Load() != 1 || g.cacheKey(52.521, 13.401, "en") != "nominatim|en|52.52,13.40" {
		t.Fatalf("cache precision: hits=%d key=%s", srv.hits.Load(), g.cacheKey(52.521, 13.401, "en"))
	}
}

func TestGeolocationRequireWifiAndRateLimit(t *testing.T) {
	loc := &fakeLocator{}
	cells := &protocol.Network{CellTowers: []protocol.CellTower{{MCC: 1, MNC: 1, LAC: 1, CellID: 1}}}
	e := NewGeolocationEnricher(config.GeolocationConfig{Enabled: true, ProcessInvalid: true, RequireWifi: true}, loc, nil, nil)
	p := &contracts.Position{Network: cells, Attributes: map[string]any{}}
	_ = e.Enrich(context.Background(), contracts.DeviceRef{}, nil, p)
	if loc.calls != 0 || p.Valid {
		t.Fatal("requireWifi: cell-only network geolocated")
	}
	wifi := &protocol.Network{WifiPoints: []protocol.WifiAccessPoint{{MAC: "aa:bb:cc:dd:ee:ff"}}}
	p = &contracts.Position{Network: wifi, Attributes: map[string]any{}}
	if err := e.Enrich(context.Background(), contracts.DeviceRef{}, nil, p); err != nil || !p.Valid {
		t.Fatalf("requireWifi with wifi: %v", err)
	}
	rl := NewGeolocationEnricher(config.GeolocationConfig{Enabled: true, ProcessInvalid: true, RateLimit: 1}, loc, nil, nil)
	_ = rl.Enrich(context.Background(), contracts.DeviceRef{}, nil, &contracts.Position{Network: cells, Attributes: map[string]any{}})
	start := time.Now()
	err := rl.Enrich(context.Background(), contracts.DeviceRef{}, nil, &contracts.Position{Network: cells, Attributes: map[string]any{}})
	if !errors.Is(err, ErrRateLimited) || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("geolocation rate limit must fail fast: %v", err)
	}
}

func TestMatcherSendsKey(t *testing.T) {
	var mu sync.Mutex
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		key = r.URL.Query().Get("key")
		mu.Unlock()
		_, _ = io.WriteString(w, `{"code":"NoMatch"}`)
	}))
	defer srv.Close()
	m, err := NewOSRMMatcher(config.MapMatchingConfig{Enabled: true, URL: srv.URL, Key: config.SecretRef{Value: "mm-key"}}, testPolicy)
	if err != nil {
		t.Fatal(err)
	}
	ps := []contracts.Position{{Latitude: 1, Longitude: 1, FixTime: time.Unix(1, 0)}, {Latitude: 1, Longitude: 1.001, FixTime: time.Unix(2, 0)}}
	out, err := m.MatchPositions(context.Background(), ps)
	mu.Lock()
	got := key
	mu.Unlock()
	if err != nil || got != "mm-key" || out[0].Attributes["matched"] != nil {
		t.Fatalf("key/no match: %q %v", got, err)
	}
	dead, _ := NewOSRMMatcher(config.MapMatchingConfig{Enabled: true, URL: "http://127.0.0.1:1", Key: config.SecretRef{Value: "mm-key"}}, testPolicy)
	if _, err := dead.MatchPositions(context.Background(), ps); err == nil || strings.Contains(err.Error(), "mm-key") {
		t.Fatalf("key leaked: %v", err)
	}
}

// Outbox consumers run distinct partitions in parallel: the geocoding
// handler (LRU, breaker, limiter, DB-less cache) must be race free.
func TestGeocodingConsumerConcurrent(t *testing.T) {
	srv := newGeoServer(t, nominatimBody)
	reader := &fakeReader{updated: map[int64]string{}}
	m := New(Deps{Positions: reader, Egress: testPolicy, Geocoder: geocoderCfg(srv.URL)})
	h := m.Consumers()[0].Handler
	tenant := contracts.Position{}.TenantID
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := contracts.Position{ID: int64(i + 1), Valid: true, Latitude: float64(i%4) + 0.5, Longitude: 1}
			_ = h(context.Background(), envelope(t, tenant, contracts.PositionCreated{Position: p, Latest: true}))
		}(i)
	}
	wg.Wait()
	reader.mu.Lock()
	defer reader.mu.Unlock()
	if len(reader.updated) != 32 {
		t.Fatalf("updated %d", len(reader.updated))
	}
}
