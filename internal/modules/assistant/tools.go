package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/core/contracts"
)

// Read-only fleet tools. Every tool that needs data calls the native API
// in-process with the requesting user's principal (native.go), so a call for
// an object outside the user's permission set (another user's device, another
// tenant's id) gets the same 404 the UI would — reported to the model as
// "not found or not accessible". There are no write or command tools.

// toolEnv is the per-chat execution context of the tools.
type toolEnv struct {
	ctx    context.Context // carries the principal
	native *nativeClient
	prefs  userPrefs
	now    time.Time
}

// toolSpec declares one tool.
type toolSpec struct {
	Name        string
	Description string
	Schema      map[string]any
	// Summary is the localized, human-readable activity line for the UI.
	Summary map[string]string
	Run     func(e *toolEnv, in map[string]any) (any, error)
}

// toolError is an error reported to the model as is_error content.
type toolError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *toolError) Error() string { return e.Code + ": " + e.Message }

func badInput(msg string) error { return &toolError{Code: "invalid_input", Message: msg} }

// Bounds of what is sent back to the model.
const (
	maxToolResultBytes = 16 << 10
	defaultListLimit   = 50
)

// eventTypeEnum is the event type registry (contracts.EventTypes), sorted so
// the tool schema stays deterministic. ("allEvents" is a notification rule
// pseudo-type, not an event type, so it is not offered as a filter.)
var eventTypeEnum = func() []string {
	out := append([]string(nil), contracts.EventTypes...)
	sort.Strings(out)
	return out
}()

