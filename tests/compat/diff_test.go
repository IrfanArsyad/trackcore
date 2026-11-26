package compat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// TC-29-009 differential harness. The same scripted scenario (group,
// device, geofence + link, Traccar Client/OsmAnd positions crossing the
// geofence above the speed limit, reports) runs against an isolated
// reference Traccar 6.17.0 (docker image traccar/traccar:6.17.0, H2 default
// database; never a public server) and against TrackCore's adapter. Both
// responses are normalised (ids → roles, volatile fields dropped, floats
// rounded, lists sorted) and every difference is written to
// tests/compat/report/diff-report.{json,md} with its classification.
//
//	TRACKCORE_TEST_DIFF=1
//	TRACKCORE_DIFF_REFERENCE_URL=http://127.0.0.1:18082   (reference web port)
//	TRACKCORE_DIFF_REFERENCE_OSMAND=http://127.0.0.1:15055 (reference OsmAnd port)
//	TRACKCORE_DIFF_REFERENCE_EMAIL / _PASSWORD             (created when the reference is fresh)

type side struct {
	name   string
	base   string
	osmand string
	http   *http.Client
	ids    map[string]string // "kind:id" → role
	t      *testing.T
}

func newSide(t *testing.T, name, base, osmand string) *side {
	jar, _ := cookiejar.New(nil)
	return &side{name: name, base: strings.TrimRight(base, "/"), osmand: strings.TrimRight(osmand, "/"),
		http: &http.Client{Jar: jar, Timeout: 30 * time.Second}, ids: map[string]string{}, t: t}
}

type exchange struct {
	Status int    `json:"status"`
	Body   any    `json:"body,omitempty"`
	Raw    string `json:"raw,omitempty"`
}

func (s *side) call(method, path string, body any) exchange {
	s.t.Helper()
	var rd *bytes.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case url.Values:
		rd, ct = bytes.NewReader([]byte(b.Encode())), "application/x-www-form-urlencoded"
	case string:
		rd, ct = bytes.NewReader([]byte(b)), "application/json"
	default:
		enc, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(enc), "application/json"
	}
	req, _ := http.NewRequest(method, s.base+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s %s: %v", s.name, method, path, err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(res.Body)
	ex := exchange{Status: res.StatusCode}
	dec := json.NewDecoder(bytes.NewReader(buf.Bytes()))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err == nil {
		ex.Body = v
	} else if buf.Len() > 0 {
		raw := buf.String()
		if len(raw) > 200 {
			raw = raw[:200] + "…"
		}
		ex.Raw = raw
	}
	return ex
}

func (s *side) osmandSend(q url.Values) int {
	res, err := http.Get(s.osmand + "/?" + q.Encode())
	if err != nil {
		s.t.Fatalf("%s osmand: %v", s.name, err)
	}
	res.Body.Close()
	return res.StatusCode
}

func idOf(ex exchange) string {
	if m, ok := ex.Body.(map[string]any); ok {
		return fmt.Sprint(m["id"])
	}
	return ""
}

// ---------------------------------------------------------------- normalisation

var volatileKeys = map[string]bool{"serverTime": true, "lastUpdate": true, "eventTime": false, "version": false,
	"totpKey": true, "storageSpace": true, "address": false, "newServer": true, "attributes.trackcoreVersion": true}

var idKeys = map[string]string{"deviceId": "device", "groupId": "group", "geofenceId": "geofence", "calendarId": "calendar",
	"positionId": "position", "userId": "user", "maintenanceId": "maintenance", "commandId": "command",
	"startPositionId": "position", "endPositionId": "position"}

func round(f float64) any {
	if math.Abs(f) < 1e-9 {
		return 0.0
	}
	return math.Round(f*1e5) / 1e5
}

