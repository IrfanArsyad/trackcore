package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
)

func TestToolSchemasStrictAndSorted(t *testing.T) {
	specs := toolSpecs()
	want := []string{"geocode_address", "get_device_details", "get_events", "get_geofence_visits", "get_live_status",
		"get_maintenance_status", "get_route_summary", "get_stops", "get_summary_report", "get_trips", "list_devices",
		"list_drivers", "list_geofences", "server_time"}
	if len(specs) != len(want) {
		t.Fatalf("tools: %d", len(specs))
	}
	var walk func(path string, s map[string]any)
	walk = func(path string, s map[string]any) {
		if s["type"] == "object" {
			if s["additionalProperties"] != false {
				t.Errorf("%s: additionalProperties must be false", path)
			}
			props, _ := s["properties"].(map[string]any)
			for k, p := range props {
				walk(path+"."+k, p.(map[string]any))
			}
		}
		if s["type"] == "array" {
			walk(path+"[]", s["items"].(map[string]any))
		}
	}
	for i, s := range specs {
		if s.Name != want[i] {
			t.Errorf("tool %d = %s, want %s (sorted)", i, s.Name, want[i])
		}
		if s.Summary["id"] == "" || s.Summary["en"] == "" || s.Description == "" {
			t.Errorf("%s: missing description/summary", s.Name)
		}
		walk(s.Name, s.Schema)
		if _, err := json.Marshal(s.Schema); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"command", "send", "delete", "update", "create"} {
			if strings.Contains(s.Name, bad) {
				t.Errorf("write-like tool %s", s.Name)
			}
		}
	}
}

func TestValidateInput(t *testing.T) {
	schema := toolSpecs()[1].Schema // get_device_details
	if _, probs, ok := validateInput(schema, `{"deviceId":"`+uuid.NewString()+`"}`); !ok || len(probs) > 0 {
		t.Fatalf("valid input rejected: %v", probs)
	}
	cases := map[string]string{
		`{}`:               "missing required",
		`{"deviceId":"x"}`: "UUID",
		`{"deviceId":"` + uuid.NewString() + `","x":1}`: "unknown property",
		`[]`: "must be an object",
	}
	for in, want := range cases {
		_, probs, ok := validateInput(schema, in)
		if !ok || len(probs) == 0 || !strings.Contains(strings.Join(probs, ";"), want) {
			t.Errorf("%s: %v (want %q)", in, probs, want)
		}
	}
	for _, bad := range []string{`{"deviceId":`, `{"deviceId":"a"}{}`, `{"a":"unterminated`} {
		if _, _, ok := validateInput(schema, bad); ok {
			t.Errorf("invalid JSON accepted: %s", bad)
		}
	}
	ev := toolSpecs()[2].Schema // get_events
	if _, probs, _ := validateInput(ev, `{"from":"a","to":"b","types":["explode"],"limit":9999}`); len(probs) != 2 {
		t.Errorf("enum/maximum not enforced: %v", probs)
	}
	if _, probs, _ := validateInput(ev, `{"from":"a","to":"b","limit":1.5}`); len(probs) != 1 {
		t.Errorf("integer not enforced: %v", probs)
	}
}

func TestExecuteNeverRunsInvalidInput(t *testing.T) {
	ran := false
	spec := &toolSpec{Name: "x", Schema: objSchema(map[string]any{"a": strProp("a")}, "a"),
		Run: func(*toolEnv, map[string]any) (any, error) { ran = true; return "ok", nil }}
	e := &toolEnv{ctx: context.Background(), native: &nativeClient{}}
	out, isErr := e.execute(spec, `{"a":"tru`)
	if !isErr || ran || !strings.Contains(out, "INVALID_JSON") || !json.Valid([]byte(out)) {
		t.Fatalf("invalid JSON: %s %v %v", out, isErr, ran)
	}
	out, isErr = e.execute(spec, `{"b":"x"}`)
	if !isErr || ran || !strings.Contains(out, "invalid_input") {
		t.Fatalf("schema violation: %s", out)
	}
	out, isErr = e.execute(spec, `{"a":"x"}`)
	if isErr || !ran || out != `"ok"` {
		t.Fatalf("valid: %s", out)
	}
	if out, isErr := e.execute(nil, `{}`); !isErr || !strings.Contains(out, "unknown_tool") {
		t.Fatalf("unknown tool: %s", out)
	}
}