// toolSpecs returns the tools sorted by name (deterministic: the tool list is
// part of the cached prompt prefix).
func toolSpecs() []toolSpec {
	ts := []toolSpec{
		{
			Name: "list_devices",
			Description: "List the user's devices (vehicles/trackers) with connection status and last update time. " +
				"Call this first whenever the user names a vehicle, asks how many devices there are or which are online/offline, " +
				"or you need a device id for another tool.",
			Schema: objSchema(map[string]any{
				"query":   strProp("Case-insensitive search in name, unique id, phone, model or contact."),
				"status":  enumProp("Filter by connection status.", "online", "offline", "unknown"),
				"groupId": uuidProp("Only devices of this group."),
				"limit":   intProp("Maximum devices to return (default 50).", 1, 200),
			}),
			Summary: map[string]string{"id": "Mengambil daftar perangkat", "en": "Fetching device list"},
			Run:     runListDevices,
		},
		{
			Name: "get_live_status",
			Description: "Current live snapshot: last position (latitude/longitude, address), speed, course, connection " +
				"(online/offline/unknown) and motion (moving/idle/stopped) of devices, plus fleet totals. Call this for " +
				"'where is ...', 'is ... moving', 'which vehicles are moving now'.",
			Schema: objSchema(map[string]any{
				"deviceIds":  uuidList("Only these devices (ids from list_devices).", 50),
				"query":      strProp("Search in name, unique id, phone, model or contact."),
				"connection": enumProp("Filter by connection status.", "online", "offline", "unknown"),
				"motion":     enumProp("Filter by motion state.", "moving", "idle", "stopped", "unknown"),
				"limit":      intProp("Maximum devices to return (default 50).", 1, 200),
			}),
			Summary: map[string]string{"id": "Memeriksa status langsung armada", "en": "Checking live fleet status"},
			Run:     runLiveStatus,
		},
		{
			Name:        "get_device_details",
			Description: "Full details of one device: identifiers, model, category, group, phone/contact, status, last update and attributes.",
			Schema:      objSchema(map[string]any{"deviceId": uuidProp("Device id.")}, "deviceId"),
			Summary:     map[string]string{"id": "Mengambil detail perangkat", "en": "Fetching device details"},
			Run:         runDeviceDetails,
		},
		{
			Name:        "get_trips",
			Description: "Trips (driving segments) of one or more devices in a time range: start/end time and address, distance, duration, average/max speed.",
			Schema:      rangeSchema("deviceIds", uuidList("Devices (1-10).", 10)),
			Summary:     map[string]string{"id": "Mengambil data perjalanan", "en": "Fetching trips"},
			Run:         func(e *toolEnv, in map[string]any) (any, error) { return runDeviceRange(e, in, "/trips") },
		},
		{
			Name:        "get_stops",
			Description: "Stops (parking periods) of one or more devices in a time range: start/end time, duration, location/address.",
			Schema:      rangeSchema("deviceIds", uuidList("Devices (1-10).", 10)),
			Summary:     map[string]string{"id": "Mengambil data pemberhentian", "en": "Fetching stops"},
			Run:         func(e *toolEnv, in map[string]any) (any, error) { return runDeviceRange(e, in, "/stops") },
		},
		{
			Name:        "get_events",
			Description: "Events (alarms, overspeed, geofence enter/exit, ignition on/off, online/offline, maintenance...) in a time range, optionally for some devices and types.",
			Schema: objSchema(map[string]any{
				"deviceIds": uuidList("Only these devices (omit for all visible devices).", 20),
				"types":     enumList("Event types (omit for all).", 10, eventTypeEnum...),
				"from":      timeProp("Range start."),
				"to":        timeProp("Range end."),
				"limit":     intProp("Maximum events (default 100).", 1, 500),
			}, "from", "to"),
			Summary: map[string]string{"id": "Mengambil daftar kejadian", "en": "Fetching events"},
			Run:     runEvents,
		},
		{
			Name: "get_route_summary",
			Description: "Statistics of one device's position history in a time range: distance, driving duration, max/average speed, " +
				"number of points, stops and events, first and last fix. Use for 'how far did ... drive'.",
			Schema:  rangeSchema("deviceId", uuidProp("Device id.")),
			Summary: map[string]string{"id": "Menghitung ringkasan rute", "en": "Summarizing route history"},
			Run:     runRouteSummary,
		},
		{
			Name: "get_summary_report",
			Description: "Summary report per device (distance, engine hours, max/average speed, fuel, odometer) for devices and/or groups over a range " +
				"or a calendar period computed in the user's timezone.",
			Schema: objSchema(map[string]any{
				"deviceIds": uuidList("Devices.", 50),
				"groupIds":  uuidList("Groups (all their devices).", 20),
				"period":    enumProp("Calendar period instead of from/to.", "today", "yesterday", "thisWeek", "previousWeek", "thisMonth", "previousMonth"),
				"from":      timeProp("Range start (when no period)."),
				"to":        timeProp("Range end (when no period)."),
				"daily":     map[string]any{"type": "boolean", "description": "Split the summary per day."},
			}),
			Summary: map[string]string{"id": "Menyusun laporan ringkasan", "en": "Building summary report"},
			Run:     runSummaryReport,
		},
		{
			Name:        "list_geofences",
			Description: "List geofences (named areas) the user can see, optionally only those linked to a device.",
			Schema: objSchema(map[string]any{
				"query":    strProp("Search in the geofence name."),
				"deviceId": uuidProp("Only geofences linked to this device."),
				"limit":    intProp("Maximum geofences (default 50).", 1, 200),
			}),
			Summary: map[string]string{"id": "Mengambil daftar geofence", "en": "Fetching geofences"},
			Run:     runGeofences,
		},
		{
			Name:        "get_geofence_visits",
			Description: "Geofence visits (enter time, exit time, dwell duration) in a time range for devices and/or geofences.",
			Schema: objSchema(map[string]any{
				"deviceIds":   uuidList("Devices.", 20),
				"geofenceIds": uuidList("Geofences.", 20),
				"from":        timeProp("Range start."),
				"to":          timeProp("Range end."),
				"limit":       intProp("Maximum visits (default 100).", 1, 500),
			}, "from", "to"),
			Summary: map[string]string{"id": "Mengambil kunjungan geofence", "en": "Fetching geofence visits"},
			Run:     runGeofenceVisits,
		},
		{
			Name:        "get_maintenance_status",
			Description: "Maintenance plans of one device and how close each is to being due (odometer/engine hours/time).",
			Schema:      objSchema(map[string]any{"deviceId": uuidProp("Device id.")}, "deviceId"),
			Summary:     map[string]string{"id": "Memeriksa status perawatan", "en": "Checking maintenance status"},
			Run:         runMaintenance,
		},
		{
			Name:        "list_drivers",
			Description: "List drivers the user can see, optionally those linked to a device.",
			Schema: objSchema(map[string]any{
				"query":    strProp("Search in the driver name or identifier."),
				"deviceId": uuidProp("Only drivers linked to this device."),
				"limit":    intProp("Maximum drivers (default 50).", 1, 200),
			}),
			Summary: map[string]string{"id": "Mengambil daftar pengemudi", "en": "Fetching drivers"},
			Run:     runDrivers,
		},
		{
			Name:        "geocode_address",
			Description: "Reverse geocoding: street address of a latitude/longitude (use when a position has no address).",
			Schema: objSchema(map[string]any{
				"latitude":  numProp("Latitude in degrees.", -90, 90),
				"longitude": numProp("Longitude in degrees.", -180, 180),
			}, "latitude", "longitude"),
			Summary: map[string]string{"id": "Mencari alamat", "en": "Looking up address"},
			Run:     runGeocode,
		},
		{
			Name: "server_time",
			Description: "Current server time and the user's timezone with ready-made UTC boundaries of today, yesterday, this week and this month. " +
				"Call this before any time-range tool when the user says today/yesterday/this week (hari ini, kemarin, minggu ini).",
			Schema:  objSchema(map[string]any{}),
			Summary: map[string]string{"id": "Memeriksa waktu server", "en": "Checking server time"},
			Run:     runServerTime,
		},
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Name < ts[j].Name })
	return ts
}

