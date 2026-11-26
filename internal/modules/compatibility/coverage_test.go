package compatibility

import (
	"bytes"
	"encoding/csv"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/config"
	"trackcore/parity"
)

func readCSV(t *testing.T, b []byte) []map[string]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(b))
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, rec := range recs[1:] {
		m := map[string]string{}
		for i, h := range recs[0] {
			m[h] = rec[i]
		}
		out = append(out, m)
	}
	return out
}

var paramRe = regexp.MustCompile(`\{([a-zA-Z]+)(:[^}]*)?\}`)

func normRoute(p string) string {
	p = paramRe.ReplaceAllString(p, "{$1}")
	return strings.ReplaceAll(p, "/*", "/{path}")
}

// TestCoverageComplete (TC-29-001): every pinned upstream operation has a
// COVERAGE.csv row; SUPPORTED rows are mounted and exercised by
// TestUpstreamContract, UNSUPPORTED rows answer 501 with a reason.
func TestCoverageComplete(t *testing.T) {
	apiCSV, err := fs.ReadFile(parity.FS, "upstream/api.csv")
	if err != nil {
		t.Fatal(err)
	}
	api := readCSV(t, apiCSV)
	if len(api) != 117 {
		t.Fatalf("pinned inventory has %d operations, want 117", len(api))
	}
	cov := readCSV(t, coverageCSV)
	byOp := map[string]map[string]string{}
	for _, c := range cov {
		if _, dup := byOp[c["operationId"]]; dup {
			t.Fatalf("duplicate coverage row %s", c["operationId"])
		}
		byOp[c["operationId"]] = c
	}
	cases := map[string]bool{}
	for _, c := range contractCases() {
		cases[c.op] = true
	}
	cfg := config.Default()
	cfg.Server.EnableTraccarAPI = true
	m := New(Deps{Config: cfg})
	r := chi.NewRouter()
	m.RootRoutes(r)
	routes := map[string]bool{}
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+normRoute(route)] = true
		return nil
	})
	supported, unsupported := 0, 0
	for _, a := range api {
		c, ok := byOp[a["operation"]]
		if !ok {
			t.Errorf("operation %s %s (%s) missing from COVERAGE.csv", a["method"], a["path"], a["operation"])
			continue
		}
		if c["method"] != a["method"] || c["path"] != "/api"+a["path"] {
			t.Errorf("%s: coverage %s %s != inventory %s /api%s", a["operation"], c["method"], c["path"], a["method"], a["path"])
		}
		if !routes[a["method"]+" "+normRoute("/api"+a["path"])] {
			t.Errorf("%s %s not mounted", a["method"], "/api"+a["path"])
		}
		switch c["status"] {
		case "SUPPORTED":
			supported++
			if !cases[a["operation"]] {
				t.Errorf("%s SUPPORTED without contract test case", a["operation"])
			}
			if !strings.Contains(c["test"], "TestUpstreamContract/"+a["operation"]) {
				t.Errorf("%s: test column %q", a["operation"], c["test"])
			}
		case "UNSUPPORTED":
			unsupported++
			if strings.TrimSpace(c["notes"]) == "" {
				t.Errorf("%s UNSUPPORTED without reason", a["operation"])
			}
		default:
			t.Errorf("%s: status %q", a["operation"], c["status"])
		}
	}
	if len(cov) != len(api) {
		t.Errorf("COVERAGE.csv has %d rows, inventory %d", len(cov), len(api))
	}
	t.Logf("coverage: %d supported, %d unsupported of %d", supported, unsupported, len(api))
}

// TestUnsupportedRoutes: unsupported operations answer an upstream-like
// text error (501) and never reach the native API.
func TestUnsupportedRoutes(t *testing.T) {
	h := newHarness(t)
	for _, c := range readCSV(t, coverageCSV) {
		if c["status"] != "UNSUPPORTED" {
			continue
		}
		path := strings.NewReplacer("{id}", "10", "{deviceId}", "10", "{channel}", "1", "{index}", "3", "{path}", "x.txt",
			"{type}", "xlsx", "{notificator}", "mail").Replace(c["path"])
		res, b := h.do(c["method"], path, nil)
		if res.StatusCode != http.StatusNotImplemented || !strings.HasPrefix(string(b), "Unsupported by TrackCore") ||
			!strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
			t.Errorf("%s %s: %d %q", c["method"], path, res.StatusCode, b)
		}
	}
	if n := len(h.nat.calls); n != 0 {
		t.Fatalf("unsupported routes reached the native API %d times", n)
	}
	// disabled adapter mounts nothing
	cfg := config.Default()
	cfg.Server.EnableTraccarAPI = false
	r := chi.NewRouter()
	New(Deps{Config: cfg}).RootRoutes(r)
	count := 0
	_ = chi.Walk(r, func(string, string, http.Handler, ...func(http.Handler) http.Handler) error { count++; return nil })
	if count != 0 {
		t.Fatalf("server.enableTraccarApi=false mounted %d routes", count)
	}
}
