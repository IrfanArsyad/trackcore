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
	// Intentional, documented deviations: sample protocol entries, the
	// recommended owner DSN variable and env references for every secret.
	got.Protocols, def.Protocols = nil, nil
	got.Database.MigrateDSNEnv = def.Database.MigrateDSNEnv
	clearSecretRefs(reflect.ValueOf(&got).Elem())
	clearSecretRefs(reflect.ValueOf(&def).Elem())
	nilEmptySlices(reflect.ValueOf(&got).Elem()) // `[]` in YAML documents the nil default
	nilEmptySlices(reflect.ValueOf(&def).Elem())
	if !reflect.DeepEqual(got, def) {
		t.Fatalf("config.example.yaml deviates from config.Default():\n%s", diffConfigs(def, got))
	}
}

func clearSecretRefs(v reflect.Value) {
	if v.Kind() != reflect.Struct {
		return
	}
	if v.Type() == reflect.TypeOf(config.SecretRef{}) {
		v.Set(reflect.Zero(v.Type()))
		return
	}
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).CanSet() {
			clearSecretRefs(v.Field(i))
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
