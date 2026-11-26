package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/gt06"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func TestTrackDeterministicInsideTangerangSelatan(t *testing.T) {
	o := GenOptions{Seed: 42, End: now, Duration: 24 * time.Hour}
	for i, d := range Devices {
		a, b := Track(d, i, o), Track(d, i, o)
		if len(a) < 200 || len(a) != len(b) {
			t.Fatalf("%s: %d/%d points", d.Name, len(a), len(b))
		}
		moving := 0
		for j, p := range a {
			if p != b[j] {
				t.Fatalf("%s: not deterministic at %d", d.Name, j)
			}
			if !TangerangSelatan.Contains(p.Lat, p.Lon) {
				t.Fatalf("%s: point %d outside area: %v,%v", d.Name, j, p.Lat, p.Lon)
			}
			if j > 0 && !p.Time.After(a[j-1].Time) {
				t.Fatalf("%s: time not increasing at %d", d.Name, j)
			}
			if p.SpeedKmh < 0 || p.SpeedKmh > 80 || p.Course < 0 || p.Course >= 360 {
				t.Fatalf("%s: implausible %+v", d.Name, p)
			}
			if p.SpeedKmh > 0 {
				moving++
				if !p.Ignition {
					t.Fatalf("moving without ignition: %+v", p)
				}
			}
			if j > 0 { // no teleporting: <= 80 km/h * 60 s + slack
				if dist := haversine(a[j-1].Lat, a[j-1].Lon, p.Lat, p.Lon); dist > 1500 {
					t.Fatalf("%s: jump of %.0f m at %d", d.Name, dist, j)
				}
			}
		}
		if moving == 0 || moving == len(a) {
			t.Fatalf("%s: no drive/park alternation (%d of %d moving)", d.Name, moving, len(a))
		}
		if a[len(a)-1].Time.After(now) || a[0].Time.Before(now.Add(-24*time.Hour)) {
			t.Fatalf("%s: time window", d.Name)
		}
	}
	if Track(Devices[0], 0, GenOptions{Seed: 1, End: now, Duration: time.Hour})[3] == Track(Devices[0], 0, GenOptions{Seed: 2, End: now, Duration: time.Hour})[3] {
		t.Fatal("seed has no effect")
	}
}

func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	r := math.Pi / 180
	dlat, dlon := (lat2-lat1)*r, (lon2-lon1)*r
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Sin(dlon/2)*math.Sin(dlon/2)
	return 2 * earthRadius * math.Asin(math.Sqrt(a))
}

func TestDemoDataIsSyntheticAndUnique(t *testing.T) {
	seen := map[string]bool{}
	groups := map[string]bool{}
	for _, g := range Groups {
		groups[g.Name] = true
		if g.Parent != "" && !groups[g.Parent] {
			t.Fatalf("group %s listed before its parent", g.Name)
		}
	}
	for _, d := range Devices {
		if len(d.UniqueID) != 15 || !strings.HasPrefix(d.UniqueID, "990000") || seen[d.UniqueID] {
			t.Fatalf("identifier %q must be a unique synthetic 15-digit id", d.UniqueID)
		}
		seen[d.UniqueID] = true
		if !groups[d.Group] || !TangerangSelatan.Contains(d.Anchor[0], d.Anchor[1]) {
			t.Fatalf("device %s: group/anchor", d.Name)
		}
	}
}

