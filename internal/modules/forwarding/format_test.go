package forwarding

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/httpx"
)

// TestFormatURLUpstreamVector ports
// src/test/java/org/traccar/forward/PositionForwarderUrlTest.java@45ae7321.
func TestFormatURLUpstreamVector(t *testing.T) {
	fix := time.Date(2016, 1, 1, 1, 2, 3, 0, time.UTC)
	pd := PositionData{
		Position: contracts.Position{FixTime: fix, DeviceTime: fix, Valid: true, Latitude: 20, Longitude: 30},
		Device:   contracts.DeviceInfo{LegacyID: 1, Name: "test", UniqueID: "123456789012345", Status: contracts.StatusOnline},
	}
	got, err := FormatURL("http://localhost/?fixTime={fixTime}&gprmc={gprmc}&name={name}", pd)
	if err != nil {
		t.Fatal(err)
	}
	want := "http://localhost/?fixTime=1451610123000&gprmc=$GPRMC,010203.000,A,2000.0000,N,03000.0000,E,0.00,0.00,010116,,*05&name=test"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestFormatURLAllPlaceholders(t *testing.T) {
	fix := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	addr := "Jl. Pahlawan Seribu, Tangerang Selatan"
	dev := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	pd := PositionData{
		Position: contracts.Position{DeviceID: dev, Protocol: "osmand", FixTime: fix, DeviceTime: fix.Add(-time.Second),
			ServerTime: fix.Add(time.Second), Valid: false, Latitude: -6.2884, Longitude: 106.718, Altitude: 12,
			Speed: 10, Course: 90.5, Accuracy: 0, Address: &addr, Attributes: map[string]any{"ignition": true}},
		Device: contracts.DeviceInfo{Name: "Truck #1 & co", UniqueID: "abc", Status: ""},
	}
	tmpl := "https://h/x?n={name}&u={uniqueId}&s={status}&d={deviceId}&du={deviceUuid}&p={protocol}&dt={deviceTime}" +
		"&ft={fixTime}&st={serverTime}&v={valid}&la={latitude}&lo={longitude}&al={altitude}&sp={speed}&c={course}" +
		"&ac={accuracy}&sc={statusCode}&a={address}&at={attributes}"
	got, err := FormatURL(tmpl, pd)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"n=Truck+%231+%26+co", "u=abc", "s=unknown", "d=" + dev.String(), "du=" + dev.String(), "p=osmand",
		"dt=" + ms(fix.Add(-time.Second)), "ft=" + ms(fix), "st=" + ms(fix.Add(time.Second)), "v=false", "la=-6.2884", "lo=106.718",
		"al=12.0", "sp=" + javaDouble(10*knotsPerMps), "c=90.5", "ac=0.0", "sc=0xF11C",
		"a=Jl.+Pahlawan+Seribu%2C+Tangerang+Selatan", "at=%7B%22ignition%22%3Atrue%7D",
	} {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %s", part, got)
		}
	}
	// address placeholder is left untouched when the position has no address (upstream behaviour)
	pd.Position.Address = nil
	got, _ = FormatURL("x={address}", pd)
	if got != "x={address}" {
		t.Fatalf("address without value: %s", got)
	}
}

