package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestDefaultsAreValid(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("defaults invalid: %v", err)
	}
	if c.Server.Port != 8082 || c.Tracking.RetentionDays != 30 || c.Database.DSNEnv != "TRACKCORE_DATABASE_URL" {
		t.Fatalf("unexpected defaults: %+v", c.Server)
	}
}

// The planning package example must load unchanged (trackcore/config/config.example.yaml).
func TestPlanningExampleParses(t *testing.T) {
	example := `server:
  host: 0.0.0.0
  port: 8082
database:
  driver: postgres
  dsnEnv: TRACKCORE_DATABASE_URL
tracking:
  retentionDays: 30
protocols:
  gt06:
    enabled: false
    port: 5023
  teltonika:
    enabled: false
    port: 5027
  osmand:
    enabled: false
    port: 5055
logging:
  level: info
`
	dir := t.TempDir()
	p := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(p, []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Protocols["teltonika"].Port != 5027 || c.Protocols["gt06"].Enabled {
		t.Fatalf("protocols: %+v", c.Protocols)
	}
}

func TestUnknownKeyRejected(t *testing.T) {
	c := Default()
	err := Parse([]byte("server:\n  prot: 1\n"), &c)
	if err == nil || !strings.Contains(err.Error(), "prot") {
		t.Fatalf("want unknown field error, got %v", err)
	}
}

func TestValidationProblems(t *testing.T) {
	c := Default()
	c.Server.Port = 0
	c.Database.Driver = "sqlite"
	c.Tracking.InvalidFixPolicy = "bogus"
	c.Logging.Level = "loud"
	c.Security.PasswordMinLength = 4
	c.Protocols = map[string]ProtocolConfig{
		"gt06":      {Enabled: true, Port: 5023},
		"teltonika": {Enabled: true, Port: 5023},
		"osmand":    {Enabled: true, Port: 70000},
		"off":       {Enabled: false, Port: 5023},
	}
	err := c.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want ValidationError, got %v", err)
	}
	joined := strings.Join(ve.Problems, "|")
	for _, want := range []string{"server.port", "sqlite deferred", "invalidFixPolicy", "logging.level", "passwordMinLength", "port conflict", "protocols.osmand.port"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing problem %q in %v", want, ve.Problems)
		}
	}
	if strings.Contains(joined, "protocols.off") {
		t.Error("disabled protocol must not be validated for conflicts")
	}
}

func TestDurationParsing(t *testing.T) {
	var d struct {
		A Duration `yaml:"a"`
		B Duration `yaml:"b"`
	}
	if err := yaml.Unmarshal([]byte("a: 90\nb: 1h30m\n"), &d); err != nil {
		t.Fatal(err)
	}
	if d.A.Duration != 90*time.Second || d.B.Duration != 90*time.Minute {
		t.Fatalf("got %v %v", d.A, d.B)
	}
	if err := yaml.Unmarshal([]byte("a: nonsense\n"), &d); err == nil {
		t.Fatal("invalid duration accepted")
	}
}

func TestSecretsResolveAndRedact(t *testing.T) {
	t.Setenv("TC_TEST_SMTP_PW", "hunter2")
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	_ = os.WriteFile(keyFile, []byte("file-secret\n"), 0o600)
	t.Setenv("TC_TEST_DSN", "postgres://u:pw@db/x")
	cfgPath := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(cfgPath, []byte(`database:
  dsnEnv: TC_TEST_DSN
notifications:
  smtp:
    password:
      env: TC_TEST_SMTP_PW
geocoder:
  key:
    file: `+keyFile+`
`), 0o600)
	c, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if c.Notifications.SMTP.Password.Get() != "hunter2" || c.Geocoder.Key.Get() != "file-secret" {
		t.Fatal("secrets not resolved")
	}
	if c.Database.DSN.Value() != "postgres://u:pw@db/x" || c.Database.MigrateDSN.Value() != c.Database.DSN.Value() {
		t.Fatal("dsn not resolved / migrate dsn fallback missing")
	}
	b, _ := json.Marshal(c)
	y, _ := yaml.Marshal(c.Redacted())
	for _, out := range []string{string(b), string(y)} {
		for _, leak := range []string{"hunter2", "file-secret", "u:pw@db"} {
			if strings.Contains(out, leak) {
				t.Fatalf("secret %q leaked in serialization", leak)
			}
		}
	}
	if c.Notifications.SMTP.Password.Value.String() != "[REDACTED]" {
		t.Fatal("Secret.String must redact")
	}
}

