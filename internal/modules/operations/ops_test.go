package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"gopkg.in/yaml.v3"

	"trackcore/internal/core/config"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/metrics"
	"trackcore/internal/core/module"
	"trackcore/internal/webassets"
)

// ------------------------------------------------------------------ logging (TC-30-007)

func TestLoggerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewLogger(config.LoggingConfig{Level: "debug", Format: "json"}, &buf, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	log.Info("connect postgres://app:s3cr3tPass@db:5432/trackcore failed",
		"password", "hunter2", "csrfToken", "abc123", "Authorization", "Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
		"dsn", "host=db password=topsecret", "err", errors.New("dial postgres://u:pw@h/db: refused"),
		"url", "https://api.example.com/x?api_key=KEY123&x=1", "header", "Basic dXNlcjpwYXNzd29yZA==",
		"empty", "", "passenger", "Alice", slog.Group("smtp", "password", "smtp-pw", "host", "mail"))
	out := buf.String()
	for _, leak := range []string{"s3cr3tPass", "hunter2", "abc123", "eyJhbGciOiJIUzI1NiJ9", "topsecret", ":pw@", "KEY123", "dXNlcjpwYXNzd29yZA", "smtp-pw"} {
		if strings.Contains(out, leak) {
			t.Fatalf("secret %q leaked: %s", leak, out)
		}
	}
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("not one JSON line: %v %s", err, out)
	}
	if rec["service"] != "trackcore" || rec["version"] != "1.2.3" || rec["level"] != "INFO" || rec["passenger"] != "Alice" {
		t.Fatalf("structured fields: %v", rec)
	}
	if !strings.Contains(rec["msg"].(string), "postgres://app:"+Redacted+"@db") {
		t.Fatalf("msg not redacted: %v", rec["msg"])
	}
	if smtp, _ := rec["smtp"].(map[string]any); smtp["password"] != Redacted || smtp["host"] != "mail" {
		t.Fatalf("group redaction: %v", rec["smtp"])
	}
}

func TestLoggerLevelsAndFormats(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewLogger(config.LoggingConfig{Level: "warn", Format: "text"}, &buf, "")
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hidden")
	log.Warn("shown", "token", "t0k3n")
	if strings.Contains(buf.String(), "hidden") || !strings.Contains(buf.String(), "level=WARN") ||
		strings.Contains(buf.String(), "t0k3n") || !strings.Contains(buf.String(), "version=dev") {
		t.Fatalf("text log: %q", buf.String())
	}
	if _, err := NewLogger(config.LoggingConfig{Level: "verbose"}, io.Discard, ""); err == nil {
		t.Fatal("invalid level accepted")
	}
	if _, err := NewLogger(config.LoggingConfig{Format: "xml"}, io.Discard, ""); err == nil {
		t.Fatal("invalid format accepted")
	}
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "": slog.LevelInfo, "WARNING": slog.LevelWarn, "error": slog.LevelError} {
		if got, err := ParseLevel(in); err != nil || got != want {
			t.Fatalf("ParseLevel(%q) = %v %v", in, got, err)
		}
	}
}

// ------------------------------------------------------------------ providers (TC-30-008)

func fullConfig() config.Config {
	c := config.Default()
	c.Geocoder.Enabled = true
	c.Geolocation.Enabled, c.Geolocation.URL = true, "https://location.example.net/v1/geolocate"
	c.MapMatching.Enabled, c.MapMatching.URL = true, "http://osrm:5000"
	c.Notifications.SMTP.Host, c.Notifications.SMTP.Port = "10.0.0.25", 25
	c.Notifications.Telegram.Token.Value = "secret-bot-token"
	c.OIDC.Enabled, c.OIDC.Issuer = true, "https://id.corp.internal/realms/x"
	c.Media.Storage, c.Media.S3Endpoint, c.Media.S3UseSSL = "s3", "minio:9000", false
	return c
}