func TestFitJSONBoundsResults(t *testing.T) {
	items := make([]map[string]any, 1000)
	for i := range items {
		items[i] = map[string]any{"name": strings.Repeat("n", 1000), "tenantId": "secret-tenant", "i": i}
	}
	out := fitJSON(map[string]any{"items": items}, maxToolResultBytes)
	if len(out) > maxToolResultBytes || !json.Valid([]byte(out)) {
		t.Fatalf("size %d", len(out))
	}
	if !strings.Contains(out, "more not shown") || strings.Contains(out, "secret-tenant") {
		t.Fatalf("truncation marker / dropped keys: %.300s", out)
	}
}

func TestParseTimeUsesUserTimezone(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	e := &toolEnv{prefs: userPrefs{location: loc}}
	got, err := e.parseTime("from", "2026-11-26")
	if err != nil || !got.Equal(time.Date(2026, 11, 25, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("date: %v %v", got, err)
	}
	got, _ = e.parseTime("from", "2026-11-26T08:00:00Z")
	if !got.Equal(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("rfc3339: %v", got)
	}
	if _, err := e.parseTime("from", "kemarin"); err == nil {
		t.Fatal("garbage accepted")
	}
	now := time.Date(2026, 11, 27, 3, 0, 0, 0, time.UTC) // 10:00 WIB, Friday
	v, _ := runServerTime(&toolEnv{prefs: userPrefs{location: loc}, now: now}, nil)
	m := v.(map[string]any)
	if m["yesterday"].(map[string]string)["from"] != "2026-11-25T17:00:00Z" || m["weekday"] != "Friday" {
		t.Fatalf("server_time: %v", m)
	}
}

func TestBuildHistoryPairsAndBounds(t *testing.T) {
	msgs := []Message{{Role: "user", Text: "a"}, {Role: "assistant", Text: "b"}, {Role: "user", Text: "orphan"},
		{Role: "user", Text: "c"}, {Role: "assistant", Text: ""}, {Role: "user", Text: "d"}, {Role: "assistant", Text: "e"}}
	h := buildHistory(msgs)
	if len(h) != 4 || h[0].Text != "a" || h[3].Text != "e" {
		t.Fatalf("history: %+v", h)
	}
	if got := titleOf("  hello\n\n  world  " + strings.Repeat("x", 200)); len([]rune(got)) != titleRunes+1 || strings.Contains(got, "\n") {
		t.Fatalf("title: %q", got)
	}
}

func TestNativeClientRequiresPrincipal(t *testing.T) {
	n := &nativeClient{}
	if err := n.get(context.Background(), "/devices", nil, nil); err != errNoNative {
		t.Fatalf("unwired: %v", err)
	}
	var seen *auth.Principal
	n.set(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = auth.FromContext(r.Context())
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"device not found"}}`))
	}))
	if err := n.get(context.Background(), "/devices", nil, nil); err == nil {
		t.Fatal("no principal accepted")
	}
	p := &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Role: auth.RoleViewer}
	err := n.get(auth.WithPrincipal(context.Background(), p), "/devices/x", nil, nil)
	ne, ok := err.(*nativeError)
	if !ok || ne.Status != 404 || seen != p {
		t.Fatalf("principal not propagated / error not decoded: %v", err)
	}
	if te := toolErrorFor(err); te.Code != "not_found" {
		t.Fatalf("tool error: %+v", te)
	}
}

func TestProvidersNeverExposeSecrets(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	s := NewService(Deps{Config: config.AssistantConfig{Enabled: true, DefaultProvider: "c", Providers: []config.AssistantProvider{
		{ID: "c", Name: "Claude", Type: "anthropic", Model: "claude-opus-5-5", APIKey: config.SecretRef{Value: "sk-ant-SECRET"}},
		{ID: "o", Type: "openai", Model: "gpt", BaseURL: srv.URL + "/v1", APIKey: config.SecretRef{Value: "sk-oa-SECRET"}},
		{ID: "nokey", Type: "anthropic", Model: "claude-opus-5-5"},
	}}, Egress: testPolicy()})
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: uuid.New(), Language: "id"})
	info, err := s.GetInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(info)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), srv.URL) || strings.Contains(string(b), "nokey") {
		t.Fatalf("info leaks: %s", b)
	}
	if !info.Enabled || len(info.Providers) != 2 || info.DefaultProvider != "c" || !strings.Contains(info.DataNotice, "penyedia AI") {
		t.Fatalf("info: %s", b)
	}
	// a base URL blocked by the egress policy makes the provider unusable
	blocked := NewService(Deps{Config: config.AssistantConfig{Enabled: true, Providers: []config.AssistantProvider{
		{ID: "local", Type: "openai", Model: "llama", BaseURL: "http://127.0.0.1:11434/v1"}}}})
	if blocked.providers["local"].Configured() {
		t.Fatal("private base URL accepted without egress.allowPrivate/allowHosts")
	}
}
