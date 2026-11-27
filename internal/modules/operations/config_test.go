package operations

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"trackcore/internal/core/config"
)

// appRoot is the application root (apps/trackcore) relative to this package.
const appRoot = "../../.."

func readFile(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(appRoot, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return b
}

// TC-30-003: the shipped example must load with the real loader.
func TestConfigExampleLoads(t *testing.T) {
	for _, k := range []string{"TRACKCORE_SERVER_PORT", "TRACKCORE_SERVER_HOST", "TRACKCORE_DATA_DIR", "TRACKCORE_PUBLIC_URL", "TRACKCORE_LOG_LEVEL"} {
		t.Setenv(k, "")
	}
	for _, f := range []string{"config/config.example.yaml", "config/config.dev.yaml"} {
		cfg, err := config.Load(filepath.Join(appRoot, f))
		if err != nil {
			t.Fatalf("%s: config.Load: %v", f, err)
		}
		if cfg.Server.Port != 8082 || cfg.Database.Driver != "postgres" {
			t.Fatalf("%s: unexpected values %+v", f, cfg.Server)
		}
	}
	// The example documents defaults: parsing it must not change any default value.
	def := config.Default()
	got := config.Default()
	if err := config.Parse(readFile(t, "config/config.example.yaml"), &got); err != nil {
		t.Fatal(err)
	}
	// Intentional, documented deviations: sample protocol entries and the
	// recommended owner DSN variable.
	got.Protocols, def.Protocols = nil, nil
	got.Database.MigrateDSNEnv = def.Database.MigrateDSNEnv
	// sample (disabled) assistant providers document how to connect models
	got.Assistant.Providers, got.Assistant.DefaultProvider = nil, def.Assistant.DefaultProvider
	// Every built-in secret defaults to the same TRACKCORE_* variable the
	// example references, so a secret set only in .env works without a
	// config.yaml block (docs/manual/lampiran-d-konfigurasi.md).
	defRefs, gotRefs := map[string]config.SecretRef{}, map[string]config.SecretRef{}
	secretRefs("", reflect.ValueOf(def), defRefs)
	secretRefs("", reflect.ValueOf(got), gotRefs)
	if len(defRefs) < 14 {
		t.Fatalf("expected at least 14 built-in secret references, found %d", len(defRefs))
	}
	for p, r := range defRefs {
		if !strings.HasPrefix(r.Env, "TRACKCORE_") || r.File != "" || r.Value != "" {
			t.Errorf("default %s must reference a TRACKCORE_* environment variable, got %+v", p, r)
		}
		if gotRefs[p] != r {
			t.Errorf("config.example.yaml %s = %+v, default %+v", p, gotRefs[p], r)
		}
	}
	nilEmptySlices(reflect.ValueOf(&got).Elem()) // `[]` in YAML documents the nil default
	nilEmptySlices(reflect.ValueOf(&def).Elem())
	if !reflect.DeepEqual(got, def) {
		t.Fatalf("config.example.yaml deviates from config.Default():\n%s", diffConfigs(def, got))
	}
}

// secretRefs collects every SecretRef field (outside slices) by field path.
func secretRefs(path string, v reflect.Value, out map[string]config.SecretRef) {
	if v.Kind() != reflect.Struct {
		return
	}
	if v.Type() == reflect.TypeOf(config.SecretRef{}) {
		out[path] = v.Interface().(config.SecretRef)
		return
	}
	for i := 0; i < v.NumField(); i++ {
		if v.Type().Field(i).IsExported() {
			secretRefs(path+"."+v.Type().Field(i).Name, v.Field(i), out)
		}
	}
}

func nilEmptySlices(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				nilEmptySlices(v.Field(i))
			}
		}
	case reflect.Slice:
		if v.Len() == 0 && v.CanSet() {
			v.Set(reflect.Zero(v.Type()))
		}
	}
}

func diffConfigs(a, b config.Config) string {
	var out []string
	var walk func(path string, x, y reflect.Value)
	walk = func(path string, x, y reflect.Value) {
		if x.Kind() == reflect.Struct && x.Type().Name() != "Duration" {
			for i := 0; i < x.NumField(); i++ {
				walk(path+"."+x.Type().Field(i).Name, x.Field(i), y.Field(i))
			}
			return
		}
		if !reflect.DeepEqual(x.Interface(), y.Interface()) {
			out = append(out, path)
		}
	}
	walk("", reflect.ValueOf(a), reflect.ValueOf(b))
	return strings.Join(out, "\n")
}

