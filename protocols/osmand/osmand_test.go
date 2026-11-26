package osmand

import (
	"bytes"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/osmand"

func TestManifestValid(t *testing.T) {
	if err := registry.Validate(New().Manifest(), false, true); err != nil {
		t.Fatal(err)
	}
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.HTTPAdapter(ID); !ok {
		t.Fatal("not registered as HTTP adapter")
	}
}

func TestFixtures(t *testing.T) { protocoltest.RunFixtures(t, New(), fixtures) }

func TestUpstreamInSync(t *testing.T) {
	upstream.CheckInSync(t, upstream.Options{TestClass: "OsmAndProtocolDecoderTest", Protocol: ID}, fixtures)
}

// FuzzOsmAnd fuzzes the raw query string, content type and body. It builds
// requests directly (no URL parsing) so malformed escapes reach the decoder;
// protocoltest.FuzzHTTPAdapter panics inside httptest.NewRequest for such
// targets (reported SDK issue).
func FuzzOsmAnd(f *testing.F) {
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		f.Fatal(err)
	}
	for _, fl := range files {
		for _, st := range fl.Steps {
			if st.HTTP == nil {
				continue
			}
			q := ""
			if i := strings.IndexByte(st.HTTP.URL, '?'); i >= 0 {
				q = st.HTTP.URL[i+1:]
			}
			f.Add(q, st.HTTP.Headers["Content-Type"], []byte(st.HTTP.Body))
		}
	}
	f.Add("a=%", "", []byte{})
	a := New()
	f.Fuzz(func(t *testing.T, query, contentType string, body []byte) {
		if len(body) > 2*MaxBody {
			body = body[:2*MaxBody]
		}
		req := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: "/", RawQuery: query},
			Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}
		req.Header.Set("Content-Type", contentType)
		s := session()
		res, err := a.DecodeHTTP(req, s)
		if err == nil {
			if res == nil || len(res.Positions) != 1 || res.Identify == "" {
				t.Fatalf("success without identified position: %+v", res)
			}
		}
		rec := httptest.NewRecorder()
		a.RespondHTTP(rec, res, err)
		if rec.Code != 200 && rec.Code != 400 && rec.Code != 413 {
			t.Fatalf("unexpected status %d for %v", rec.Code, err)
		}
	})
}

func session() *protocol.Session {
	s := protocol.NewSession(ID, protocol.HTTP, nil)
	s.Now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	return s
}

func TestOversizeBody(t *testing.T) {
	a := New()
	body := bytes.Repeat([]byte("a"), MaxBody+1)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	_, err := a.DecodeHTTP(req, session())
	if !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected too large, got %v", err)
	}
	// unknown length (chunked) is bounded too
	req = httptest.NewRequest(http.MethodPost, "/", struct{ *bytes.Reader }{bytes.NewReader(body)})
	req.ContentLength = -1
	if _, err := a.DecodeHTTP(req, session()); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("chunked: %v", err)
	}
	rec := httptest.NewRecorder()
	a.RespondHTTP(rec, nil, err)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestRespondStatuses(t *testing.T) {
	a := New()
	cases := []struct {
		err  error
		want int
	}{
		{nil, 200},
		{protocol.ErrNotIdentified, 400},
		{errors.New("unknown device: " + protocol.ErrNotIdentified.Error()), 503},
		{errors.Join(protocol.ErrNotIdentified, errors.New("unknown device")), 400},
		{protocol.ErrInvalidFrame, 400},
		{protocol.ErrFrameTooLarge, 413},
		{errors.New("ingest: database unavailable"), 503},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		a.RespondHTTP(rec, &protocol.Result{}, c.err)
		if rec.Code != c.want || rec.Body.Len() != 0 {
			t.Errorf("%v: status %d want %d", c.err, rec.Code, c.want)
		}
	}
}

func TestLocalTimestampTimezone(t *testing.T) {
	s := session()
	s.Options = map[string]string{"timezone": "Asia/Jakarta"}
	req := httptest.NewRequest(http.MethodGet, "/?id=1&lat=1&lon=1&timestamp=2014-06-04+09%3A10%3A11", nil)
	res, err := New().DecodeHTTP(req, s)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2014, 6, 4, 2, 10, 11, 0, time.UTC); !res.Positions[0].FixTime.Equal(want) {
		t.Fatalf("fixTime %v", res.Positions[0].FixTime)
	}
}