func rangeSchema(devKey string, devProp map[string]any) map[string]any {
	return objSchema(map[string]any{devKey: devProp, "from": timeProp("Range start."), "to": timeProp("Range end.")}, devKey, "from", "to")
}

// toolDefs converts specs into provider tool definitions.
func toolDefs(specs []toolSpec) []toolDef {
	out := make([]toolDef, len(specs))
	for i, s := range specs {
		out[i] = toolDef{Name: s.Name, Description: s.Description, Schema: s.Schema}
	}
	return out
}

// execute validates the raw input against the tool schema and runs the tool.
// The returned content is bounded (maxToolResultBytes).
func (e *toolEnv) execute(spec *toolSpec, raw string) (string, bool) {
	if spec == nil {
		return mustJSON(toolError{Code: "unknown_tool", Message: "no such tool"}), true
	}
	obj, problems, okJSON := validateInput(spec.Schema, raw)
	if !okJSON {
		// Eager input streaming disables server-side validation: never run a
		// tool on unparseable input, hand it back so the model can retry.
		return mustJSON(map[string]string{"INVALID_JSON": truncate(raw, 2000)}), true
	}
	if len(problems) > 0 {
		return mustJSON(map[string]any{"error": "invalid_input", "problems": problems}), true
	}
	v, err := spec.Run(e, obj)
	if err != nil {
		return mustJSON(toolErrorFor(err)), true
	}
	return fitJSON(v, maxToolResultBytes), false
}