func ms(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

func TestStatusCodes(t *testing.T) {
	if c := statusCode(contracts.Position{Attributes: map[string]any{"alarm": "sos"}}); c != "0xF841" {
		t.Fatal(c)
	}
	if c := statusCode(contracts.Position{Speed: 0.2}); c != "0xF020" {
		t.Fatal(c)
	}
	if c := statusCode(contracts.Position{Speed: 5}); c != "0xF11C" {
		t.Fatal(c)
	}
}

func TestGPRMCSouthWest(t *testing.T) {
	p := contracts.Position{FixTime: time.Date(2023, 12, 31, 23, 59, 58, 123e6, time.UTC), Latitude: -6.5, Longitude: -106.25, Speed: 1, Course: 180}
	s := GPRMC(p)
	if !strings.HasPrefix(s, "$GPRMC,235958.123,A,0630.0000,S,10615.0000,W,1.94,180.00,311223,,*") {
		t.Fatal(s)
	}
	var x byte
	body := s[1:strings.IndexByte(s, '*')]
	for i := 0; i < len(body); i++ {
		x ^= body[i]
	}
	if want := s[len(s)-2:]; want != strings.ToUpper(hex2(x)) {
		t.Fatalf("checksum %s vs %02X", want, x)
	}
}

func hex2(b byte) string { const h = "0123456789ABCDEF"; return string([]byte{h[b>>4], h[b&15]}) }

func TestJavaFormatting(t *testing.T) {
	cases := map[float64]string{0: "0.0", 20: "20.0", -6.2884: "-6.2884", 1e7: "1.0E7", 0.0001: "1.0E-4", 123456.5: "123456.5", 1.5e-5: "1.5E-5"}
	for in, want := range cases {
		if got := javaDouble(in); got != want {
			t.Errorf("javaDouble(%v)=%s want %s", in, got, want)
		}
	}
	if got := javaURLEncode("a b*c~é/"); got != "a+b*c%7E%C3%A9%2F" {
		t.Fatal(got)
	}
}

func TestSignVerify(t *testing.T) {
	now := time.Unix(1700000000, 0)
	h := Sign("0123456789abcdef", now, []byte(`{"a":1}`))
	if h != "t=1700000000,v1="+h[len("t=1700000000,v1="):] || len(h) != len("t=1700000000,v1=")+64 {
		t.Fatal(h)
	}
	if !Verify("0123456789abcdef", h, []byte(`{"a":1}`), now.Add(10*time.Second), time.Minute) {
		t.Fatal("valid signature rejected")
	}
	if Verify("0123456789abcdef", h, []byte(`{"a":2}`), now, time.Minute) {
		t.Fatal("tampered body accepted")
	}
	if Verify("wrong-secret-000000", h, []byte(`{"a":1}`), now, time.Minute) {
		t.Fatal("wrong secret accepted")
	}
	if Verify("0123456789abcdef", h, []byte(`{"a":1}`), now.Add(time.Hour), time.Minute) {
		t.Fatal("stale signature accepted")
	}
	if Verify("0123456789abcdef", "garbage", nil, now, time.Minute) {
		t.Fatal("garbage accepted")
	}
}

func TestParseHeaderLines(t *testing.T) {
	h, err := ParseHeaderLines("X-Api-Key: abc\r\nAuthorization: Token x:y\n\n")
	if err != nil || len(h) != 2 || h[1][1] != "Token x:y" {
		t.Fatalf("%v %v", h, err)
	}
	for _, bad := range []string{"novalue", "Host: evil", "Bad Name: x", "X-TrackCore-Signature: forged", ": v"} {
		if _, err := ParseHeaderLines(bad); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidateCombinationsAndSSRF(t *testing.T) {
	pol := egress.Policy{}
	base := func() *Forwarder {
		return &Forwarder{Name: "x", Type: TypeJSON, Data: DataPositions, URL: "https://example.com/hook",
			AuthType: AuthNone, TimeoutMs: 1000, MaxQueue: 10}
	}
	if err := validate(base(), pol); err != nil {
		t.Fatalf("valid: %v", err)
	}
	bad := map[string]func(f *Forwarder){
		"url+events":       func(f *Forwarder) { f.Type, f.Data = TypeURL, DataEvents },
		"tcp+positions":    func(f *Forwarder) { f.Type, f.Data, f.URL, f.Address = TypeTCP, DataPositions, "", "example.com:5000" },
		"bad type":         func(f *Forwarder) { f.Type = "kafka" },
		"ftp scheme":       func(f *Forwarder) { f.URL = "ftp://example.com/x" },
		"loopback":         func(f *Forwarder) { f.URL = "http://127.0.0.1:8080/x" },
		"metadata":         func(f *Forwarder) { f.URL = "http://169.254.169.254/latest/meta-data" },
		"private":          func(f *Forwarder) { f.URL = "http://10.1.2.3/x" },
		"localhost":        func(f *Forwarder) { f.URL = "http://localhost:{deviceId}/x" },
		"raw private":      func(f *Forwarder) { f.Type, f.Data, f.URL, f.Address = TypeTCP, DataRaw, "", "10.0.0.1:5000" },
		"raw udp loopback": func(f *Forwarder) { f.Type, f.Data, f.URL, f.Address = TypeUDP, DataRaw, "", "127.0.0.1:5000" },
		"raw bad port":     func(f *Forwarder) { f.Type, f.Data, f.URL, f.Address = TypeTCP, DataRaw, "", "example.com:0" },
		"raw with auth": func(f *Forwarder) {
			f.Type, f.Data, f.URL, f.Address, f.AuthType, f.AuthSecret = TypeTCP, DataRaw, "", "example.com:5000", AuthBearer, "t"
		},
		"basic no user":    func(f *Forwarder) { f.AuthType, f.AuthSecret = AuthBasic, "pw" },
		"bearer no token":  func(f *Forwarder) { f.AuthType = AuthBearer },
		"short signing":    func(f *Forwarder) { f.SigningSecret = "short" },
		"timeout":          func(f *Forwarder) { f.TimeoutMs = 10 },
		"queue":            func(f *Forwarder) { f.MaxQueue = 0 },
		"event types":      func(f *Forwarder) { f.EventTypes = []string{"alarm"} },
		"unknown evt":      func(f *Forwarder) { f.Data, f.EventTypes = DataEvents, []string{"nope"} },
		"secret with none": func(f *Forwarder) { f.AuthSecret = "x" },
		"header injection": func(f *Forwarder) { f.AuthType, f.AuthSecret = AuthHeader, "Host: internal" },
		"empty name":       func(f *Forwarder) { f.Name = "" },
	}
	for name, mut := range bad {
		f := base()
		mut(f)
		if err := validate(f, pol); !errors.Is(err, httpx.ErrValidation) {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	// an explicit allow list admits a private destination
	f := base()
	f.URL = "http://127.0.0.1:9/x"
	if err := validate(f, egress.Policy{AllowHosts: []string{"127.0.0.1"}}); err != nil {
		t.Fatalf("allow-listed: %v", err)
	}
}

func TestBackoffBounds(t *testing.T) {
	for a := 1; a < 30; a++ {
		d := Backoff(a, time.Second, time.Minute)
		if d < time.Second || d > time.Minute {
			t.Fatalf("attempt %d: %s", a, d)
		}
	}
	if d := Backoff(3, time.Second, time.Hour); d < 4*time.Second || d > 5*time.Second {
		t.Fatalf("attempt 3: %s", d)
	}
}

func TestRawHex(t *testing.T) {
	if h, ok := rawHex(map[string]any{"raw": "78780D01"}); !ok || h != "78780d01" {
		t.Fatal(h, ok)
	}
	for _, v := range []any{nil, "", "abc", "zz", 12} {
		if _, ok := rawHex(map[string]any{"raw": v}); ok {
			t.Errorf("%v accepted", v)
		}
	}
}