// The frames must decode with the real GT06 adapter (protocols/gt06).
func TestGT06FramesDecode(t *testing.T) {
	a := gt06.New()
	s := protocol.NewSession("gt06", protocol.TCP, nil)
	if s.Options == nil {
		s.Options = map[string]string{}
	}
	s.Options["checksum"] = "true" // verify CRC16-X25 too
	login, err := LoginFrame("990000000000011", 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := a.Frame(login, s); err != nil || n != len(login) {
		t.Fatalf("login frame length: %d %v", n, err)
	}
	res, err := a.Decode(login, s)
	if err != nil || res.Identify != "990000000000011" {
		t.Fatalf("login decode: %+v %v", res, err)
	}
	s.UniqueID = res.Identify // the gateway binds the session on login
	p := Point{Time: time.Date(2026, 11, 25, 7, 30, 15, 0, time.UTC), Lat: -6.301512, Lon: 106.652734, SpeedKmh: 42, Course: 271, Ignition: true}
	frame := LocationFrame(p, 7)
	if n, err := a.Frame(frame, s); err != nil || n != len(frame) {
		t.Fatalf("location frame length: %d %v", n, err)
	}
	res, err = a.Decode(frame, s)
	if err != nil || len(res.Positions) != 1 {
		t.Fatalf("location decode: %+v %v", res, err)
	}
	got := res.Positions[0]
	if !got.Valid || !got.FixTime.Equal(p.Time) || math.Abs(got.Latitude-p.Lat) > 1e-5 || math.Abs(got.Longitude-p.Lon) > 1e-5 ||
		got.Course != 271 || math.Abs(got.Speed-42/3.6) > 0.01 || got.Attributes[protocol.KeyIgnition] != true {
		t.Fatalf("decoded %+v (attrs %v)", got, got.Attributes)
	}
	if _, err := LoginFrame("12ab", 1); err == nil {
		t.Fatal("non-numeric identifier accepted")
	}
	if _, err := LoginFrame("12345678901234567", 1); err == nil {
		t.Fatal("too long identifier accepted")
	}
}

// fakeAPI is a minimal native-API double enforcing CSRF and session.
type fakeAPI struct {
	mu        sync.Mutex
	setupDone bool
	groups    []map[string]any
	devices   []map[string]any
	csrfFails int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	authed := func() bool {
		c, err := r.Cookie("tc_session")
		return err == nil && c.Value == "ok"
	}
	if r.Method != http.MethodGet && r.URL.Path != "/api/v1/setup" && r.URL.Path != "/api/v1/session" && r.Header.Get("X-CSRF-Token") != "csrf-1" {
		f.csrfFails++
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"csrf_failed","message":"missing"}}`))
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	switch {
	case r.URL.Path == "/api/v1/server/info":
		_ = json.NewEncoder(w).Encode(map[string]any{"setupRequired": !f.setupDone})
	case r.URL.Path == "/api/v1/setup":
		if in["setupToken"] != "tok" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"forbidden","message":"invalid setup token"}}`))
			return
		}
		f.setupDone = true
		w.WriteHeader(http.StatusCreated)
	case r.URL.Path == "/api/v1/session":
		if in["password"] != "correct horse battery" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "tc_session", Value: "ok", Path: "/"})
		_ = json.NewEncoder(w).Encode(map[string]any{"csrfToken": "csrf-1"})
	case !authed():
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/api/v1/groups" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"items": f.groups})
	case r.URL.Path == "/api/v1/groups":
		in["id"] = "g-" + in["name"].(string)
		f.groups = append(f.groups, in)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(in)
	case r.URL.Path == "/api/v1/devices" && r.Method == http.MethodGet:
		var items []map[string]any
		for _, d := range f.devices {
			if d["uniqueId"] == r.URL.Query().Get("uniqueId") {
				items = append(items, d)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	case r.URL.Path == "/api/v1/devices":
		in["id"] = "d-" + in["uniqueId"].(string)
		f.devices = append(f.devices, in)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(in)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type gt06Sink struct {
	mu     sync.Mutex
	frames map[string]int // uniqueId → location frames
	ln     net.Listener
}

func newSink(t *testing.T) *gt06Sink {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &gt06Sink{frames: map[string]int{}, ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *gt06Sink) handle(c net.Conn) {
	defer c.Close()
	a := gt06.New()
	sess := protocol.NewSession("gt06", protocol.TCP, nil)
	var buf []byte
	tmp := make([]byte, 4096)
	id := ""
	for {
		n, err := c.Read(tmp)
		buf = append(buf, tmp[:n]...)
		for {
			fl, ferr := a.Frame(buf, sess)
			if ferr != nil {
				break
			}
			res, derr := a.Decode(buf[:fl], sess)
			buf = buf[fl:]
			if derr != nil {
				continue
			}
			if res.Identify != "" {
				id = res.Identify
				sess.UniqueID = id
				_, _ = c.Write([]byte{0x78, 0x78, 0x05, 0x01, 0x00, 0x01, 0xd9, 0xdc, 0x0d, 0x0a})
			}
			s.mu.Lock()
			s.frames[id] += len(res.Positions)
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func TestRunSeedsThroughAPIAndGT06(t *testing.T) {
	api := &fakeAPI{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	sink := newSink(t)
	var logs bytes.Buffer
	o := options{server: srv.URL, gt06: sink.ln.Addr().String(), email: "admin@demo.trackcore.local", name: "Admin",
		tenant: "Demo", password: "correct horse battery", setupToken: "tok", hours: 2, seed: 7, positions: true}
	if err := run(context.Background(), o, now, log.New(&logs, "", 0)); err != nil {
		t.Fatalf("run: %v\n%s", err, logs.String())
	}
	if !api.setupDone || len(api.groups) != 3 || len(api.devices) != len(Devices) {
		t.Fatalf("seeded setup=%v groups=%d devices=%d", api.setupDone, len(api.groups), len(api.devices))
	}
	for _, g := range api.groups {
		if g["name"] == "Logistics" && g["parentId"] != "g-Tangerang Selatan" {
			t.Fatalf("nested group parent: %v", g)
		}
	}
	for _, d := range api.devices {
		if d["groupId"] == nil || d["category"] == "" {
			t.Fatalf("device payload %v", d)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		sink.mu.Lock()
		total, perDevice := 0, len(sink.frames)
		for _, n := range sink.frames {
			total += n
		}
		sink.mu.Unlock()
		want := 0
		for i, d := range Devices {
			want += len(Track(d, i, genOptions(o, now)))
		}
		if total == want && perDevice == len(Devices) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("gt06 sink received %d positions for %d devices, want %d", total, perDevice, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// idempotent re-run: nothing new created, no setup needed
	o.positions = false
	if err := run(context.Background(), o, now, log.New(io.Discard, "", 0)); err != nil {
		t.Fatal(err)
	}
	if len(api.groups) != 3 || len(api.devices) != len(Devices) || api.csrfFails != 0 {
		t.Fatalf("rerun duplicated data: groups=%d devices=%d csrfFails=%d", len(api.groups), len(api.devices), api.csrfFails)
	}
}

func TestRunFailures(t *testing.T) {
	api := &fakeAPI{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	base := options{server: srv.URL, gt06: "127.0.0.1:1", email: "a@b.c", password: "correct horse battery", hours: 1, positions: false}
	noToken := base
	if err := run(context.Background(), noToken, now, log.New(io.Discard, "", 0)); err == nil || !strings.Contains(err.Error(), "TRACKCORE_SETUP_TOKEN") {
		t.Fatalf("missing setup token: %v", err)
	}
	badToken := base
	badToken.setupToken = "wrong"
	if err := run(context.Background(), badToken, now, log.New(io.Discard, "", 0)); err == nil || !strings.Contains(err.Error(), "invalid setup token") {
		t.Fatalf("bad setup token: %v", err)
	}
	api.setupDone = true
	badPw := base
	badPw.password = "wrong password!"
	if err := run(context.Background(), badPw, now, log.New(io.Discard, "", 0)); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("bad password: %v", err)
	}
	noGT06 := base
	noGT06.positions = true
	if err := run(context.Background(), noGT06, now, log.New(io.Discard, "", 0)); err == nil || !strings.Contains(err.Error(), "protocols.gt06") {
		t.Fatalf("unreachable gt06: %v", err)
	}
	if _, err := NewClient("ftp://x", time.Second); err == nil {
		t.Fatal("invalid server URL accepted")
	}
}

func TestFlagsAndCSV(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	if _, err := parseFlags(nil, getenv); err == nil || !strings.Contains(err.Error(), "TRACKCORE_SEED_ADMIN_PASSWORD") {
		t.Fatalf("missing password: %v", err)
	}
	env["TRACKCORE_SEED_ADMIN_PASSWORD"] = "short"
	if _, err := parseFlags(nil, getenv); err == nil {
		t.Fatal("short password accepted")
	}
	env["TRACKCORE_SEED_ADMIN_PASSWORD"] = "a-long-enough-password"
	env["TRACKCORE_SEED_SERVER"] = "http://seed.local:9000"
	o, err := parseFlags([]string{"-hours", "3", "-seed", "5"}, getenv)
	if err != nil || o.server != "http://seed.local:9000" || o.hours != 3 || o.seed != 5 || o.password != "a-long-enough-password" {
		t.Fatalf("flags: %+v %v", o, err)
	}
	if _, err := parseFlags([]string{"-hours", "0"}, getenv); err == nil {
		t.Fatal("hours 0 accepted")
	}
	o, err = parseFlags([]string{"-csv", "-hours", "1"}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("csv mode needs no password: %v", err)
	}
	var buf bytes.Buffer
	if err := writeCSV(&buf, o, now); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(rows) < 1+len(Devices)*10 || rows[0][0] != "uniqueId" {
		t.Fatalf("csv rows %d %v", len(rows), err)
	}
}
