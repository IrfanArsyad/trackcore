package compatibility

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"trackcore/internal/core/config"
	"trackcore/parity"
	"trackcore/protocols/all"
)

func convertFixture(t *testing.T) (map[string]any, *ConfigReport) {
	t.Helper()
	f, err := os.Open("testdata/traccar.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	entries, err := parsePropertiesXML(f)
	if err != nil {
		t.Fatal(err)
	}
	return ConvertConfig(entries, "testdata/traccar.xml")
}

func TestConvertConfigStatusesAndUnits(t *testing.T) {
	out, rep := convertFixture(t)
	rows := map[string]ConfigRow{}
	for _, r := range rep.Rows {
		rows[r.Key] = r
	}
	want := map[string]string{
		"web.port": "mapped", "web.sessionTimeout": "converted", "filter.maxSpeed": "converted", "speedLimit": "converted",
		"geocoder.key": "secret", "mail.smtp.password": "secret", "notificator.pushover.token": "admin-setting",
		"database.url": "import-source", "database.password": "import-source", "web.path": "unsupported", "ldap.url": "unsupported",
		"forward.url": "unsupported", "logger.level": "converted", "logger.file": "unsupported", "osmand.port": "mapped",
		"gt06.timeout": "mapped", "teltonika.extended": "converted", "nosuchprotocol.port": "unknown",
		"decoder.timezone": "device-attribute", "filter.distance": "invalid", "totally.unknown.key": "unknown",
		"config.default": "unknown", "notificator.types": "converted",
	}
	// h02 is mapped once its adapter is implemented, unsupported before (protocol registry decides)
	want["h02.port"] = "unsupported"
	if reg, err := all.NewRegistry(); err == nil {
		for _, mf := range reg.Implemented() {
			if mf.ID == "h02" {
				want["h02.port"] = "mapped"
			}
		}
	}
	for k, st := range want {
		if rows[k].Status != st {
			t.Errorf("%s: status %q (%s), want %q", k, rows[k].Status, rows[k].Note, st)
		}
	}
	if len(rep.Rows) != 45 { // one row per <entry>
		t.Errorf("every input key must be reported: %d rows", len(rep.Rows))
	}
	// secrets never printed
	for _, k := range []string{"database.password", "geocoder.key", "mail.smtp.password", "notificator.pushover.token"} {
		if rows[k].Value != "[REDACTED]" {
			t.Errorf("%s value leaked: %q", k, rows[k].Value)
		}
	}
	y, _ := yaml.Marshal(out)
	for _, secret := range []string{"example-db-password", "example-geocoder-key", "example-smtp-password", "example-pushover-token"} {
		if bytes.Contains(y, []byte(secret)) {
			t.Fatalf("secret %s in YAML", secret)
		}
		md := rep.Markdown()
		if strings.Contains(md, secret) {
			t.Fatalf("secret %s in report", secret)
		}
	}
	// units and structure through the real config schema
	cfg := config.Default()
	if err := config.Parse(y, &cfg); err != nil {
		t.Fatalf("generated YAML rejected: %v\n%s", err, y)
	}
	if !near(cfg.Filter.MaxSpeed, 100) || !near(cfg.Events.DefaultSpeedLimit, Mps(50)) || !near(cfg.Events.MotionSpeedThreshold, Mps(0.01)) {
		t.Errorf("knots conversions: %v %v %v", cfg.Filter.MaxSpeed, cfg.Events.DefaultSpeedLimit, cfg.Events.MotionSpeedThreshold)
	}
	if cfg.Security.SessionIdle.Hours() != 1 || cfg.Tracking.OfflineTimeout.Minutes() != 10 || cfg.Filter.Future.Hours() != 24 ||
		cfg.Events.OverspeedMinDuration.Seconds() != 15 || cfg.Trips.MinimalTripDuration.Minutes() != 5 {
		t.Errorf("durations: %v %v %v", cfg.Security.SessionIdle, cfg.Tracking.OfflineTimeout, cfg.Filter.Future)
	}
	if cfg.Logging.Level != "warn" || cfg.Server.PublicURL != "https://track.example.com" || len(cfg.Security.AllowedOrigins) != 2 {
		t.Errorf("mapped values: %+v", cfg.Server)
	}
	if strings.Join(cfg.Notifications.Channels, ",") != "web,mail,pushover" || !strings.Contains(rows["notificator.types"].Note, "unknownchannel") {
		t.Errorf("channels %v note %q", cfg.Notifications.Channels, rows["notificator.types"].Note)
	}
	if cfg.Geocoder.Key.Env != "TRACKCORE_GEOCODER_KEY" || cfg.Notifications.SMTP.Password.Env != "TRACKCORE_SMTP_PASSWORD" {
		t.Errorf("secret refs %+v %+v", cfg.Geocoder.Key, cfg.Notifications.SMTP.Password)
	}
	o := cfg.Protocols["osmand"]
	g := cfg.Protocols["gt06"]
	tl := cfg.Protocols["teltonika"]
	if !o.Enabled || o.Port != 5055 || !g.Enabled || g.Timeout.Minutes() != 2 || tl.Enabled || tl.Port != 5027 || tl.Options["extended"] != "true" {
		t.Errorf("protocols %+v %+v %+v", o, g, tl)
	}
	if rep.AdminSettings["notificator.pushover.token"] != "[REDACTED]" || len(rep.EnvRequired) != 2 {
		t.Errorf("admin settings %v env %v", rep.AdminSettings, rep.EnvRequired)
	}
	if !rows["web.port"].EqualDefault || rows["status.timeout"].Default != "600" {
		t.Errorf("defaults: %+v %+v", rows["web.port"], rows["status.timeout"])
	}
}

// TestConfigInventoryClassified: every key of the pinned inventory
// (parity/upstream/config-candidates.csv) and of Keys.java has a
// classification; inventory rows that are not keys (grep artefacts such as
// default values) are flagged, never silently ignored.
func TestConfigInventoryClassified(t *testing.T) {
	b, err := fs.ReadFile(parity.FS, "upstream/config-candidates.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, b)
	counts := map[string]int{}
	var artefacts []string
	for _, r := range rows {
		st := ClassifyKey(r["key"])
		counts[st]++
		if st == "unknown" {
			artefacts = append(artefacts, r["key"])
		}
	}
	// documented inventory artefacts (values captured by the inventory grep)
	allowed := map[string]bool{"ALL": true, "Authorization": true, "License": true, "cn": true, "day": true, "direct": true,
		"en_US": true, "events": true, "groups": true, "info": true, "json": true, "kafka": true, "locationiq": true, "mail": true,
		"multicast": true, "near": true, "positions": true, "raw": true, "redis": true, "smtp": true, "templates": true,
		"traccar": true, "uid": true, "url": true, "yyyy_mm_dd": true}
	for _, a := range artefacts {
		if !allowed[a] {
			t.Errorf("inventory key %q not classified", a)
		}
	}
	keys := UpstreamKeys()
	explicit := 0
	for _, k := range keys {
		if _, ok := keyRules[k.Key]; ok {
			explicit++
		}
	}
	t.Logf("inventory %d rows: %v; artefacts %d; Keys.java %d keys, %d explicit rules", len(rows), counts, len(artefacts), len(keys), explicit)
	if len(keys) < 290 {
		t.Fatalf("Keys.java table truncated: %d", len(keys))
	}
}

func TestConvertConfigMain(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "trackcore.yaml")
	rep := filepath.Join(dir, "report.json")
	var stdout bytes.Buffer
	err := ConvertConfigMain(context.Background(), []string{"-out", out, "-report", rep, "-format", "json", "testdata/traccar.xml"}, &stdout)
	if err != nil {
		t.Fatal(err)
	}
	y, _ := os.ReadFile(out)
	if !bytes.HasPrefix(y, []byte("# Generated by `trackcore convert-config`")) {
		t.Fatalf("yaml %s", y)
	}
	var r ConfigReport
	b, _ := os.ReadFile(rep)
	if err := json.Unmarshal(b, &r); err != nil || r.Counts["unsupported"] == 0 {
		t.Fatalf("report %v %s", err, b)
	}
	// strict mode fails on unsupported keys
	if err := ConvertConfigMain(context.Background(), []string{"-strict", "-out", out, "-report", rep, "testdata/traccar.xml"}, &stdout); err == nil {
		t.Fatal("strict accepted unsupported keys")
	}
	// malformed input
	bad := filepath.Join(dir, "bad.xml")
	_ = os.WriteFile(bad, []byte("<properties><entry>no key</entry></properties>"), 0o600)
	if err := ConvertConfigMain(context.Background(), []string{bad}, &stdout); err == nil {
		t.Fatal("entry without key accepted")
	}
	if err := ConvertConfigMain(context.Background(), nil, &stdout); err == nil {
		t.Fatal("missing argument accepted")
	}
}
