package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"trackcore/internal/modules/compatibility"
)

// TestDifferentialImport populates a reference Traccar 6.17.0 running on
// PostgreSQL through its own API and Traccar Client positions, imports that
// real Liquibase-created database with the importer, and compares the
// upstream API answers of both servers for the migrated objects
// (tests/compat/report/import-diff-report.{json,md}).
//
//	TRACKCORE_TEST_DIFF=1
//	TRACKCORE_DIFF_PG_REFERENCE_URL=http://127.0.0.1:18083
//	TRACKCORE_DIFF_PG_REFERENCE_OSMAND=http://127.0.0.1:15056
//	TRACKCORE_DIFF_PG_SOURCE_DSN=postgres://traccar:traccar@127.0.0.1:55433/traccar?sslmode=disable
func TestDifferentialImport(t *testing.T) {
	if os.Getenv("TRACKCORE_TEST_DIFF") != "1" {
		t.Skip("set TRACKCORE_TEST_DIFF=1 with a reference Traccar 6.17.0 on PostgreSQL")
	}
	refURL := envOr("TRACKCORE_DIFF_PG_REFERENCE_URL", "http://127.0.0.1:18083")
	refOsm := envOr("TRACKCORE_DIFF_PG_REFERENCE_OSMAND", "http://127.0.0.1:15056")
	srcDSN := envOr("TRACKCORE_DIFF_PG_SOURCE_DSN", "postgres://traccar:traccar@127.0.0.1:55433/traccar?sslmode=disable")
	ref := newSide(t, "reference-pg", refURL, refOsm)
	if ex := ref.call("GET", "/api/server", nil); ex.Status != 200 {
		t.Skipf("PostgreSQL reference not reachable: %d", ex.Status)
	}
	email, pass := "import-admin@example.com", "import-pass-123"
	ref.call("POST", "/api/users", map[string]any{"name": "importer", "email": email, "password": pass})
	if ex := ref.call("POST", "/api/session", url.Values{"email": {email}, "password": {pass}}); ex.Status != 200 {
		t.Skipf("reference login failed (%d): reset the PostgreSQL reference container", ex.Status)
	}
	uid := fmt.Sprintf("imp-%d", time.Now().UnixNano()%1e9)
	g := ref.call("POST", "/api/groups", map[string]any{"name": "Imported group"})
	d := ref.call("POST", "/api/devices", fmt.Sprintf(`{"name":"Imported device","uniqueId":%q,"groupId":%s,"attributes":{"speedLimit":30}}`, uid, idOf(g)))
	z := ref.call("POST", "/api/geofences", map[string]any{"name": "Imported zone", "area": "POLYGON ((48.84 2.34, 48.86 2.34, 48.86 2.36, 48.84 2.36))"})
	ref.call("POST", "/api/permissions", fmt.Sprintf(`{"deviceId":%s,"geofenceId":%s}`, idOf(d), idOf(z)))
	ref.call("POST", "/api/drivers", map[string]any{"name": "Imported driver", "uniqueId": uid + "-d"})
	start := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Second)
	for i := 0; i < 12; i++ {
		q := url.Values{"id": {uid}, "lat": {fmt.Sprint(48.83 + float64(i)*0.003)}, "lon": {fmt.Sprint(2.33 + float64(i)*0.003)},
			"speed": {fmt.Sprint(float64(i%5) * 9.5)}, "bearing": {fmt.Sprint(i * 30)}, "altitude": {"40"}, "accuracy": {"6"},
			"timestamp": {fmt.Sprint(start.Add(time.Duration(i) * time.Minute).Unix())}, "batt": {fmt.Sprint(80 - i)}}
		if st := ref.osmandSend(q); st != 200 {
			t.Fatalf("reference osmand %d", st)
		}
		time.Sleep(100 * time.Millisecond)
	}
	from := url.QueryEscape(start.Add(-time.Minute).Format(time.RFC3339))
	to := url.QueryEscape(start.Add(30 * time.Minute).Format(time.RFC3339))
	refPos := func() []any {
		ex := ref.call("GET", "/api/positions?deviceId="+idOf(d)+"&from="+from+"&to="+to, nil)
		l, _ := ex.Body.([]any)
		return l
	}
	eventually(t, 30*time.Second, "reference positions", func() bool { return len(refPos()) == 12 })
	time.Sleep(2 * time.Second)

	st := newStack(t)
	deps := importDeps(t, st)
	opt := compatibility.ImportOptions{Command: "run", DSN: srcDSN, Tenant: "Reference import", // dialect from DSN (postgres or mysql)
		Credentials: "preserve", LegacyIDs: "preserve", History: true, BatchSize: 500, SourceTZ: "UTC", InvalidEmailDomain: "import.invalid"}
	rep, err := compatibility.RunImport(context.Background(), opt, deps)
	md := ""
	if rep != nil {
		md = rep.Markdown()
	}
	if err != nil {
		t.Fatalf("import of the reference database: %v\n%s", err, md)
	}
	tc := newSide(t, "trackcore", st.srv.URL, st.osmand)
	if ex := tc.call("POST", "/api/session", url.Values{"email": {email}, "password": {pass}}); ex.Status != 200 {
		t.Fatalf("imported user cannot log in with the reference password: %d %v", ex.Status, ex.Raw)
	}
	for _, s := range []*side{ref, tc} { // ids are preserved: the same numeric id on both sides
		s.ids["device:"+idOf(d)], s.ids["group:"+idOf(g)], s.ids["geofence:"+idOf(z)] = "device:D", "group:G", "geofence:Z"
	}
	var results []scenarioResult
	for _, ep := range []string{"/api/devices/" + idOf(d), "/api/groups/" + idOf(g), "/api/geofences/" + idOf(z),
		"/api/positions?deviceId=" + idOf(d) + "&from=" + from + "&to=" + to,
		"/api/reports/events?deviceId=" + idOf(d) + "&from=" + from + "&to=" + to} {
		results = append(results, scenarioResult{Endpoint: "GET " + strings.SplitN(ep, "?", 2)[0], Ref: ref.call("GET", ep, nil), TC: tc.call("GET", ep, nil)})
	}
	var diffs []difference
	rs := append([]rule{
		{regexp.MustCompile(`\.(status|lastUpdate)$`), "accepted", "imported devices have not reported to TrackCore yet (status unknown)"},
		{regexp.MustCompile(`\.attributes\.(distance|totalDistance)$`), "accepted", "centimetre precision of TrackCore distance columns"},
	}, rules()...)
	for _, res := range results {
		if res.Ref.Status != res.TC.Status {
			diffs = append(diffs, difference{Endpoint: res.Endpoint, Path: "status", Reference: res.Ref.Status, TrackCore: res.TC.Status,
				Class: "bug", Reason: "migrated object not served"})
			continue
		}
		kind := "object"
		if strings.Contains(res.Endpoint, "positions") {
			kind = "position"
		}
		a, b := ref.normalize(res.Ref.Body, kind, ""), tc.normalize(res.TC.Body, kind, "")
		if strings.Contains(res.Endpoint, "/reports/events") {
			a, b = multisetDiff(eventSummary(a), eventSummary(b))
		}
		var ds []difference
		diffValues(res.Endpoint, "", a, b, &ds)
		for i := range ds {
			classify(&ds[i], rs)
			if ds[i].Reason == "unclassified difference (review)" {
				ds[i].Class, ds[i].Reason = "bug", "imported value differs from the source server"
			}
		}
		diffs = append(diffs, ds...)
	}
	counts := map[string]int{}
	for _, d := range diffs {
		counts[d.Class]++
	}
	dir := "report"
	_ = os.MkdirAll(dir, 0o755)
	b, _ := json.MarshalIndent(map[string]any{"reference": refURL, "source": "traccar/traccar:6.17.0 + postgres:18", "counts": counts,
		"differences": diffs, "results": results}, "", "  ")
	name := "import-diff-report" + os.Getenv("TRACKCORE_DIFF_REPORT_SUFFIX")
	_ = os.WriteFile(filepath.Join(dir, name+".json"), b, 0o644)
	var out strings.Builder
	fmt.Fprintf(&out, "# Import differential report — Traccar 6.17.0 (%s) → TrackCore\n\nGenerated %s. The reference database was populated through the reference API and Traccar Client positions, imported with the importer (`run`), and both servers were queried through the upstream API with the imported credentials.\n\nDifferences: %v\n\n| class | exchange | path | reference | trackcore | reason |\n|---|---|---|---|---|---|\n",
		strings.ToUpper(rep.Source["dialect"].(string)), time.Now().UTC().Format(time.RFC3339), counts)
	for _, d := range diffs {
		fmt.Fprintf(&out, "| %s | %s | `%s` | `%v` | `%v` | %s |\n", d.Class, d.Endpoint, d.Path, cell(d.Reference), cell(d.TrackCore), d.Reason)
	}
	out.WriteString("\n## Import report\n\n" + md + "\n")
	_ = os.WriteFile(filepath.Join(dir, name+".md"), []byte(out.String()), 0o644)
	t.Logf("import differential: %d differences %v", len(diffs), counts)
	for _, d := range diffs {
		if d.Class == "bug" {
			t.Errorf("bug: %s %s ref=%v trackcore=%v", d.Endpoint, d.Path, d.Reference, d.TrackCore)
		}
	}
}
