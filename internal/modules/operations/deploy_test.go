package operations

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"trackcore/internal/core/config"
)

// These tests keep the deployment artefacts honest (TC-30-002/004/006,
// TC-00-004/005/006): they parse the files the operator actually uses.

func TestDockerfileMultiStageSecure(t *testing.T) {
	df := string(readFile(t, "Dockerfile"))
	stages := regexp.MustCompile(`(?m)^FROM\s+(\S+)(\s+AS\s+(\w+))?`).FindAllStringSubmatch(df, -1)
	if len(stages) != 3 || stages[0][3] != "web" || stages[1][3] != "build" {
		t.Fatalf("want web → build → runtime stages, got %v", stages)
	}
	for _, want := range []string{
		"npm ci", "npm run build", // UI built in the node stage
		"COPY --from=web /src/internal/webassets/dist internal/webassets/dist", // embedded before go build
		"CGO_ENABLED=0", "-trimpath", "./cmd/trackcore", // static, reproducible binary
		"postgresql-client-17",                        // pg_dump/pg_restore/psql for backups
		"USER 10001:10001", "HEALTHCHECK", "/healthz", // non-root + health
	} {
		if !strings.Contains(df, want) {
			t.Fatalf("Dockerfile missing %q", want)
		}
	}
	for _, img := range []string{"ARG NODE_IMAGE=node:26", "ARG GO_IMAGE=golang:1.27", "ARG RUNTIME_IMAGE=debian:"} {
		if !strings.Contains(df, img) {
			t.Fatalf("Dockerfile base image pin %q missing", img)
		}
	}
	if strings.Contains(df, ":latest") {
		t.Fatal("unpinned :latest image")
	}
	ignore := string(readFile(t, ".dockerignore"))
	for _, want := range []string{".env", "config.yaml", "node_modules", "data/", ".git"} {
		if !strings.Contains(ignore, want) {
			t.Fatalf(".dockerignore must exclude %q", want)
		}
	}
}

type composeFile struct {
	Name     string `yaml:"name"`
	Services map[string]struct {
		Image       string         `yaml:"image"`
		Ports       []string       `yaml:"ports"`
		Networks    []string       `yaml:"networks"`
		User        string         `yaml:"user"`
		ReadOnly    bool           `yaml:"read_only"`
		CapDrop     []string       `yaml:"cap_drop"`
		SecurityOpt []string       `yaml:"security_opt"`
		Volumes     []string       `yaml:"volumes"`
		Environment map[string]any `yaml:"environment"`
		Healthcheck map[string]any `yaml:"healthcheck"`
		DependsOn   map[string]any `yaml:"depends_on"`
	} `yaml:"services"`
	Networks map[string]struct {
		Internal bool `yaml:"internal"`
	} `yaml:"networks"`
	Volumes map[string]any `yaml:"volumes"`
}