// normalize rewrites one response: ids → roles, volatile → "<v>", floats rounded.
func (s *side) normalize(v any, kind string, path string) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			p := strings.TrimPrefix(path+"."+k, ".")
			switch {
			case volatileKeys[k] || volatileKeys[p]:
				out[k] = "<volatile>"
			case k == "id":
				out[k] = s.role(kind, e)
			case idKeys[k] != "":
				out[k] = s.role(idKeys[k], e)
			case k == "geofenceIds":
				if arr, ok := e.([]any); ok {
					var roles []any
					for _, g := range arr {
						roles = append(roles, s.role("geofence", g))
					}
					out[k] = roles
				} else {
					out[k] = e
				}
			default:
				out[k] = s.normalize(e, kind, p)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, s.normalize(e, kind, path))
		}
		return out
	case json.Number:
		f, _ := x.Float64()
		return round(f)
	}
	return v
}

func (s *side) role(kind string, v any) any {
	id := fmt.Sprint(v)
	if id == "0" || id == "<nil>" {
		return 0.0
	}
	if r, ok := s.ids[kind+":"+id]; ok {
		return r
	}
	if kind == "position" { // positions are compared by fix order
		return "position:" + id
	}
	return kind + ":?"
}

// ---------------------------------------------------------------- diff

type difference struct {
	Endpoint  string `json:"endpoint"`
	Path      string `json:"path"`
	Reference any    `json:"reference"`
	TrackCore any    `json:"trackcore"`
	Class     string `json:"class"`
	Reason    string `json:"reason"`
}

func diffValues(ep, path string, a, b any, out *[]difference) {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			*out = append(*out, difference{Endpoint: ep, Path: path, Reference: summarize(a), TrackCore: summarize(b)})
			return
		}
		keys := map[string]bool{}
		for k := range x {
			keys[k] = true
		}
		for k := range y {
			keys[k] = true
		}
		ks := make([]string, 0, len(keys))
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			av, aok := x[k]
			bv, bok := y[k]
			p := path + "." + k
			switch {
			case !aok:
				*out = append(*out, difference{Endpoint: ep, Path: p, Reference: "<absent>", TrackCore: summarize(bv)})
			case !bok:
				*out = append(*out, difference{Endpoint: ep, Path: p, Reference: summarize(av), TrackCore: "<absent>"})
			default:
				diffValues(ep, p, av, bv, out)
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			*out = append(*out, difference{Endpoint: ep, Path: path + "[len]", Reference: lenOf(a), TrackCore: lenOf(b)})
			if ok {
				n := len(x)
				if len(y) < n {
					n = len(y)
				}
				for i := 0; i < n; i++ {
					diffValues(ep, fmt.Sprintf("%s[%d]", path, i), x[i], y[i], out)
				}
			}
			return
		}
		for i := range x {
			diffValues(ep, fmt.Sprintf("%s[%d]", path, i), x[i], y[i], out)
		}
	default:
		if fmt.Sprint(a) != fmt.Sprint(b) {
			*out = append(*out, difference{Endpoint: ep, Path: path, Reference: a, TrackCore: b})
		}
	}
}

func lenOf(v any) any {
	if a, ok := v.([]any); ok {
		return len(a)
	}
	return summarize(v)
}

func summarize(v any) any {
	b, _ := json.Marshal(v)
	if len(b) > 160 {
		return string(b[:160]) + "…"
	}
	return v
}

// classification of known differences: endpoint/path regexp → class + reason.
type rule struct {
	re     *regexp.Regexp
	class  string
	reason string
}

