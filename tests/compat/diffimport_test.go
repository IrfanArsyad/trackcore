package compat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	drv := ref.call("POST", "/api/drivers", map[string]any{"name": "Imported driver", "uniqueId": uid + "-d"})

	// every remaining configuration object, created by Traccar itself
	create := func(path string, body any) exchange {
		ex := ref.call("POST", path, body)
		if ex.Status != 200 {
			t.Fatalf("reference POST %s: %d %v %s", path, ex.Status, ex.Body, ex.Raw)
		}
		return ex
	}
	sub := create("/api/groups", fmt.Sprintf(`{"name":"Imported subgroup","groupId":%s}`, idOf(g)))
	cal := create("/api/calendars", map[string]any{"name": "Imported calendar", "data": base64.StdEncoding.EncodeToString([]byte(sourceICal))})
	cmd := create("/api/commands", map[string]any{"description": "Imported command", "type": "custom", "attributes": map[string]any{"data": "ping"}})
	mnt := create("/api/maintenance", map[string]any{"name": "Imported service", "type": "totalDistance", "start": 1000, "period": 10000000})
	ord := create("/api/orders", map[string]any{"uniqueId": uid + "-o", "description": "Box", "fromAddress": "A", "toAddress": "B"})
	var attrs []exchange
	attrDefs := [][2]string{{"boolean", "speed > 50"}, {"number", "ignition ? 1 : 0"}, {"number", "batteryLevel * 2 + 1"},
		{"boolean", "motion && speed >= 10"}, {"string", "'unit-' + protocol"}, {"boolean", "speed > 9 && speed < 10"},
		{"number", "speed * 2"}, {"boolean", "speed > 9.6"}} // latest position: 9.5 kn
	for i, a := range attrDefs {
		attrs = append(attrs, create("/api/attributes/computed", map[string]any{"description": fmt.Sprintf("Imported %d", i),
			"type": a[0], "attribute": fmt.Sprintf("calc%d", i), "expression": a[1], "priority": i}))
	}
	ntf := create("/api/notifications", fmt.Sprintf(`{"type":"geofenceEnter","always":false,"notificators":"web,mail","calendarId":%s,"description":"Imported alert"}`, idOf(cal)))
	ntfCmd := create("/api/notifications", fmt.Sprintf(`{"type":"alarm","always":true,"notificators":"command,web","commandId":%s,"attributes":{"alarms":"sos,powerCut"}}`, idOf(cmd)))
	subEmail, subPass := uid+"@example.com", "sub-user-pass-9"
	usr := create("/api/users", map[string]any{"name": "Imported operator", "email": subEmail, "password": subPass, "readonly": true,
		"deviceLimit": 5, "phone": "+62812", "attributes": map[string]any{"speedUnit": "kmh"}})
	links := []string{
		fmt.Sprintf(`{"deviceId":%s,"maintenanceId":%s}`, idOf(d), idOf(mnt)),
		fmt.Sprintf(`{"deviceId":%s,"commandId":%s}`, idOf(d), idOf(cmd)),
		fmt.Sprintf(`{"deviceId":%s,"notificationId":%s}`, idOf(d), idOf(ntf)),
		fmt.Sprintf(`{"groupId":%s,"notificationId":%s}`, idOf(g), idOf(ntfCmd)),
		fmt.Sprintf(`{"deviceId":%s,"driverId":%s}`, idOf(d), idOf(drv)),
		fmt.Sprintf(`{"userId":%s,"deviceId":%s}`, idOf(usr), idOf(d)),
		fmt.Sprintf(`{"userId":%s,"notificationId":%s}`, idOf(usr), idOf(ntf)),
	}
	for _, a := range attrs {
		links = append(links, fmt.Sprintf(`{"deviceId":%s,"attributeId":%s}`, idOf(d), idOf(a)))
	}
	for _, l := range links {
		if ex := ref.call("POST", "/api/permissions", l); ex.Status != 204 {
			t.Fatalf("reference permission %s: %d %v %s", l, ex.Status, ex.Body, ex.Raw)
		}
	}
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
		s.ids["group:"+idOf(sub)], s.ids["calendar:"+idOf(cal)], s.ids["command:"+idOf(cmd)] = "group:S", "calendar:C", "command:C"
	}
	for _, e := range []string{"attribute", "calendar", "command", "maintenance", "notification", "order"} {
		if ent := rep.Entities[e]; ent == nil || ent.Source == 0 || ent.Imported != ent.Source {
			t.Errorf("%s: not every reference object was imported: %+v", e, ent)
		}
	}
	for _, c := range rep.Reconcile {
		if !c.OK {
			t.Errorf("reconciliation %s failed: %s", c.Name, c.Detail)
		}
	}
	var results []scenarioResult
	objects := []string{"/api/groups/" + idOf(sub), "/api/calendars/" + idOf(cal), "/api/commands/" + idOf(cmd),
		"/api/maintenance/" + idOf(mnt), "/api/orders/" + idOf(ord), "/api/drivers/" + idOf(drv),
		"/api/notifications/" + idOf(ntf), "/api/notifications/" + idOf(ntfCmd)}
	for _, a := range attrs {
		objects = append(objects, "/api/attributes/computed/"+idOf(a))
	}
	for _, ep := range objects {
		results = append(results, scenarioResult{Endpoint: "GET " + ep, Ref: ref.call("GET", ep, nil), TC: tc.call("GET", ep, nil)})
	}
	for _, kind := range []string{"notifications", "maintenance", "commands", "attributes/computed", "drivers", "geofences"} {
		ep := "/api/" + kind + "?deviceId=" + idOf(d)
		a, b := ref.call("GET", ep, nil), tc.call("GET", ep, nil)
		a.Body, b.Body = linkedIDs(a.Body), linkedIDs(b.Body)
		results = append(results, scenarioResult{Endpoint: "LINKS " + ep, Ref: a, TC: b})
	}
	// the converted expressions must compute what upstream computes on the
	// same (imported) latest position, including speeds in knots
	evalDefs := append([][2]string{}, attrDefs...)
	for _, e := range []string{"!ignition ? 1 : 0", "ignition == true ? 1 : 0", "ignition && motion ? 1 : 0",
		"missingAttr > 5 ? 1 : 0", "missingAttr ?: 7", "missingAttr ?? 7", "empty(missingAttr) ? 1 : 0"} {
		evalDefs = append(evalDefs, [2]string{"number", e})
	}
	for i, a := range evalDefs {
		body := map[string]any{"type": a[0], "attribute": fmt.Sprintf("calc%d", i), "expression": a[1]}
		ep := "/api/attributes/computed/test?deviceId=" + idOf(d)
		results = append(results, scenarioResult{Endpoint: "EVAL " + a[1], Ref: ref.call("POST", ep, body), TC: tc.call("POST", ep, body)})
	}
	refSub, tcSub := newSide(t, "reference-sub", refURL, refOsm), newSide(t, "trackcore-sub", st.srv.URL, st.osmand)
	login := url.Values{"email": {subEmail}, "password": {subPass}}
	results = append(results, scenarioResult{Endpoint: "POST /api/session (imported operator)",
		Ref: refSub.call("POST", "/api/session", login), TC: tcSub.call("POST", "/api/session", login)})
	for _, kind := range []string{"devices", "notifications"} {
		a, b := refSub.call("GET", "/api/"+kind, nil), tcSub.call("GET", "/api/"+kind, nil)
		a.Body, b.Body = linkedIDs(a.Body), linkedIDs(b.Body)
		results = append(results, scenarioResult{Endpoint: "LINKS operator /api/" + kind, Ref: a, TC: b})
	}
	for _, ep := range []string{"/api/devices/" + idOf(d), "/api/groups/" + idOf(g), "/api/geofences/" + idOf(z),
		"/api/positions?deviceId=" + idOf(d) + "&from=" + from + "&to=" + to,
		"/api/reports/events?deviceId=" + idOf(d) + "&from=" + from + "&to=" + to} {
		results = append(results, scenarioResult{Endpoint: "GET " + strings.SplitN(ep, "?", 2)[0], Ref: ref.call("GET", ep, nil), TC: tc.call("GET", ep, nil)})
	}
	var diffs []difference
	rs := append([]rule{
		{regexp.MustCompile(`\.(status|lastUpdate)$`), "accepted", "imported devices have not reported to TrackCore yet (status unknown)"},
		{regexp.MustCompile(`\.attributes\.(distance|totalDistance)$`), "accepted", "centimetre precision of TrackCore distance columns"},
		{regexp.MustCompile(`^GET /api/attributes/computed/\d+ \.expression$`), "accepted",
			"TrackCore stores the converted CEL expression; equivalence is checked by the EVAL exchanges"},
	}, rules()...)
	for _, res := range results {
		if strings.HasPrefix(res.Endpoint, "EVAL ") {
			value := func(ex exchange) string {
				if ex.Body != nil {
					return fmt.Sprint(ex.Body)
				}
				return ex.Raw
			}
			a, b := value(res.Ref), value(res.TC)
			fa, err1 := strconv.ParseFloat(a, 64)
			fb, err2 := strconv.ParseFloat(b, 64)
			switch {
			case res.Ref.Status == 400 && res.TC.Status == 400: // both reject (different messages)
			case res.Ref.Status != res.TC.Status && strings.HasPrefix(res.Endpoint, "EVAL empty("):
				diffs = append(diffs, difference{Endpoint: res.Endpoint, Path: "status", Reference: res.Ref.Status, TrackCore: res.TC.Status,
					Class: "accepted", Reason: "empty() of a missing attribute is true in TrackCore; upstream JEXL strict mode fails (JEXL-COMPAT.md)"})
			case res.Ref.Status != res.TC.Status:
				diffs = append(diffs, difference{Endpoint: res.Endpoint, Path: "status", Reference: res.Ref.Status, TrackCore: res.TC.Status,
					Class: "bug", Reason: "converted expression behaves differently"})
			case err1 == nil && err2 == nil && math.Abs(fa-fb) < 1e-6:
			case a != b:
				diffs = append(diffs, difference{Endpoint: res.Endpoint, Path: "result", Reference: a, TrackCore: b,
					Class: "bug", Reason: "converted expression computes a different value"})
			}
			continue
		}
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

// linkedIDs reduces a list answer to its sorted object ids, so link checks
// compare which objects are visible and not their (separately compared) fields.
func linkedIDs(v any) any {
	l, ok := v.([]any)
	if !ok {
		return v
	}
	ids := make([]string, 0, len(l))
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			ids = append(ids, fmt.Sprint(m["id"]))
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}