func TestAssistantProvidersSecretsAndValidation(t *testing.T) {
	t.Setenv("TC_TEST_CLAUDE_KEY", "sk-ant-test-secret")
	dir := t.TempDir()
	p := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(p, []byte(`assistant:
  enabled: true
  defaultProvider: claude
  providers:
    - {id: claude, name: Claude, type: anthropic, model: claude-opus-5-5, apiKey: {env: TC_TEST_CLAUDE_KEY}}
    - {id: local, name: Ollama, type: openai, model: llama3.3, baseUrl: "http://127.0.0.1:11434/v1"}
`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Assistant.Providers[0].APIKey.Get() != "sk-ant-test-secret" {
		t.Fatal("provider key not resolved")
	}
	red := c.Redacted()
	y, _ := yaml.Marshal(red)
	j, _ := json.Marshal(red)
	for _, out := range []string{string(y), string(j)} {
		if strings.Contains(out, "sk-ant-test-secret") {
			t.Fatal("assistant API key leaked in redacted output")
		}
	}
	if c.Assistant.Providers[0].APIKey.Get() != "sk-ant-test-secret" {
		t.Fatal("redaction mutated the live configuration")
	}
	bad := Default()
	bad.Assistant.Enabled = true
	bad.Assistant.DefaultProvider = "ghost"
	bad.Assistant.Providers = []AssistantProvider{{ID: "x", Type: "gemini"}, {ID: "x", Type: "openai", Model: "m"}}
	err = bad.Validate()
	if err == nil || !strings.Contains(err.Error(), "type must be") || !strings.Contains(err.Error(), "unique") ||
		!strings.Contains(err.Error(), "baseUrl") || !strings.Contains(err.Error(), "defaultProvider") {
		t.Fatalf("assistant validation: %v", err)
	}
}

// A secret set only in the environment (.env) works without a config.yaml
// block; an explicit block replaces the default reference entirely.
func TestDefaultSecretRefsUseStandardEnv(t *testing.T) {
	t.Setenv("TC_TEST_DSN", "postgres://u:pw@db/x")
	t.Setenv(EnvMetricsToken, "env-metrics-token")
	t.Setenv(EnvSMTPPassword, "env-smtp-pw")
	t.Setenv(EnvTelegramToken, "env-telegram")
	t.Setenv(EnvBackupPassphrase, "env-backup")
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "tg")
	_ = os.WriteFile(keyFile, []byte("file-telegram\n"), 0o600)
	p := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(p, []byte(`database:
  dsnEnv: TC_TEST_DSN
notifications:
  telegram:
    token:
      file: `+keyFile+`
backup:
  passphrase: {}
`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Metrics.Token.Get() != "env-metrics-token" || c.Notifications.SMTP.Password.Get() != "env-smtp-pw" {
		t.Fatalf("default env references not resolved: metrics=%q smtp=%q", c.Metrics.Token.Get(), c.Notifications.SMTP.Password.Get())
	}
	if c.Notifications.Telegram.Token.Get() != "file-telegram" || c.Notifications.Telegram.Token.Env != "" {
		t.Fatalf("explicit file reference must replace the default env reference: %+v", c.Notifications.Telegram.Token)
	}
	if c.Backup.Passphrase.Get() != "" {
		t.Fatal("an empty block must disable the default env reference")
	}
	if _, err := Load(""); err != nil {
		t.Fatal(err)
	}
	bad := Default()
	if err := Parse([]byte("metrics:\n  token:\n    envv: X\n"), &bad); err == nil || !strings.Contains(err.Error(), "envv") {
		t.Fatalf("unknown secret reference key accepted: %v", err)
	}
	if err := Parse([]byte("metrics:\n  token: plain\n"), &bad); err == nil {
		t.Fatal("scalar secret reference accepted")
	}
}

func TestMissingSecretFileFails(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(p, []byte("backup:\n  passphrase:\n    file: /nonexistent/x\n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("missing secret file accepted")
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("TRACKCORE_SERVER_PORT", "9090")
	t.Setenv("TRACKCORE_SECURE_COOKIES", "false")
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Port != 9090 || c.Security.SecureCookies {
		t.Fatalf("env overrides not applied: %d %v", c.Server.Port, c.Security.SecureCookies)
	}
}

func TestMetricsConfig(t *testing.T) {
	t.Setenv("TC_TEST_DSN", "postgres://u:pw@db/x")
	t.Setenv("TC_TEST_METRICS", "scrape-token")
	dir := t.TempDir()
	path := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(path, []byte("database:\n  dsnEnv: TC_TEST_DSN\nmetrics:\n  token:\n    env: TC_TEST_METRICS\n  allowedCidrs: [\"10.0.0.0/8\", \"127.0.0.1\", \"::1\"]\n"), 0o600)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Metrics.Token.Get() != "scrape-token" || len(c.Metrics.AllowedCIDRs) != 3 {
		t.Fatalf("metrics config: %+v", c.Metrics)
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "scrape-token") {
		t.Fatal("metrics token leaked")
	}
	if d := Default(); d.Metrics.Token.Get() != "" || len(d.Metrics.AllowedCIDRs) != 0 {
		t.Fatal("metrics must be open by default")
	}
	bad := Default()
	bad.Metrics.AllowedCIDRs = []string{"10.0.0.0/33"}
	var ve *ValidationError
	if err := bad.Validate(); !errors.As(err, &ve) || !strings.Contains(err.Error(), "metrics.allowedCidrs") {
		t.Fatalf("invalid CIDR accepted: %v", err)
	}
}