func rules() []rule {
	r := func(p, c, why string) rule { return rule{regexp.MustCompile(p), c, why} }
	return []rule{
		r(`^GET /api/server \.attributes\.trackcoreVersion`, "accepted", "TrackCore reports its build version in server.attributes.trackcoreVersion (version stays 6.17.0)"),
		r(`^GET /api/server \.attributes\.(speedUnit|distanceUnit|volumeUnit|timezone|language)`, "accepted",
			"server-wide UI defaults (admin settings ui.*) are exposed as upstream server attributes; upstream has none configured"),
		r(`^GET /api/server \.(geocoderEnabled|emailEnabled|textEnabled|map|mapUrl|latitude|longitude|zoom|registration|coordinateFormat)`, "accepted",
			"server defaults come from TrackCore configuration (map.* defaults, ui.coordinateFormat, geocoder disabled in tests)"),
		r(`^(GET|POST|PUT) /api/devices.*\.status$`, "accepted", "never-connected device: TrackCore status 'unknown' (devices module), upstream 'offline'"),
		r(`^GET /api/notifications/types .*extraInTrackCore`, "accepted", "TrackCore adds event types (geofenceDwell, textMessage, custom)"),
		r(`^GET /api/notifications/types .*missingInTrackCore`, "open", "upstream event type without TrackCore notification support"),
		r(`^GET /api/notifications/notificators`, "accepted", "channels depend on configuration (TrackCore test stack configures SMTP and offers web/push/webhook/telegram/sms…)"),
		r(`^POST /api/session`, "accepted", "different accounts on both sides (only the user shape is compared)"),
		r(`\.attributes\.(distance|totalDistance)$`, "accepted", "TrackCore stores distances with centimetre precision (differences < 0.01 m)"),
		r(`^GET /api/reports/(summary|trips) \[0\]\.(distance|endOdometer)`, "accepted", "centimetre precision of TrackCore distances"),
		r(`^GET /api/reports/(summary|trips) \[0\]\.averageSpeed`, "accepted",
			"centimetre precision of TrackCore distances: averageSpeed = distance / duration (e.g. 3997.87961 m vs 3997.87 m over 480 s → 16.19008 vs 16.19004 kn)"),
		r(`^GET /api/devices/\{unknown\} $`, "accepted", "both 404; upstream body is the Jetty error page, TrackCore sends an empty body"),
		r(`^GET /api/reports/route .*`, "check", "route report must equal /api/positions (same differences)"),
	}
}

func classify(d *difference, rs []rule) {
	key := d.Endpoint + " " + d.Path
	for _, r := range rs {
		if r.re.MatchString(key) {
			d.Class, d.Reason = r.class, r.reason
			return
		}
	}
	d.Class, d.Reason = "open", "unclassified difference (review)"
}

// ---------------------------------------------------------------- the scenario

type scenarioResult struct {
	Endpoint string   `json:"endpoint"`
	Ref      exchange `json:"reference"`
	TC       exchange `json:"trackcore"`
}