func TestInventoryAndOfflineFindings(t *testing.T) {
	inv := Inventory(fullConfig())
	byName := map[string]Provider{}
	for _, p := range inv {
		byName[p.Name] = p
		if p.Degradation == "" || p.Offline == "" || p.Purpose == "" {
			t.Fatalf("%s: undocumented failure handling", p.Name)
		}
		if strings.Contains(p.Endpoint, "secret") {
			t.Fatalf("%s: endpoint carries a secret", p.Name)
		}
	}
	checks := map[string]string{"geocoder": "nominatim.openstreetmap.org:443", "geolocation": "location.example.net:443",
		"mapMatching": "osrm:5000", "smtp": "10.0.0.25:25", "telegram": "api.telegram.org:443",
		"oidc": "id.corp.internal:443", "s3": "minio:9000", "mapTiles": "https://tile.openstreetmap.org"}
	for name, ep := range checks {
		if p := byName[name]; !p.Enabled || p.Endpoint != ep {
			t.Fatalf("%s: %+v (want endpoint %s)", name, p, ep)
		}
	}
	if byName["sms"].Enabled || byName["webPush"].Enabled {
		t.Fatal("unconfigured providers must be disabled")
	}
	f := OfflineFindings(fullConfig())
	got := map[string]bool{}
	for _, x := range f {
		got[x.Provider] = true
	}
	// external: geocoder, geolocation, telegram, map tiles; internal: osrm, 10.0.0.25, *.internal, minio
	for _, want := range []string{"geocoder", "geolocation", "telegram", "mapTiles"} {
		if !got[want] {
			t.Fatalf("missing finding %s in %+v", want, f)
		}
	}
	for _, internal := range []string{"mapMatching", "smtp", "oidc", "s3", "forwarders"} {
		if got[internal] {
			t.Fatalf("internal provider %s reported as external", internal)
		}
	}
	// fully offline: everything off/local
	c := config.Default()
	c.Map.TileURL = "http://tiles.lan/{z}/{x}/{y}.png"
	c.Map.Basemaps = nil // the built-in catalogue uses internet providers
	if f := OfflineFindings(c); len(f) != 0 {
		t.Fatalf("offline config has findings: %+v", f)
	}
	if o := MapOrigins(c.Map); len(o) != 1 || o[0] != "http://tiles.lan" {
		t.Fatalf("map origins %v", o)
	}
}

type logSink struct {
	mu   sync.Mutex
	recs []string
}

func (s *logSink) Enabled(context.Context, slog.Level) bool { return true }
func (s *logSink) Handle(_ context.Context, r slog.Record) error {
	s.mu.Lock()
	s.recs = append(s.recs, r.Level.String()+" "+r.Message)
	s.mu.Unlock()
	return nil
}
func (s *logSink) WithAttrs([]slog.Attr) slog.Handler { return s }
func (s *logSink) WithGroup(string) slog.Handler      { return s }
func (s *logSink) lines() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.recs, "\n")
}

