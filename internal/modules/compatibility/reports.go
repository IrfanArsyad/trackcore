package compatibility

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Upstream reports (ReportResource): GET /api/reports/<kind>?deviceId=..&
// groupId=..&from=&to= (JSON), /api/reports/<kind>/xlsx (spreadsheet; also
// Accept: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet)
// and /api/reports/<kind>/mail (asynchronous e-mail, not supported).
// Units: speeds knots, distances metres, durations and engine hours ms.

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func msFromSeconds(v any) int64 { return int64(numOr(v, 0) * 1000) }

func knotsOf(v any) any { return jnum(Knots(numOr(v, 0))) }

func reportBase(x *xf, n obj) obj {
	return obj{"deviceId": x.legacy(KindDevice, n["deviceId"]), "deviceName": n["deviceName"],
		"distance": numOr(n["distance"], 0), "averageSpeed": knotsOf(n["averageSpeed"]), "maxSpeed": knotsOf(n["maxSpeed"]),
		"spentFuel": numOr(n["spentFuel"], 0), "startOdometer": numOr(n["startOdometer"], 0),
		"endOdometer": numOr(n["endOdometer"], 0), "startTime": upTime(n["startTime"]), "endTime": upTime(n["endTime"])}
}

var reportItemUp = map[string]func(x *xf, n obj) obj{
	"route":  positionUp,
	"events": eventUp,
	"trips": func(x *xf, n obj) obj {
		o := reportBase(x, n)
		o["business"] = false
		o["startPositionId"], o["endPositionId"] = int64Of(n["startPositionId"]), int64Of(n["endPositionId"])
		o["startLat"], o["startLon"] = numOr(n["startLat"], 0), numOr(n["startLon"], 0)
		o["endLat"], o["endLon"] = numOr(n["endLat"], 0), numOr(n["endLon"], 0)
		o["startAddress"], o["endAddress"] = nullable(n["startAddress"]), nullable(n["endAddress"])
		o["duration"] = msFromSeconds(n["duration"])
		o["driverUniqueId"], o["driverName"] = nullable(n["driverUniqueId"]), nullable(n["driverName"])
		return o
	},
	"stops": func(x *xf, n obj) obj {
		o := reportBase(x, n)
		o["positionId"] = int64Of(n["positionId"])
		o["latitude"], o["longitude"] = numOr(n["latitude"], 0), numOr(n["longitude"], 0)
		o["address"] = nullable(n["address"])
		o["duration"] = msFromSeconds(n["duration"])
		o["engineHours"] = msFromSeconds(n["engineHours"])
		return o
	},
	"summary": func(x *xf, n obj) obj {
		o := reportBase(x, n)
		o["engineHours"] = msFromSeconds(n["engineHours"])
		o["startHours"] = msFromSeconds(n["startHours"])
		o["endHours"] = msFromSeconds(n["endHours"])
		return o
	},
	"geofences": func(x *xf, n obj) obj {
		o := reportBase(x, n)
		o["geofenceId"] = x.legacy(KindGeofence, n["geofenceId"])
		return o
	},
	"combined": func(x *xf, n obj) obj {
		var evs, pos []obj
		for _, e := range anySlice(n["events"]) {
			evs = append(evs, eventUp(x, mapOf(e)))
		}
		for _, p := range anySlice(n["positions"]) {
			pos = append(pos, positionUp(x, mapOf(p)))
		}
		if evs == nil {
			evs = []obj{}
		}
		if pos == nil {
			pos = []obj{}
		}
		route := n["route"]
		if route == nil {
			route = []any{}
		}
		return obj{"deviceId": x.legacy(KindDevice, n["deviceId"]), "route": route, "events": evs, "positions": pos}
	},
}

var reportRefs = map[string]Kind{"deviceId": KindDevice, "geofenceId": KindGeofence, "maintenanceId": KindMaintenance,
	"geofenceIds": KindGeofence}