func TestDifferentialReference(t *testing.T) {
	if os.Getenv("TRACKCORE_TEST_DIFF") != "1" {
		t.Skip("set TRACKCORE_TEST_DIFF=1 (and a reference Traccar 6.17.0 container) to run the differential harness")
	}
	refURL := envOr("TRACKCORE_DIFF_REFERENCE_URL", "http://127.0.0.1:18082")
	refOsm := envOr("TRACKCORE_DIFF_REFERENCE_OSMAND", "http://127.0.0.1:15055")
	refEmail := envOr("TRACKCORE_DIFF_REFERENCE_EMAIL", "admin@example.com")
	refPass := envOr("TRACKCORE_DIFF_REFERENCE_PASSWORD", "admin-pass-123")
	st := newStack(t)
	ref := newSide(t, "reference", refURL, refOsm)
	tc := newSide(t, "trackcore", st.srv.URL, st.osmand)
	if ex := ref.call("GET", "/api/server", nil); ex.Status != 200 {
		t.Skipf("reference not reachable at %s: %d", refURL, ex.Status)
	}
	// reference first user becomes administrator (fresh container); TrackCore admin was bootstrapped
	ref.call("POST", "/api/users", map[string]any{"name": "admin", "email": refEmail, "password": refPass})
	var results []scenarioResult
	both := func(endpoint, method string, path func(s *side) string, body func(s *side) any) (exchange, exchange) {
		t.Helper()
		var b1, b2 any
		if body != nil {
			b1, b2 = body(ref), body(tc)
		}
		r := ref.call(method, path(ref), b1)
		c := tc.call(method, path(tc), b2)
		results = append(results, scenarioResult{Endpoint: endpoint, Ref: r, TC: c})
		return r, c
	}
	static := func(p string) func(*side) string { return func(*side) string { return p } }
	login := func(s *side) any {
		if s == ref {
			return url.Values{"email": {refEmail}, "password": {refPass}}
		}
		return url.Values{"email": {adminEmail}, "password": {adminPass}}
	}
	both("POST /api/session", "POST", static("/api/session"), login)
	both("GET /api/server", "GET", static("/api/server"), nil)
	uid := fmt.Sprintf("diff-%d", time.Now().UnixNano()%1e9)
	r, c := both("POST /api/groups", "POST", static("/api/groups"), func(*side) any { return map[string]any{"name": "Diff group"} })
	ref.ids["group:"+idOf(r)], tc.ids["group:"+idOf(c)] = "group:G", "group:G"
	r, c = both("POST /api/devices", "POST", static("/api/devices"), func(s *side) any {
		g := idOf(r)
		if s == tc {
			g = idOf(c)
		}
		return fmt.Sprintf(`{"name":"Diff device","uniqueId":%q,"groupId":%s,"category":"car","attributes":{"speedLimit":30}}`, uid, g)
	})
	ref.ids["device:"+idOf(r)], tc.ids["device:"+idOf(c)] = "device:D", "device:D"
	devRef, devTC := idOf(r), idOf(c)
	dev := func(s *side) string {
		if s == ref {
			return devRef
		}
		return devTC
	}
	r, c = both("POST /api/geofences", "POST", static("/api/geofences"), func(*side) any {
		return map[string]any{"name": "Diff zone", "area": "CIRCLE (48.85 2.35, 250)", "attributes": map[string]any{}}
	})
	ref.ids["geofence:"+idOf(r)], tc.ids["geofence:"+idOf(c)] = "geofence:Z", "geofence:Z"
	geoRef, geoTC := idOf(r), idOf(c)
	both("POST /api/permissions", "POST", static("/api/permissions"), func(s *side) any {
		g := geoRef
		if s == tc {
			g = geoTC
		}
		return fmt.Sprintf(`{"deviceId":%s,"geofenceId":%s}`, dev(s), g)
	})
	r, c = both("POST /api/calendars", "POST", static("/api/calendars"), func(*side) any {
		return map[string]any{"name": "Diff cal", "data": "QkVHSU46VkNBTEVOREFSDQpWRVJTSU9OOjIuMA0KUFJPRElEOi0vL2RpZmYvL0VODQpCRUdJTjpWRVZFTlQNClVJRDpkaWZmDQpEVFNUQVJUOjIwMjUwMTA2VDA4MDAwMFoNCkRURU5EOjIwMjUwMTA2VDE3MDAwMFoNClJSVUxFOkZSRVE9REFJTFkNCkVORDpWRVZFTlQNCkVORDpWQ0FMRU5EQVINCg=="}
	})
	ref.ids["calendar:"+idOf(r)], tc.ids["calendar:"+idOf(c)] = "calendar:C", "calendar:C"
	r, c = both("POST /api/drivers", "POST", static("/api/drivers"), func(*side) any { return map[string]any{"name": "Diff driver", "uniqueId": uid + "-drv"} })
	both("POST /api/maintenance", "POST", static("/api/maintenance"), func(*side) any {
		return map[string]any{"name": "Oil", "type": "totalDistance", "start": 0, "period": 1000}
	})
	// Traccar Client positions: outside → inside → outside, last two above the 30 kn limit
	start := time.Now().UTC().Add(-15 * time.Minute).Truncate(time.Second)
	track := []struct {
		lat, lon, speed float64
	}{{48.8600, 2.3600, 5}, {48.8550, 2.3550, 10}, {48.8501, 2.3501, 12}, {48.8500, 2.3500, 8}, {48.8450, 2.3450, 40},
		{48.8400, 2.3400, 45}, {48.8350, 2.3350, 42}, {48.8300, 2.3300, 0}, {48.8300, 2.3300, 0}}
	for i, p := range track {
		for _, s := range []*side{ref, tc} {
			q := url.Values{"id": {uid}, "lat": {fmt.Sprint(p.lat)}, "lon": {fmt.Sprint(p.lon)}, "speed": {fmt.Sprint(p.speed)},
				"timestamp": {fmt.Sprint(start.Add(time.Duration(i) * time.Minute).Unix())}, "bearing": {"225"}, "altitude": {"35"},
				"accuracy": {"5"}, "batt": {fmt.Sprint(90 - i)}}
			if st := s.osmandSend(q); st != 200 {
				t.Fatalf("%s osmand %d", s.name, st)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	from := url.QueryEscape(start.Add(-time.Minute).Format(time.RFC3339))
	to := url.QueryEscape(start.Add(20 * time.Minute).Format(time.RFC3339))
	posPath := func(s *side) string { return "/api/positions?deviceId=" + dev(s) + "&from=" + from + "&to=" + to }
	// wait for both sides to store all positions and settle events
	eventually(t, 30*time.Second, "positions on both sides", func() bool {
		a, b := ref.call("GET", posPath(ref), nil), tc.call("GET", posPath(tc), nil)
		la, _ := a.Body.([]any)
		lb, _ := b.Body.([]any)
		return len(la) == len(track) && len(lb) == len(track)
	})
	settle, _ := time.ParseDuration(envOr("TRACKCORE_DIFF_SETTLE", "8s"))
	time.Sleep(settle) // asynchronous event consumers (TrackCore outbox, upstream processing)
	// position roles by fix order
	for _, s := range []*side{ref, tc} {
		ex := s.call("GET", posPath(s), nil)
		for i, p := range ex.Body.([]any) {
			s.ids[fmt.Sprintf("position:%v", p.(map[string]any)["id"])] = fmt.Sprintf("position:P%d", i)
		}
	}
	both("GET /api/positions", "GET", posPath, nil)
	both("GET /api/devices/{id}", "GET", func(s *side) string { return "/api/devices/" + dev(s) }, nil)
	both("GET /api/devices", "GET", static("/api/devices"), nil)
	both("GET /api/groups", "GET", static("/api/groups"), nil)
	both("GET /api/geofences", "GET", static("/api/geofences"), nil)
	both("GET /api/calendars", "GET", static("/api/calendars"), nil)
	both("GET /api/drivers", "GET", static("/api/drivers"), nil)
	both("GET /api/maintenance", "GET", static("/api/maintenance"), nil)
	both("GET /api/notifications/types", "GET", static("/api/notifications/types"), nil)
	both("GET /api/notifications/notificators", "GET", static("/api/notifications/notificators"), nil)
	both("GET /api/commands/types", "GET", func(s *side) string { return "/api/commands/types?deviceId=" + dev(s) }, nil)
	rep := func(kind string) func(*side) string {
		return func(s *side) string {
			return "/api/reports/" + kind + "?deviceId=" + dev(s) + "&from=" + from + "&to=" + to
		}
	}
	for _, k := range []string{"route", "events", "summary", "trips", "stops", "geofences"} {
		both("GET /api/reports/"+k, "GET", rep(k), nil)
	}
	both("GET /api/devices/{unknown}", "GET", static("/api/devices/987654"), nil)
	both("POST /api/devices (invalid)", "POST", static("/api/devices"), func(*side) any { return "{bad" })
	ref.http.Jar, tc.http.Jar = nil, nil
	both("GET /api/devices (no session)", "GET", static("/api/devices"), nil)
	both("GET /api/session (no session)", "GET", static("/api/session"), nil)

	// ---- normalise, diff, classify, write report
	var diffs []difference
	rs := rules()
	kinds := map[string]string{"/api/devices": "device", "/api/groups": "group", "/api/geofences": "geofence", "/api/calendars": "calendar",
		"/api/drivers": "driver", "/api/maintenance": "maintenance", "/api/positions": "position", "/api/reports/route": "position",
		"/api/reports/events": "event", "/api/session": "user", "/api/server": "server", "/api/users": "user"}
	for _, res := range results {
		kind := "object"
		for p, k := range kinds {
			if strings.Contains(res.Endpoint, p) {
				kind = k
			}
		}
		if res.Ref.Status != res.TC.Status {
			d := difference{Endpoint: res.Endpoint, Path: "status", Reference: res.Ref.Status, TrackCore: res.TC.Status}
			classify(&d, append([]rule{
				{regexp.MustCompile(`\(invalid\) status`), "accepted", "both reject; TrackCore text body differs"},
				{regexp.MustCompile(`^POST /api/(groups|devices|geofences|calendars|drivers|maintenance|session)`), "bug", "create must succeed like upstream"},
			}, rs...))
			diffs = append(diffs, d)
		}
		a := onlyKnown(ref.normalize(res.Ref.Body, kind, ""), kind)
		b := onlyKnown(tc.normalize(res.TC.Body, kind, ""), kind)
		if kind == "event" {
			a, b = multisetDiff(eventSummary(a), eventSummary(b))
		}
		if setEndpoints[res.Endpoint] {
			a, b = setSummary(a, b)
		}
		if res.Endpoint == "POST /api/session" { // different accounts: compare the shape only
			a, b = keysOf(a), keysOf(b)
		}
		var ds []difference
		diffValues(res.Endpoint, "", a, b, &ds)
		for i := range ds {
			classify(&ds[i], rs)
		}
		diffs = append(diffs, ds...)
	}
	counts := map[string]int{}
	for _, d := range diffs {
		counts[d.Class]++
	}
	writeDiffReport(t, results, diffs, counts, refURL)
	t.Logf("differential run: %d exchanges, %d differences %v (report in tests/compat/report)", len(results), len(diffs), counts)
	for _, d := range diffs {
		if d.Class == "bug" {
			t.Errorf("bug: %s %s ref=%v trackcore=%v (%s)", d.Endpoint, d.Path, d.Reference, d.TrackCore, d.Reason)
		}
	}
}

// onlyKnown drops list items that were not created by this run.
func onlyKnown(v any, kind string) any {
	arr, ok := v.([]any)
	if !ok || kind == "position" || kind == "event" {
		return v
	}
	out := []any{}
	for _, e := range arr {
		if m, ok := e.(map[string]any); ok && m["id"] == kind+":?" {
			continue
		}
		out = append(out, e)
	}
	return out
}

// setEndpoints are catalogues compared as sets (order is not significant).
var setEndpoints = map[string]bool{"GET /api/notifications/types": true, "GET /api/notifications/notificators": true,
	"GET /api/commands/types": true}

// setSummary reduces two catalogues to {missing: [...], extra: [...]} of TrackCore vs reference.
func setSummary(a, b any) (any, any) {
	set := func(v any) map[string]bool {
		out := map[string]bool{}
		if arr, ok := v.([]any); ok {
			for _, e := range arr {
				if m, ok := e.(map[string]any); ok {
					out[fmt.Sprint(m["type"])] = true
				}
			}
		}
		return out
	}
	sa, sb := set(a), set(b)
	var missing, extra []any
	for k := range sa {
		if !sb[k] {
			missing = append(missing, k)
		}
	}
	for k := range sb {
		if !sa[k] {
			extra = append(extra, k)
		}
	}
	sort.Slice(missing, func(i, j int) bool { return fmt.Sprint(missing[i]) < fmt.Sprint(missing[j]) })
	sort.Slice(extra, func(i, j int) bool { return fmt.Sprint(extra[i]) < fmt.Sprint(extra[j]) })
	return map[string]any{"missingInTrackCore": "", "extraInTrackCore": ""},
		map[string]any{"missingInTrackCore": joinAny(missing), "extraInTrackCore": joinAny(extra)}
}

func joinAny(v []any) string {
	parts := make([]string, 0, len(v))
	for _, e := range v {
		parts = append(parts, fmt.Sprint(e))
	}
	return strings.Join(parts, ", ")
}

func orEmpty(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

func keysOf(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k := range m {
		out[k] = "<present>"
	}
	return out
}

// multisetDiff reduces two lists of strings to the elements missing from /
// extra in TrackCore (multiset semantics).
func multisetDiff(a, b any) (any, any) {
	count := func(v any) map[string]int {
		out := map[string]int{}
		if arr, ok := v.([]any); ok {
			for _, e := range arr {
				out[fmt.Sprint(e)]++
			}
		}
		return out
	}
	ca, cb := count(a), count(b)
	var missing, extra []any
	for k, n := range ca {
		for i := cb[k]; i < n; i++ {
			missing = append(missing, k)
		}
	}
	for k, n := range cb {
		for i := ca[k]; i < n; i++ {
			extra = append(extra, k)
		}
	}
	sort.Slice(missing, func(i, j int) bool { return fmt.Sprint(missing[i]) < fmt.Sprint(missing[j]) })
	sort.Slice(extra, func(i, j int) bool { return fmt.Sprint(extra[i]) < fmt.Sprint(extra[j]) })
	return map[string]any{"missingInTrackCore": "", "extraInTrackCore": ""},
		map[string]any{"missingInTrackCore": joinAny(missing), "extraInTrackCore": joinAny(extra)}
}

// eventSummary compares events as a sorted multiset of "type@position/geofence".
func eventSummary(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	var out []any
	for _, e := range arr {
		m, _ := e.(map[string]any)
		out = append(out, fmt.Sprintf("%v@%v/%v", m["type"], m["positionId"], m["geofenceId"]))
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]) < fmt.Sprint(out[j]) })
	return out
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func writeDiffReport(t *testing.T, results []scenarioResult, diffs []difference, counts map[string]int, ref string) {
	dir := "report"
	_ = os.MkdirAll(dir, 0o755)
	doc := map[string]any{"generatedAt": time.Now().UTC().Format(time.RFC3339), "reference": "traccar/traccar:6.17.0 at " + ref,
		"exchanges": len(results), "counts": counts, "differences": diffs, "results": results}
	b, _ := json.MarshalIndent(doc, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "diff-report.json"), b, 0o644)
	var md strings.Builder
	fmt.Fprintf(&md, "# Differential report — TrackCore adapter vs Traccar 6.17.0\n\nGenerated %s against `traccar/traccar:6.17.0` (%s, isolated container, synthetic data).\n\n",
		doc["generatedAt"], ref)
	fmt.Fprintf(&md, "Exchanges: %d. Differences: %d (", len(results), len(diffs))
	ks := make([]string, 0, len(counts))
	for k := range counts {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for i, k := range ks {
		if i > 0 {
			md.WriteString(", ")
		}
		fmt.Fprintf(&md, "%s %d", k, counts[k])
	}
	md.WriteString(").\n\nClasses: **bug** = must be fixed (fails the test); **open** = open gap; **accepted** = accepted difference with reason; **check** = processing-dependent value to review.\n\n")
	md.WriteString("## Status codes\n\n| exchange | reference | trackcore |\n|---|---|---|\n")
	for _, r := range results {
		fmt.Fprintf(&md, "| %s | %d | %d |\n", r.Endpoint, r.Ref.Status, r.TC.Status)
	}
	md.WriteString("\n## Differences\n\n| class | exchange | path | reference | trackcore | reason |\n|---|---|---|---|---|---|\n")
	for _, d := range diffs {
		fmt.Fprintf(&md, "| %s | %s | `%s` | `%v` | `%v` | %s |\n", d.Class, d.Endpoint, d.Path, cell(d.Reference), cell(d.TrackCore), d.Reason)
	}
	_ = os.WriteFile(filepath.Join(dir, "diff-report.md"), []byte(md.String()), 0o644)
}

func cell(v any) string {
	s := fmt.Sprint(v)
	if b, err := json.Marshal(v); err == nil {
		s = string(b)
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}