func TestProberDetectsFailureAndRecovery(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	addr := ln.Addr().String()
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr().String()
	_ = dead.Close()

	sink := &logSink{}
	inv := []Provider{
		{Name: "up", Side: ServerSide, Enabled: true, Endpoint: addr, Purpose: "p", Degradation: "d", Offline: "o"},
		{Name: "down", Side: ServerSide, Enabled: true, Endpoint: deadAddr, Purpose: "p", Degradation: "d", Offline: "o"},
		{Name: "disabled", Side: ServerSide, Enabled: false, Endpoint: addr},
		{Name: "browser", Side: BrowserSide, Enabled: true, Endpoint: "https://tile.example.org"},
	}
	p := NewProber(inv, ProberOptions{Timeout: time.Second, Log: slog.New(sink)})
	p.ProbeAll(context.Background())
	st := map[string]ProviderStatus{}
	for _, s := range p.Providers() {
		st[s.Name] = s
	}
	if st["up"].Up == nil || !*st["up"].Up || st["up"].CheckedAt == nil {
		t.Fatalf("up: %+v", st["up"])
	}
	if st["down"].Up == nil || *st["down"].Up || st["down"].Error == "" {
		t.Fatalf("down: %+v", st["down"])
	}
	if st["disabled"].Up != nil || st["browser"].Up != nil {
		t.Fatal("disabled/browser providers must not be probed")
	}
	if !strings.Contains(sink.lines(), "WARN external provider unreachable") {
		t.Fatalf("missing transition log: %s", sink.lines())
	}
	// second failing probe: no duplicate warning
	p.ProbeAll(context.Background())
	if strings.Count(sink.lines(), "unreachable") != 1 {
		t.Fatalf("warning repeated: %s", sink.lines())
	}
	// recovery
	ln2, err := net.Listen("tcp", deadAddr)
	if err != nil {
		t.Skipf("cannot rebind %s: %v", deadAddr, err)
	}
	defer ln2.Close()
	go func() {
		for {
			c, err := ln2.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	p.ProbeAll(context.Background())
	if !strings.Contains(sink.lines(), "INFO external provider reachable again") {
		t.Fatalf("missing recovery log: %s", sink.lines())
	}
	_ = ln.Close()
}

func TestProberHonoursContextAndTimeout(t *testing.T) {
	blocked := func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	p := NewProber([]Provider{{Name: "slow", Side: ServerSide, Enabled: true, Endpoint: "203.0.113.1:443"}},
		ProberOptions{Timeout: 50 * time.Millisecond, Dial: blocked, Log: slog.New(&logSink{})})
	start := time.Now()
	p.ProbeAll(context.Background())
	if time.Since(start) > 2*time.Second {
		t.Fatal("probe not bounded by timeout")
	}
	if s := p.Providers()[0]; s.Up == nil || *s.Up || !strings.Contains(s.Error, "deadline") {
		t.Fatalf("slow: %+v", s)
	}
}

// ------------------------------------------------------------------ collector (TC-30-007)

func TestCollectorExportsOperationalMetrics(t *testing.T) {
	bus := eventbus.NewBus()
	sub := bus.Subscribe(1, "*")
	defer sub.Close()
	env, _ := eventbus.New("x", 1, [16]byte{}, time.Now(), map[string]any{})
	bus.Publish(env)
	bus.Publish(env) // dropped: buffer 1
	up := true
	pr := NewProber([]Provider{{Name: "geocoder", Side: ServerSide, Enabled: true, Endpoint: "x:1"}}, ProberOptions{})
	pr.status["geocoder"] = ProviderStatus{Provider: pr.status["geocoder"].Provider, Up: &up, LatencyMs: 12}
	mediaDir := t.TempDir()
	c := NewCollector(CollectorSources{Version: "9.9.9", Bus: bus, Probes: pr,
		UI:      webassets.BuildStatus{Present: true},
		Volumes: []Volume{{"data", "/var/lib/trackcore"}, {"data", "/dup"}, {"media", mediaDir}, {"empty", ""}},
		statFS: func(p string) (uint64, uint64, error) {
			if p == mediaDir {
				return 0, 0, errors.New("gone")
			}
			return 100, 1000, nil
		}})
	reg := prometheus.NewPedanticRegistry() // pedantic: Describe/Collect consistency is checked
	reg.MustRegister(c)
	got := gather(t, reg)
	want := map[string]float64{
		`trackcore_disk_free_bytes{volume="data"}`:                       100,
		`trackcore_disk_total_bytes{volume="data"}`:                      1000,
		`trackcore_eventbus_dropped_total`:                               1,
		`trackcore_eventbus_sent_total`:                                  1,
		`trackcore_eventbus_subscribers`:                                 1,
		`trackcore_external_provider_up{provider="geocoder"}`:            1,
		`trackcore_external_provider_probe_seconds{provider="geocoder"}`: 0.012,
		`trackcore_ui_embedded`:                                          1,
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Fatalf("%s = %v (present %v), want %v; all: %v", k, g, ok, v, got)
		}
	}
	for k := range got {
		if strings.Contains(k, `volume="media"`) || strings.Contains(k, `volume="empty"`) {
			t.Fatalf("unexpected series %s", k)
		}
		if strings.HasPrefix(k, "trackcore_build_info{") && !strings.Contains(k, `version="9.9.9"`) {
			t.Fatalf("build info labels: %s", k)
		}
	}
}

// gather flattens a registry into "name{labels}" → value.
func gather(t *testing.T, g prometheus.Gatherer) map[string]float64 {
	t.Helper()
	mfs, err := g.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				labels = append(labels, l.GetName()+`="`+l.GetValue()+`"`)
			}
			key := mf.GetName()
			if len(labels) > 0 {
				key += "{" + strings.Join(labels, ",") + "}"
			}
			switch {
			case m.GetGauge() != nil:
				out[key] = m.GetGauge().GetValue()
			case m.GetCounter() != nil:
				out[key] = m.GetCounter().GetValue()
			}
		}
	}
	return out
}

func TestNearestExisting(t *testing.T) {
	dir := t.TempDir()
	if got := nearestExisting(filepath.Join(dir, "a", "b", "c")); got != dir {
		t.Fatalf("nearestExisting = %s, want %s", got, dir)
	}
}

// ------------------------------------------------------------------ wizard (TC-30-003)

type zeroReader struct{}

func (zeroReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 7
	}
	return len(b), nil
}