func TestDefaultTimeAndMinAccuracy(t *testing.T) {
	s := session()
	res, err := New().DecodeHTTP(httptest.NewRequest(http.MethodGet, "/?id=1&lat=1&lon=1", nil), s)
	if err != nil || !res.Positions[0].FixTime.Equal(s.Time()) {
		t.Fatalf("default time: %v %v", res, err)
	}
	s.Options = map[string]string{"minAccuracy": "3"}
	body := `{"device_id":"d","location":{"timestamp":"2026-01-01T00:00:00Z","coords":{"latitude":1,"longitude":2,"accuracy":5,"speed":-1,"heading":-1,"altitude":0}}}`
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err = New().DecodeHTTP(req, s)
	if err != nil || res.Positions[0].Accuracy != 5 || res.Positions[0].Speed != 0 || res.Positions[0].Course != 0 {
		t.Fatalf("minAccuracy: %+v %v", res, err)
	}
}

func TestParamLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("/?id=1")
	for i := 0; i < 3000; i++ {
		b.WriteString("&k")
		b.WriteString(strings.Repeat("x", i%7))
		b.WriteString("=1")
	}
	params, err := parseParams(b.String()[2:])
	if err != nil || len(params) > maxParams {
		t.Fatalf("params %d %v", len(params), err)
	}
}

func TestQueryStringDecoderEdgeCases(t *testing.T) {
	params, err := parseParams("=a&b&&c=1=2&d=%41%2b+")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	var order []string
	for _, p := range params {
		got[p.key] = p.values
		order = append(order, p.key)
	}
	if strings.Join(order, ",") != "a,b,c,d" || got["b"][0] != "" || got["c"][0] != "1=2" || got["d"][0] != "A+ " {
		t.Fatalf("parsed %v %v", order, got)
	}
	if _, err := parseParams("a=%4"); err == nil {
		t.Fatal("unterminated escape accepted")
	}
}

func TestSimRoundTrip(t *testing.T) {
	a := New()
	smp := protocol.Sample{Time: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC), Latitude: -6.2884, Longitude: 106.718,
		Altitude: 42, Speed: 12.5, Course: 271, Satellites: 8, Valid: true, Ignition: true, Battery: 4.1, Power: 12.6,
		Odometer: 1000, Fuel: 55, Temperature: 21.5, Alarm: protocol.AlarmSOS, MCC: 510, MNC: 10, LAC: 100, CellID: 2000}
	method, target, ct, body, err := a.SimRequest("sim-1", smp)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	res, err := a.DecodeHTTP(req, session())
	if err != nil || res.Identify != "sim-1" || len(res.Positions) != 1 {
		t.Fatalf("decode %+v %v", res, err)
	}
	p := res.Positions[0]
	if !p.FixTime.Equal(smp.Time) || p.Latitude != smp.Latitude || p.Longitude != smp.Longitude || math.Abs(p.Speed-smp.Speed) > 1e-9 ||
		p.Course != 271 || p.Altitude != 42 || !p.Valid {
		t.Fatalf("position %+v", p)
	}
	want := map[string]any{protocol.KeyIgnition: true, protocol.KeyBattery: 4.1, protocol.KeyPower: 12.6, protocol.KeyOdometer: 1000.0,
		protocol.KeyFuelLevel: 55.0, "temp1": 21.5, protocol.KeyAlarm: protocol.AlarmSOS, protocol.KeySatellites: 8.0}
	for k, v := range want {
		if p.Attributes[k] != v {
			t.Errorf("%s: %#v want %#v", k, p.Attributes[k], v)
		}
	}
	if p.Network == nil || len(p.Network.CellTowers) != 1 || p.Network.CellTowers[0].CellID != 2000 {
		t.Fatalf("network %+v", p.Network)
	}
	if _, _, _, _, err := a.SimRequest("", smp); err == nil {
		t.Fatal("empty id accepted")
	}
}