func toolErrorFor(err error) toolError {
	var te *toolError
	if errors.As(err, &te) {
		return *te
	}
	var ne *nativeError
	if errors.As(err, &ne) {
		switch ne.Status {
		case http.StatusNotFound:
			if ne.Message == "route not found" {
				return toolError{Code: "unavailable", Message: "this data source is disabled on this server"}
			}
			return toolError{Code: "not_found", Message: "not found or not accessible to this user"}
		case http.StatusForbidden:
			return toolError{Code: "forbidden", Message: "the user is not allowed to read this data"}
		case http.StatusUnprocessableEntity, http.StatusBadRequest:
			return toolError{Code: "invalid_input", Message: truncate(ne.Message, 300)}
		case http.StatusServiceUnavailable:
			return toolError{Code: "unavailable", Message: "data source temporarily unavailable"}
		default:
			return toolError{Code: "failed", Message: fmt.Sprintf("request failed (%d)", ne.Status)}
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return toolError{Code: "timeout", Message: "the lookup timed out"}
	}
	return toolError{Code: "failed", Message: "lookup failed"}
}

// ---------------------------------------------------------------- inputs

func getStr(in map[string]any, k string) string { s, _ := in[k].(string); return s }

func getInt(in map[string]any, k string, def int) int {
	if n, ok := in[k].(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return def
}

func getFloat(in map[string]any, k string) float64 {
	if n, ok := in[k].(json.Number); ok {
		f, _ := n.Float64()
		return f
	}
	return 0
}

func getStrs(in map[string]any, k string) []string {
	a, _ := in[k].([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// parseTime accepts RFC 3339, local date-times (user timezone) and dates.
func (e *toolEnv) parseTime(field, s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, l := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), nil
		}
	}
	for _, l := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, s, e.prefs.loc()); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, badInput(field + " must be an ISO-8601 date-time")
}

func (e *toolEnv) timeRange(in map[string]any, q url.Values) error {
	from, err := e.parseTime("from", getStr(in, "from"))
	if err != nil {
		return err
	}
	to, err := e.parseTime("to", getStr(in, "to"))
	if err != nil {
		return err
	}
	if !to.After(from) {
		return badInput("to must be after from")
	}
	q.Set("from", from.Format(time.RFC3339))
	q.Set("to", to.Format(time.RFC3339))
	return nil
}

func addAll(q url.Values, k string, vals []string) {
	for _, v := range vals {
		q.Add(k, v)
	}
}

// ---------------------------------------------------------------- tools

func runListDevices(e *toolEnv, in map[string]any) (any, error) {
	limit := getInt(in, "limit", defaultListLimit)
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	for _, k := range []string{"query", "status", "groupId"} {
		if v := getStr(in, k); v != "" {
			name := k
			if k == "query" {
				name = "q"
			}
			q.Set(name, v)
		}
	}
	var res struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := e.native.get(e.ctx, "/devices", q, &res); err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, d := range res.Items {
		items = append(items, pick(d, "id", "name", "uniqueId", "status", "lastUpdate", "category", "model", "groupId", "disabled"))
	}
	return map[string]any{"devices": items, "count": len(items), "moreAvailable": res.NextCursor != ""}, nil
}

func runLiveStatus(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{}
	if v := getStr(in, "query"); v != "" {
		q.Set("q", v)
	}
	if v := getStr(in, "connection"); v != "" {
		q.Set("status", v)
	}
	if v := getStr(in, "motion"); v != "" {
		q.Set("motion", v)
	}
	var snap struct {
		Devices    []map[string]any `json:"devices"`
		ServerTime any              `json:"serverTime"`
	}
	if err := e.native.get(e.ctx, "/tracking/snapshot", q, &snap); err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range getStrs(in, "deviceIds") {
		want[strings.ToLower(id)] = true
	}
	limit := getInt(in, "limit", defaultListLimit)
	conn, motion := map[string]int{}, map[string]int{}
	var out []map[string]any
	for _, d := range snap.Devices {
		conn[fmt.Sprint(d["connection"])]++
		motion[fmt.Sprint(d["motion"])]++
		if len(want) > 0 && !want[strings.ToLower(fmt.Sprint(d["id"]))] {
			continue
		}
		if len(out) >= limit {
			continue
		}
		out = append(out, pick(d, "id", "name", "connection", "motion", "lastUpdate", "fixTime", "latitude", "longitude",
			"speed", "course", "address", "valid", "sensors"))
	}
	if out == nil {
		out = []map[string]any{}
	}
	res := map[string]any{"serverTime": snap.ServerTime, "devices": out, "returned": len(out),
		"fleetTotals": map[string]any{"devices": len(snap.Devices), "connection": conn, "motion": motion}}
	if len(want) > len(out) {
		res["note"] = "some requested devices were not found or are not accessible"
	}
	return res, nil
}

func runDeviceDetails(e *toolEnv, in map[string]any) (any, error) {
	var d map[string]any
	if err := e.native.get(e.ctx, "/devices/"+url.PathEscape(getStr(in, "deviceId")), nil, &d); err != nil {
		return nil, err
	}
	delete(d, "legacyId")
	return d, nil
}

func runDeviceRange(e *toolEnv, in map[string]any, path string) (any, error) {
	ids := getStrs(in, "deviceIds")
	if len(ids) == 0 {
		return nil, badInput("deviceIds must name at least one device")
	}
	q := url.Values{}
	addAll(q, "deviceId", ids)
	if err := e.timeRange(in, q); err != nil {
		return nil, err
	}
	var res struct {
		Items []any `json:"items"`
	}
	if err := e.native.get(e.ctx, path, q, &res); err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []any{}
	}
	return map[string]any{"items": res.Items, "count": len(res.Items), "from": q.Get("from"), "to": q.Get("to")}, nil
}