func TestComposeTwoContainerTopology(t *testing.T) {
	var c composeFile
	if err := yaml.Unmarshal(readFile(t, "compose.yaml"), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Services) != 2 {
		t.Fatalf("want exactly two services, got %d", len(c.Services))
	}
	db, app := c.Services["db"], c.Services["trackcore"]
	if db.Image != "postgis/postgis:17-3.5" {
		t.Fatalf("db image %q", db.Image)
	}
	if len(db.Ports) != 0 {
		t.Fatalf("database must not publish ports: %v", db.Ports)
	}
	if len(db.Networks) != 1 || !c.Networks[db.Networks[0]].Internal {
		t.Fatalf("db must only join an internal network: %v", db.Networks)
	}
	if app.User == "" || strings.HasPrefix(app.User, "0") || !app.ReadOnly || len(app.CapDrop) == 0 || app.CapDrop[0] != "ALL" {
		t.Fatalf("trackcore container not hardened: user=%q ro=%v capdrop=%v", app.User, app.ReadOnly, app.CapDrop)
	}
	if app.Healthcheck == nil || db.Healthcheck == nil || app.DependsOn["db"] == nil {
		t.Fatal("healthchecks / depends_on missing")
	}
	for _, v := range []string{"db-data", "trackcore-data", "trackcore-media", "trackcore-backups"} {
		if _, ok := c.Volumes[v]; !ok {
			t.Fatalf("persistent volume %s missing", v)
		}
	}
	// secrets only via environment interpolation, never literal values
	for name, svc := range c.Services {
		for k, v := range svc.Environment {
			s, _ := v.(string)
			if (strings.Contains(k, "PASSWORD") || strings.Contains(k, "URL") || strings.Contains(k, "PASSPHRASE") || strings.Contains(k, "TOKEN")) &&
				s != "" && !strings.HasPrefix(s, "${") {
				t.Fatalf("%s.%s has a literal secret value", name, k)
			}
		}
	}
	// published ports: web + exactly the default protocol ports of config.example.yaml
	cfg := config.Default()
	if err := config.Parse(readFile(t, "config/config.example.yaml"), &cfg); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"8082/tcp": true}
	for _, pc := range cfg.Protocols {
		ts := pc.Transports
		if len(ts) == 0 {
			ts = []string{"tcp"}
		}
		for _, tr := range ts {
			if tr == "http" {
				tr = "tcp"
			}
			want[strconv.Itoa(pc.Port)+"/"+tr] = true
		}
	}
	got := map[string]bool{}
	for _, p := range app.Ports {
		parts := strings.Split(p, ":")
		got[parts[len(parts)-1]] = true
	}
	if len(got) != len(want) {
		t.Fatalf("published ports %v, want %v", keys(got), keys(want))
	}
	for k := range want {
		if !got[k] {
			t.Fatalf("published ports %v, want %v", keys(got), keys(want))
		}
	}
	// init script: owner (BYPASSRLS for backups) and non-bypass runtime role
	initSQL := string(readFile(t, "deploy/postgres/initdb/10-trackcore.sh"))
	for _, s := range []string{"BYPASSRLS", "NOBYPASSRLS", "CREATE EXTENSION IF NOT EXISTS postgis", "ON_ERROR_STOP=1", "REVOKE CREATE ON SCHEMA public FROM PUBLIC"} {
		if !strings.Contains(initSQL, s) {
			t.Fatalf("init script missing %q", s)
		}
	}
	if fi, err := os.Stat(filepath.Join(appRoot, "deploy/postgres/initdb/10-trackcore.sh")); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("init script must be executable: %v", err)
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestComposeEnvTemplateMatchesWizard(t *testing.T) {
	compose := string(readFile(t, "compose.yaml"))
	vars := map[string]bool{}
	for _, m := range regexp.MustCompile(`\$\{([A-Z0-9_]+)`).FindAllStringSubmatch(compose, -1) {
		vars[m[1]] = true
	}
	out, err := Generate(WizardInput{PublicURL: "https://x.org"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	envKeys := func(b []byte) map[string]bool {
		k := map[string]bool{}
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			k[strings.SplitN(l, "=", 2)[0]] = true
		}
		return k
	}
	wiz, tmpl := envKeys(out.Env), envKeys(readFile(t, "deploy/compose.env.example"))
	for _, required := range []string{"POSTGRES_PASSWORD", "TRACKCORE_DB_OWNER_PASSWORD", "TRACKCORE_DB_APP_PASSWORD",
		"TRACKCORE_DATABASE_URL", "TRACKCORE_MIGRATE_DATABASE_URL", "TRACKCORE_BACKUP_PASSPHRASE"} {
		if !vars[required] || !wiz[required] || !tmpl[required] {
			t.Fatalf("%s must be used by compose and provided by wizard and template (compose=%v wizard=%v template=%v)",
				required, vars[required], wiz[required], tmpl[required])
		}
	}
}

func TestReverseProxyExamplesSupportWebSockets(t *testing.T) {
	caddy := string(readFile(t, "deploy/caddy/Caddyfile"))
	for _, want := range []string{"reverse_proxy trackcore:8082", "flush_interval -1", "Strict-Transport-Security", "trusted_proxies", "@metrics"} {
		if !strings.Contains(caddy, want) {
			t.Fatalf("Caddyfile missing %q", want)
		}
	}
	nginx := string(readFile(t, "deploy/nginx/trackcore.conf"))
	for _, want := range []string{"proxy_set_header Upgrade $http_upgrade", "proxy_set_header Connection $connection_upgrade",
		"location /ws/", "location = /api/socket", "ssl_protocols TLSv1.2 TLSv1.3", "X-Forwarded-For", "location = /metrics"} {
		if !strings.Contains(nginx, want) {
			t.Fatalf("nginx config missing %q", want)
		}
	}
	if !strings.Contains(string(readFile(t, "deploy/nginx/stream.conf")), "listen 5027 udp") {
		t.Fatal("stream example must show UDP pass-through")
	}
}

func TestMakefileTargets(t *testing.T) {
	mk := string(readFile(t, "Makefile"))
	for _, target := range []string{"dev", "web", "build", "test", "race", "integration", "lint", "fuzz", "e2e", "sbom", "docker", "compose-up", "migrate", "seed"} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(target) + `:`).MatchString(mk) {
			t.Fatalf("Makefile target %q missing", target)
		}
	}
	if !regexp.MustCompile(`(?m)^build: web\b`).MatchString(mk) {
		t.Fatal("build must depend on web (UI embedded before go build)")
	}
}