// yamlKeys returns the set of key paths present in a YAML document.
func yamlKeys(t *testing.T, b []byte) map[string]bool {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	var walk func(prefix string, n *yaml.Node)
	walk = func(prefix string, n *yaml.Node) {
		if n.Kind == yaml.DocumentNode {
			for _, c := range n.Content {
				walk(prefix, c)
			}
			return
		}
		if n.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			p := n.Content[i].Value
			if prefix != "" {
				p = prefix + "." + p
			}
			keys[p] = true
			walk(p, n.Content[i+1])
		}
	}
	walk("", &doc)
	return keys
}

// requiredPaths lists every YAML key of config.Config (maps and SecretRef
// are leaves; map entries are free-form).
func requiredPaths(t reflect.Type, prefix string, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		p := tag
		if prefix != "" {
			p = prefix + "." + tag
		}
		*out = append(*out, p)
		ft := f.Type
		if ft.Kind() == reflect.Struct && ft != reflect.TypeOf(config.SecretRef{}) && ft != reflect.TypeOf(config.Duration{}) {
			requiredPaths(ft, p, out)
		}
	}
}

// TC-30-003: every configuration field is documented in the example.
func TestConfigExampleIsComplete(t *testing.T) {
	keys := yamlKeys(t, readFile(t, "config/config.example.yaml"))
	var paths []string
	requiredPaths(reflect.TypeOf(config.Config{}), "", &paths)
	var missing []string
	for _, p := range paths {
		if !keys[p] {
			missing = append(missing, p)
		}
	}
	// every ProtocolConfig field documented on at least one protocol entry
	var pf []string
	requiredPaths(reflect.TypeOf(config.ProtocolConfig{}), "protocols.gt06", &pf)
	for _, p := range pf {
		if !keys[p] {
			missing = append(missing, p)
		}
	}
	// every SecretRef documents a non-inline source
	refs := 0
	for _, p := range paths {
		if isSecretRef(p) {
			refs++
			if !keys[p+".env"] && !keys[p+".file"] {
				missing = append(missing, p+".env|file")
			}
		}
	}
	if refs < 12 {
		t.Fatalf("expected at least 12 secret references, found %d", refs)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("config.example.yaml is missing keys:\n%s", strings.Join(missing, "\n"))
	}
}

func isSecretRef(path string) bool {
	t := reflect.TypeOf(config.Config{})
	for _, seg := range strings.Split(path, ".") {
		found := false
		for i := 0; i < t.NumField(); i++ {
			if strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0] == seg {
				t, found = t.Field(i).Type, true
				break
			}
		}
		if !found || (t.Kind() != reflect.Struct) {
			return false
		}
	}
	return t == reflect.TypeOf(config.SecretRef{})
}

// TC-30-003: the example is a superset of the planning package example.
func TestConfigExampleSupersetOfPlanning(t *testing.T) {
	planning := filepath.Join(appRoot, "..", "..", "trackcore", "config", "config.example.yaml")
	b, err := os.ReadFile(planning)
	if err != nil {
		t.Skipf("planning package not available: %v", err)
	}
	ours := yamlKeys(t, readFile(t, "config/config.example.yaml"))
	for k := range yamlKeys(t, b) {
		if !ours[k] {
			t.Errorf("planning key %s missing from config/config.example.yaml", k)
		}
	}
}

// TC-30-003: secrets are never inline in the example.
func TestConfigExampleHasNoInlineSecrets(t *testing.T) {
	b := readFile(t, "config/config.example.yaml")
	for i, line := range bytes.Split(b, []byte("\n")) {
		l := string(line)
		if i := strings.Index(l, " #"); i >= 0 {
			l = l[:i]
		}
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "#") {
			continue
		}
		if strings.HasPrefix(l, "value:") || (strings.HasPrefix(l, "dsn:") && l != `dsn: ""`) {
			t.Fatalf("line %d: inline secret %q", i+1, l)
		}
	}
	cfg := config.Default()
	if err := config.Parse(b, &cfg); err != nil {
		t.Fatal(err)
	}
	red := cfg.Redacted()
	if strings.Contains(red.Database.DSN.Value(), "postgres://") {
		t.Fatal("DSN not redacted")
	}
}