func runEvents(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"limit": {strconv.Itoa(getInt(in, "limit", 100))}}
	addAll(q, "deviceId", getStrs(in, "deviceIds"))
	addAll(q, "type", getStrs(in, "types"))
	if err := e.timeRange(in, q); err != nil {
		return nil, err
	}
	var res struct {
		Items      []any  `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := e.native.get(e.ctx, "/events", q, &res); err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []any{}
	}
	return map[string]any{"events": res.Items, "count": len(res.Items), "moreAvailable": res.NextCursor != "",
		"from": q.Get("from"), "to": q.Get("to")}, nil
}

func runRouteSummary(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"deviceId": {getStr(in, "deviceId")}, "simplify": {"true"}}
	if err := e.timeRange(in, q); err != nil {
		return nil, err
	}
	var r struct {
		Points   []map[string]any `json:"points"`
		Stops    []any            `json:"stops"`
		Events   []any            `json:"events"`
		Stats    map[string]any   `json:"stats"`
		Timeline map[string]any   `json:"timeline"`
	}
	if err := e.native.get(e.ctx, "/history/route", q, &r); err != nil {
		return nil, err
	}
	out := map[string]any{"deviceId": getStr(in, "deviceId"), "from": q.Get("from"), "to": q.Get("to"),
		"stats": r.Stats, "timeline": r.Timeline, "stops": len(r.Stops), "events": len(r.Events)}
	if n := len(r.Points); n > 0 {
		out["firstPoint"] = pick(r.Points[0], "t", "lat", "lon", "speed")
		out["lastPoint"] = pick(r.Points[n-1], "t", "lat", "lon", "speed")
	} else {
		out["note"] = "no positions in this range"
	}
	return out, nil
}

func runSummaryReport(e *toolEnv, in map[string]any) (any, error) {
	devs, groups := getStrs(in, "deviceIds"), getStrs(in, "groupIds")
	if len(devs) == 0 && len(groups) == 0 {
		return nil, badInput("give deviceIds or groupIds")
	}
	q := url.Values{"format": {"json"}, "timezone": {e.prefs.tzName()}}
	addAll(q, "deviceId", devs)
	addAll(q, "groupId", groups)
	if p := getStr(in, "period"); p != "" {
		q.Set("period", p)
	} else if err := e.timeRange(in, q); err != nil {
		return nil, err
	}
	if b, ok := in["daily"].(bool); ok && b {
		q.Set("daily", "true")
	}
	var rep any
	if err := e.native.get(e.ctx, "/reports/summary", q, &rep); err != nil {
		return nil, err
	}
	return map[string]any{"report": rep, "timezone": q.Get("timezone")}, nil
}

func runGeofences(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"limit": {strconv.Itoa(getInt(in, "limit", defaultListLimit))}}
	if v := getStr(in, "query"); v != "" {
		q.Set("q", v)
	}
	if v := getStr(in, "deviceId"); v != "" {
		q.Set("deviceId", v)
	}
	var res struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := e.native.get(e.ctx, "/geofences", q, &res); err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, g := range res.Items {
		items = append(items, pick(g, "id", "name", "description", "type", "radius", "speedLimit", "calendarId"))
	}
	return map[string]any{"geofences": items, "count": len(items), "moreAvailable": res.NextCursor != ""}, nil
}

func runGeofenceVisits(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"limit": {strconv.Itoa(getInt(in, "limit", 100))}}
	addAll(q, "deviceId", getStrs(in, "deviceIds"))
	addAll(q, "geofenceId", getStrs(in, "geofenceIds"))
	if err := e.timeRange(in, q); err != nil {
		return nil, err
	}
	var res struct {
		Items      []any  `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := e.native.get(e.ctx, "/geofences/visits", q, &res); err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []any{}
	}
	return map[string]any{"visits": res.Items, "count": len(res.Items), "moreAvailable": res.NextCursor != ""}, nil
}