func (m *Module) report(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		qv := r.URL.Query()
		nq := url.Values{}
		if err := devicesQuery(x, qv["deviceId"], nq); err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		for _, g := range qv["groupId"] {
			id, err := x.uuid(KindGroup, int64Of(g))
			if err != nil {
				m.fail(w, r, KindGroup, err)
				return
			}
			nq.Add("groupId", id.String())
		}
		if err := timeQuery(qv, nq, "from", "to"); err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		for _, t := range qv["type"] {
			if t != "" && t != "allEvents" {
				nq.Add("type", t)
			}
		}
		if qv.Get("daily") != "" {
			nq.Set("daily", qv.Get("daily"))
		}
		format := chi.URLParam(r, "type")
		if format == "" && strings.Contains(r.Header.Get("Accept"), xlsxType) {
			format = "xlsx"
		}
		switch format {
		case "":
		case "xlsx", "excel":
			nq.Set("format", "xlsx")
			m.passThrough(w, r, "/reports/"+kind, nq, KindDevice)
			return
		case "mail":
			writeText(w, http.StatusNotImplemented, "Unsupported by TrackCore: e-mailed reports (use /api/v1/reports/schedules)")
			return
		default:
			writeText(w, http.StatusBadRequest, "unsupported report type "+format)
			return
		}
		nativeKind := kind
		if kind == "route" {
			nativeKind = "route"
		}
		var env struct {
			Items []obj `json:"items"`
		}
		if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/reports/"+nativeKind, nq, nil, &env); err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		conv := reportItemUp[kind]
		x.prefetch(env.Items, reportRefs)
		out := make([]obj, 0, len(env.Items))
		for _, it := range env.Items {
			if kind == "combined" {
				x.prefetch(objs(anySlice(it["events"])), eventRefs)
				x.prefetch(objs(anySlice(it["positions"])), positionRefs)
			}
			out = append(out, conv(x, it))
		}
		okJSON(w, out)
	}
}

func objs(v []any) []obj {
	out := make([]obj, 0, len(v))
	for _, e := range v {
		out = append(out, mapOf(e))
	}
	return out
}

// ---------------------------------------------------------------- statistics / audit

func (m *Module) statistics(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	nq := url.Values{}
	if err := timeQuery(qv, nq, "from", "to"); err != nil {
		m.fail(w, r, "", err)
		return
	}
	var st struct {
		Days []obj `json:"days"`
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/admin/statistics", nq, nil, &st); err != nil {
		m.fail(w, r, "", err)
		return
	}
	out := make([]obj, 0, len(st.Days))
	for i, d := range st.Days {
		day := strOf(d["day"])
		if len(day) == 10 {
			day += "T00:00:00Z"
		}
		protocols := obj{}
		for k, v := range mapOf(d["protocols"]) {
			protocols[k] = int64Of(v)
		}
		out = append(out, obj{"id": i + 1, "captureTime": upTime(day), "activeUsers": 0,
			"activeDevices": int64Of(d["activeDevices"]), "requests": 0, "messagesReceived": int64Of(d["messagesStored"]),
			"messagesStored": int64Of(d["messagesStored"]), "mailSent": 0, "smsSent": 0, "geocoderRequests": 0,
			"geolocationRequests": 0, "protocols": protocols, "attributes": obj{}})
	}
	okJSON(w, out)
}

func (m *Module) audit(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	qv := r.URL.Query()
	nq := url.Values{}
	if err := timeQuery(qv, nq, "from", "to"); err != nil {
		m.fail(w, r, "", err)
		return
	}
	items, err := m.listAll(r.Context(), r, "/admin/audit", nq)
	if err != nil {
		m.fail(w, r, "", err)
		return
	}
	x.prefetch(items, map[string]Kind{"actorId": KindUser})
	out := make([]obj, 0, len(items))
	for _, it := range items {
		objType, objID := strOf(it["objectType"]), int64(0)
		if k := Kind(objType); LegacyTables[k] != "" {
			objID = x.legacy(k, it["objectId"])
		}
		out = append(out, obj{"id": int64Of(it["id"]), "actionTime": upTime(it["occurredAt"]), "address": nullable(strOf(it["ip"])),
			"userId": x.legacy(KindUser, it["actorId"]), "actionType": it["action"], "objectType": objType,
			"objectId": objID, "userEmail": nullable(it["actorEmail"])})
	}
	okJSON(w, out)
}