func TestWizardGeneratesValidSecureConfig(t *testing.T) {
	out, err := Generate(WizardInput{PublicURL: "https://track.example.com/", BehindProxy: true,
		Protocols: map[string]int{"gt06": 5023, "teltonika": 5027, "osmand": 5055}, Language: "id"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	if err := config.Parse(out.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Security.SecureCookies || cfg.Server.PublicURL != "https://track.example.com" || len(cfg.Server.TrustedProxies) != 3 ||
		cfg.Database.RuntimeRole != "trackcore_app" || cfg.Database.MigrateDSNEnv != "TRACKCORE_MIGRATE_DATABASE_URL" ||
		!cfg.Protocols["gt06"].Enabled || cfg.Protocols["osmand"].Port != 5055 || cfg.Notifications.DefaultLanguage != "id" ||
		cfg.Backup.Passphrase.Env != "TRACKCORE_BACKUP_PASSPHRASE" || cfg.Security.SetupToken.Env != "TRACKCORE_SETUP_TOKEN" {
		t.Fatalf("generated config: %+v", cfg)
	}
	if strings.Contains(string(out.Config), out.SetupToken) || len(out.SetupToken) < 40 {
		t.Fatal("secret written into config.yaml or too short")
	}
	env := string(out.Env)
	for _, k := range []string{"POSTGRES_PASSWORD=", "TRACKCORE_DB_OWNER_PASSWORD=", "TRACKCORE_DB_APP_PASSWORD=",
		"TRACKCORE_DATABASE_URL=postgres://trackcore_app:", "TRACKCORE_MIGRATE_DATABASE_URL=postgres://trackcore_owner:",
		"TRACKCORE_SETUP_TOKEN=" + out.SetupToken, "TRACKCORE_BACKUP_PASSPHRASE="} {
		if !strings.Contains(env, k) {
			t.Fatalf(".env missing %q:\n%s", k, env)
		}
	}
	// secrets are distinct and random
	out2, _ := Generate(WizardInput{PublicURL: "https://track.example.com"}, nil)
	if out2.SetupToken == out.SetupToken {
		t.Fatal("setup token not random")
	}
	// plain http → insecure cookies flagged off, no protocols
	out3, err := Generate(WizardInput{PublicURL: "http://10.0.0.5:8082"}, zeroReader{})
	if err != nil || !strings.Contains(string(out3.Config), "secureCookies: false") || !strings.Contains(string(out3.Config), "protocols: {}") {
		t.Fatalf("http config: %v\n%s", err, out3.Config)
	}
}

func TestWizardRejectsInvalidInput(t *testing.T) {
	bad := []WizardInput{
		{PublicURL: ""},
		{PublicURL: "ftp://x"},
		{PublicURL: "https://user:pw@x.org"},
		{PublicURL: "https://x.org", HTTPPort: 70000},
		{PublicURL: "https://x.org", Protocols: map[string]int{"gt06": 8082}},
		{PublicURL: "https://x.org", Protocols: map[string]int{"a": 5000, "b": 5000}},
		{PublicURL: "https://x.org", Protocols: map[string]int{"Bad Name": 5000}},
		{PublicURL: "https://x.org", DataDir: "relative/dir"},
		{PublicURL: "https://x.org", OwnerRole: "same", RuntimeRole: "same"},
		{PublicURL: "https://x.org", RuntimeRole: "drop table;"},
		{PublicURL: "https://x.org", MapLatitude: 100, MapLongitude: 1},
		{PublicURL: "https://x.org", Language: "fr"},
	}
	for i, in := range bad {
		if _, err := Generate(in, nil); err == nil {
			t.Fatalf("case %d accepted: %+v", i, in)
		}
	}
	failing := io.LimitReader(zeroReader{}, 10)
	if _, err := Generate(WizardInput{PublicURL: "https://x.org"}, failing); err == nil {
		t.Fatal("random source failure not reported")
	}
}

func TestWizardWriteFiles(t *testing.T) {
	dir := t.TempDir()
	out, err := Generate(WizardInput{PublicURL: "https://x.org"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfgPath, envPath, err := WriteFiles(dir, out, false)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(envPath); fi.Mode().Perm() != 0o600 {
		t.Fatalf(".env mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(cfgPath); fi.Mode().Perm() != 0o640 {
		t.Fatalf("config mode %v", fi.Mode().Perm())
	}
	if _, _, err := WriteFiles(dir, out, false); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrite without force: %v", err)
	}
	if _, _, err := WriteFiles(dir, out, true); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("temp files left behind: %v", entries)
	}
	if _, err := config.Load(cfgPath); err != nil {
		t.Fatalf("written config does not load: %v", err)
	}
}

func TestWizardComposeOverride(t *testing.T) {
	gen := func(protos map[string]int, tr map[string][]string) WizardOutput {
		t.Helper()
		out, err := Generate(WizardInput{PublicURL: "https://x.org", Protocols: protos, Transports: tr}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	defaults := gen(map[string]int{"gt06": 5023, "teltonika": 5027, "osmand": 5055},
		map[string][]string{"gt06": {"tcp"}, "teltonika": {"tcp", "udp"}, "osmand": {"http"}})
	if defaults.Override != nil {
		t.Fatalf("override not needed: %s", defaults.Override)
	}
	extra := gen(map[string]int{"gt06": 6023, "h02": 5013}, map[string][]string{"gt06": {"tcp"}, "h02": {"tcp", "udp"}})
	var c composeFile
	if err := yaml.Unmarshal(extra.Override, &c); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Services["trackcore"].Ports, ","); got != "6023:6023/tcp,5013:5013/tcp,5013:5013/udp" {
		t.Fatalf("ports %s", got)
	}

	// the constant must match what compose.yaml really publishes
	var base composeFile
	if err := yaml.Unmarshal(readFile(t, "compose.yaml"), &base); err != nil {
		t.Fatal(err)
	}
	published := 0
	for _, p := range base.Services["trackcore"].Ports {
		if strings.Contains(p, "TRACKCORE_HTTP_PORT") {
			continue
		}
		published++
		if _, port, _ := strings.Cut(p, ":"); !composePorts[port] {
			t.Errorf("compose.yaml publishes %s, missing in composePorts", p)
		}
	}
	if published != len(composePorts) {
		t.Errorf("compose.yaml publishes %d device ports, composePorts has %d", published, len(composePorts))
	}

	// generated files are replaced only with overwrite, emptied when stale
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.override.yaml")
	if _, _, err := WriteFiles(dir, extra, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, extra.Override) {
		t.Fatalf("override %s", b)
	}
	if _, _, err := WriteFiles(dir, defaults, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "5013") || !strings.HasPrefix(string(b), overrideHeader) {
		t.Fatalf("stale ports kept: %s", b)
	}

	// the operator's own file is never replaced and nothing else is written
	own := t.TempDir()
	path = filepath.Join(own, "compose.override.yaml")
	custom := []byte("services: {db: {mem_limit: 4g}}\n")
	if err := os.WriteFile(path, custom, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := WriteFiles(own, extra, true); !errors.Is(err, ErrCustomOverride) {
		t.Fatalf("custom override: %v", err)
	}
	if entries, _ := os.ReadDir(own); len(entries) != 1 {
		t.Fatalf("files written despite the conflict: %v", entries)
	}
	if _, _, err := WriteFiles(own, defaults, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, custom) {
		t.Fatalf("custom override changed: %s", b)
	}
}

// ------------------------------------------------------------------ module wiring (TC-30-001)

func TestModuleManifestRoutesAndJobs(t *testing.T) {
	ui := fstest.MapFS{"index.html": {Data: []byte(`<html><div id="app"></div></html>`)}, "assets/app-12345678.js": {Data: []byte("x")}}
	m := New(Deps{Config: config.Default(), UI: ui, Metrics: metrics.New(), Version: "1.0.0", Log: slog.New(&logSink{})})
	var _ module.Module = m
	var _ module.RootRouter = m
	var _ module.JobProvider = m
	mf := m.Manifest()
	if mf.ID != "operations" || !mf.Required || len(mf.Dependencies) != 1 || mf.Dependencies[0] != "platform" {
		t.Fatalf("manifest %+v", mf)
	}
	r := chi.NewRouter()
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	})
	m.RootRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()
	for path, want := range map[string]string{"/healthz": "ok", "/api/v1/ping": "pong", "/map/live": `id="app"`, "/assets/app-12345678.js": "x"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(b), want) {
			t.Fatalf("%s: got %d %q", path, resp.StatusCode, b)
		}
	}
	resp, _ := http.Get(srv.URL + "/api/v1/unknown")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown api route: %d", resp.StatusCode)
	}
	resp.Body.Close()
	jobs := m.Jobs()
	if len(jobs) != 1 || jobs[0].Name != ProbeJobName || !jobs[0].RunAtStart || jobs[0].Every != 5*time.Minute {
		t.Fatalf("jobs %+v", jobs)
	}
	if err := jobs[0].Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil { // idempotent: collector registered once
		t.Fatal(err)
	}
	mfs, err := m.d.Metrics.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range mfs {
		if f.GetName() == "trackcore_ui_embedded" && f.GetMetric()[0].GetGauge().GetValue() == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("collector not registered on metrics registry")
	}
	if m.UIHandler() == nil || m.Prober() == nil {
		t.Fatal("accessors")
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestModuleWarnsWithoutUI(t *testing.T) {
	sink := &logSink{}
	m := New(Deps{Config: config.Default(), UI: fstest.MapFS{".gitkeep": {}}, Log: slog.New(sink)})
	_ = m.Start(context.Background())
	if !strings.Contains(sink.lines(), "web UI not embedded") {
		t.Fatalf("no warning: %s", sink.lines())
	}
}