func runMaintenance(e *toolEnv, in map[string]any) (any, error) {
	var res any
	err := e.native.get(e.ctx, "/maintenance/status", url.Values{"deviceId": {getStr(in, "deviceId")}}, &res)
	return res, err
}

func runDrivers(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"limit": {strconv.Itoa(getInt(in, "limit", defaultListLimit))}}
	if v := getStr(in, "query"); v != "" {
		q.Set("q", v)
	}
	if v := getStr(in, "deviceId"); v != "" {
		q.Set("deviceId", v)
	}
	var res struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := e.native.get(e.ctx, "/drivers", q, &res); err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(res.Items))
	for _, d := range res.Items {
		items = append(items, pick(d, "id", "name", "uniqueId", "attributes"))
	}
	return map[string]any{"drivers": items, "count": len(items), "moreAvailable": res.NextCursor != ""}, nil
}

func runGeocode(e *toolEnv, in map[string]any) (any, error) {
	q := url.Values{"lat": {strconv.FormatFloat(getFloat(in, "latitude"), 'f', 6, 64)},
		"lon": {strconv.FormatFloat(getFloat(in, "longitude"), 'f', 6, 64)}, "lang": {e.prefs.Language}}
	var res map[string]any
	if err := e.native.get(e.ctx, "/location/geocode", q, &res); err != nil {
		return nil, err
	}
	return pick(res, "address", "latitude", "longitude"), nil
}

func runServerTime(e *toolEnv, _ map[string]any) (any, error) {
	loc := e.prefs.loc()
	now := e.now.In(loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	wd := (int(day.Weekday()) + 6) % 7 // Monday = 0
	week := day.AddDate(0, 0, -wd)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	u := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	return map[string]any{
		"serverTimeUtc": u(e.now), "timezone": e.prefs.tzName(), "localTime": now.Format(time.RFC3339),
		"weekday":   now.Weekday().String(),
		"today":     map[string]string{"from": u(day), "to": u(day.AddDate(0, 0, 1))},
		"yesterday": map[string]string{"from": u(day.AddDate(0, 0, -1)), "to": u(day)},
		"thisWeek":  map[string]string{"from": u(week), "to": u(week.AddDate(0, 0, 7))},
		"thisMonth": map[string]string{"from": u(month), "to": u(month.AddDate(0, 1, 0))},
	}, nil
}

// ---------------------------------------------------------------- shaping

// pick copies the listed keys that are present.
func pick(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			out[k] = v
		}
	}
	return out
}

// droppedKeys never reach the model (internal ids, bulky raw data).
var droppedKeys = map[string]bool{"tenantId": true, "legacyId": true, "network": true, "geometry": true, "area": true}

// fitJSON marshals v, pruning long arrays and strings until the result fits
// maxBytes. Truncated arrays end with a "…(+N more)" marker so the model
// knows data is missing.
func fitJSON(v any, maxBytes int) string {
	b, err := json.Marshal(v)
	if err != nil {
		return mustJSON(toolError{Code: "failed", Message: "unencodable result"})
	}
	var generic any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return mustJSON(toolError{Code: "failed", Message: "unencodable result"})
	}
	for _, lim := range []struct{ items, str int }{{100, 400}, {50, 300}, {25, 200}, {10, 120}, {5, 80}, {2, 60}} {
		out, _ := json.Marshal(prune(generic, lim.items, lim.str, 0))
		if len(out) <= maxBytes {
			return string(out)
		}
	}
	return mustJSON(toolError{Code: "too_large", Message: "the result is too large; narrow the query (fewer devices or a shorter range)"})
}

func prune(v any, items, strMax, depth int) any {
	if depth > 12 {
		return "…"
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if droppedKeys[k] {
				continue
			}
			out[k] = prune(val, items, strMax, depth+1)
		}
		return out
	case []any:
		n := len(x)
		keep := n
		if keep > items {
			keep = items
		}
		out := make([]any, 0, keep+1)
		for _, val := range x[:keep] {
			out = append(out, prune(val, items, strMax, depth+1))
		}
		if n > keep {
			out = append(out, fmt.Sprintf("…(+%d more not shown)", n-keep))
		}
		return out
	case string:
		return truncate(x, strMax)
	}
	return v
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