func TestCIWorkflow(t *testing.T) {
	var wf struct {
		Jobs map[string]struct {
			Services map[string]struct {
				Image string `yaml:"image"`
			} `yaml:"services"`
			Steps []struct {
				Name string            `yaml:"name"`
				Uses string            `yaml:"uses"`
				Run  string            `yaml:"run"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(readFile(t, ".github/workflows/ci.yml"), &wf); err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, j := range wf.Jobs {
		for _, s := range j.Steps {
			all += s.Uses + " " + s.Run + "\n"
		}
	}
	for _, want := range []string{"go vet ./...", "golangci/golangci-lint-action", "go test -race", "npm run lint", "npm run typecheck",
		"npm test", "npm run build", "cyclonedx-gomod", "anchore/sbom-action", "docker/build-push-action", "actions/upload-artifact"} {
		if !strings.Contains(all, want) {
			t.Fatalf("CI missing %q", want)
		}
	}
	if wf.Jobs["go"].Services["postgis"].Image != "postgis/postgis:17-3.5" {
		t.Fatal("CI go job needs the PostGIS service container")
	}
	if _, err := os.Stat(filepath.Join(appRoot, ".golangci.yml")); err != nil {
		t.Fatal(err)
	}
}

func TestRunbooksPresent(t *testing.T) {
	for name, must := range map[string][]string{
		"install.md":           {"docker compose up", "setup token", "5432"},
		"setup-wizard.md":      {"scripts/setup", "crypto/rand", "POST /api/v1/setup"},
		"tls-and-ports.md":     {"Caddy", "nginx", "WebSocket", "udp"},
		"backup-restore.md":    {"AES-256-GCM", "RESTORE <name>", "restartRequired", "Media"},
		"upgrade-rollback.md":  {"Backup", "Rollback", "data loss window", "migrations"},
		"monitoring.md":        {"trackcore_outbox_lag_seconds", "[REDACTED]", "requestId", "alert"},
		"offline-operation.md": {"offlineReady", "trackcore_external_provider_up", "Air-gapped"},
		"retention.md":         {"tracking.retentionDays", "media.retention", "reports.retention"},
	} {
		b := strings.ToLower(string(readFile(t, filepath.Join("docs", "runbooks", name))))
		for _, m := range must {
			if !strings.Contains(b, strings.ToLower(m)) {
				t.Fatalf("runbook %s must mention %q", name, m)
			}
		}
	}
	readme := string(readFile(t, "README.md"))
	for _, m := range []string{"docker compose up", "make dev", "make test", "docs/runbooks/install.md", "docs/LICENSES.md"} {
		if !strings.Contains(readme, m) {
			t.Fatalf("README must mention %q", m)
		}
	}
}

// TC-00-005: every dependency has a license row.
func TestLicensesInventoryComplete(t *testing.T) {
	lic := string(readFile(t, "docs/LICENSES.md"))
	inRequire := false
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(readFile(t, "go.mod")))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(l, "require ("):
			inRequire = true
			continue
		case l == ")":
			inRequire = false
			continue
		case strings.HasPrefix(l, "require "):
			l = strings.TrimPrefix(l, "require ")
		case !inRequire:
			continue
		}
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		n++
		if !strings.Contains(lic, "| "+f[0]+" | "+f[1]+" |") {
			t.Errorf("docs/LICENSES.md has no row for %s %s", f[0], f[1])
		}
	}
	if n < 20 {
		t.Fatalf("parsed only %d go.mod requirements", n)
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	b, err := os.ReadFile(filepath.Join(appRoot, "web", "package.json"))
	if err != nil {
		t.Skipf("web workspace not present: %v", err)
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		t.Fatal(err)
	}
	for _, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name := range deps {
			if !strings.Contains(lic, "| "+name+" |") {
				t.Errorf("docs/LICENSES.md has no row for npm package %s", name)
			}
		}
	}
	for _, m := range []string{"45ae7321fe56688ca26f2f5b62e6dbb7a4737562", "NOTICE", "Apache-2.0", "Ported from Traccar v6.17.0"} {
		if !strings.Contains(lic, m) {
			t.Fatalf("provenance policy must mention %q", m)
		}
	}
}

// Every secret/env variable referenced by config/config.example.yaml must
// reach the trackcore container (compose environment) and be documented in
// the .env template and the wizard output, so e.g. SMTP passwords or AI
// provider keys set in .env are not silently dropped.
func TestComposePassesEveryConfiguredSecret(t *testing.T) {
	var c composeFile
	if err := yaml.Unmarshal(readFile(t, "compose.yaml"), &c); err != nil {
		t.Fatal(err)
	}
	app := c.Services["trackcore"]
	example := string(readFile(t, "config/config.example.yaml"))
	refs := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*(?:env|dsnEnv|migrateDsnEnv):\s*([A-Z][A-Z0-9_]+)`).FindAllStringSubmatch(example, -1) {
		refs[m[1]] = true
	}
	if len(refs) < 15 {
		t.Fatalf("expected the example to reference at least 15 env variables, found %v", keys(refs))
	}
	out, err := Generate(WizardInput{PublicURL: "https://x.org"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	envKeys := func(b []byte) map[string]bool {
		k := map[string]bool{}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if l != "" && !strings.HasPrefix(l, "#") {
				k[strings.SplitN(l, "=", 2)[0]] = true
			}
		}
		return k
	}
	wiz, tmpl := envKeys(out.Env), envKeys(readFile(t, "deploy/compose.env.example"))
	for name := range refs {
		v, ok := app.Environment[name]
		s, _ := v.(string)
		if !ok || !strings.HasPrefix(s, "${"+name) {
			t.Errorf("compose.yaml trackcore.environment must pass %s from .env (got %q)", name, s)
		}
		if !wiz[name] || !tmpl[name] {
			t.Errorf("%s must be listed in the wizard .env and deploy/compose.env.example (wizard=%v template=%v)", name, wiz[name], tmpl[name])
		}
	}
	// the database superuser and role passwords never reach the app container
	for _, k := range []string{"POSTGRES_PASSWORD", "TRACKCORE_DB_OWNER_PASSWORD", "TRACKCORE_DB_APP_PASSWORD"} {
		if _, ok := app.Environment[k]; ok {
			t.Errorf("%s must not be passed to the trackcore container", k)
		}
	}
}

// The wizard's -http-port is the published host port: the container port,
// TRACKCORE_SERVER_PORT, the generated server.port and the healthcheck stay
// on 8082, so a custom port no longer breaks the mapping or the healthcheck.
func TestComposeWebPortFollowsWizard(t *testing.T) {
	var c composeFile
	if err := yaml.Unmarshal(readFile(t, "compose.yaml"), &c); err != nil {
		t.Fatal(err)
	}
	app := c.Services["trackcore"]
	if app.Environment["TRACKCORE_SERVER_PORT"] != "8082" {
		t.Fatalf("TRACKCORE_SERVER_PORT must pin the container port: %v", app.Environment["TRACKCORE_SERVER_PORT"])
	}
	web := ""
	for _, p := range app.Ports {
		if strings.Contains(p, "TRACKCORE_HTTP_PORT") {
			web = p
		}
	}
	if !strings.HasSuffix(web, ":${TRACKCORE_HTTP_PORT:-8082}:8082/tcp") {
		t.Fatalf("web port mapping must publish TRACKCORE_HTTP_PORT onto container port 8082: %q", web)
	}
	hc, _ := json.Marshal(app.Healthcheck["test"])
	if !strings.Contains(string(hc), "127.0.0.1:8082/healthz") {
		t.Fatalf("healthcheck must probe the container port 8082: %s", hc)
	}
	out, err := Generate(WizardInput{PublicURL: "https://x.org", HTTPPort: 9090, Protocols: map[string]int{"gt06": 5023}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out.Env), "TRACKCORE_HTTP_PORT=9090\n") {
		t.Fatalf("wizard .env must carry the host port:\n%s", out.Env)
	}
	cfg := config.Default()
	if err := config.Parse(out.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != 8082 {
		t.Fatalf("generated server.port must be the container port 8082, got %d", cfg.Server.Port)
	}
	// the container port still conflicts with a protocol on 8082
	if _, err := Generate(WizardInput{PublicURL: "https://x.org", HTTPPort: 9090, Protocols: map[string]int{"gt06": 8082}}, nil); err == nil {
		t.Fatal("protocol on the container web port accepted")
	}
}
