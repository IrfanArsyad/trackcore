package compatibility

import (
	"encoding/base64"
	"net/url"
	"strings"
	"time"
)

// entity describes one upstream CRUD resource backed by a native resource.
type entity struct {
	kind   Kind
	up     string // upstream path segment (/api/<up>)
	native string // native collection path (/<native>)
	// refs lists native UUID reference fields to prefetch.
	refs map[string]Kind
	// toUp converts a native object to the upstream JSON object.
	toUp func(x *xf, n obj) obj
	// toNative converts an upstream body to a native input body. prev is the
	// current native object on update (nil on create).
	toNative func(x *xf, u obj, prev obj) (obj, error)
	// search is the native query parameter for upstream ?keyword= ("" = local).
	search string
	// deviceFilter is the native ?deviceId= filter support for upstream deviceId.
	deviceFilter bool
	// searchFields are the fields matched locally for ?keyword=.
	searchFields []string
}

// speedLimit attribute: upstream knots, native m/s (events/geofences).
func attrsUp(v any) obj {
	a := copyMap(mapOf(v))
	if f, ok := num(a["speedLimit"]); ok {
		a["speedLimit"] = jnum(Knots(f))
	}
	return a
}

func attrsNative(v any) obj {
	a := copyMap(mapOf(v))
	if f, ok := num(a["speedLimit"]); ok {
		a["speedLimit"] = Mps(f)
	}
	return a
}

// copyPresent copies upstream keys to native keys when present.
func copyPresent(dst, src obj, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		if v, ok := src[pairs[i]]; ok {
			dst[pairs[i+1]] = v
		}
	}
}

func setRef(x *xf, dst, src obj, upKey, nativeKey string, k Kind) error {
	v, ok := src[upKey]
	if !ok {
		return nil
	}
	ref, err := x.ref(k, v)
	if err != nil {
		return err
	}
	dst[nativeKey] = ref
	return nil
}

func upTimeOrNil(v any) any { return upTime(v) }

// ---------------------------------------------------------------- devices

var deviceEntity = &entity{
	kind: KindDevice, up: "devices", native: "/devices",
	refs:   map[string]Kind{"groupId": KindGroup, "calendarId": KindCalendar},
	search: "q", searchFields: []string{"name", "uniqueId", "phone", "model", "contact"},
	toUp: func(x *xf, n obj) obj {
		return obj{
			"id": int64Of(n["legacyId"]), "attributes": attrsUp(n["attributes"]),
			"groupId": x.legacy(KindGroup, n["groupId"]), "calendarId": x.legacy(KindCalendar, n["calendarId"]),
			"name": n["name"], "uniqueId": n["uniqueId"], "status": statusOr(n["status"]),
			"lastUpdate": upTime(n["lastUpdate"]), "positionId": int64Of(n["positionId"]),
			"phone": nullable(n["phone"]), "model": nullable(n["model"]), "contact": nullable(n["contact"]),
			"category": nullable(n["category"]), "disabled": boolOf(n["disabled"]),
			"expirationTime": upTime(n["expirationTime"]),
		}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "uniqueId", "uniqueId", "phone", "phone", "model", "model",
			"contact", "contact", "category", "category", "disabled", "disabled")
		if v, ok := u["expirationTime"]; ok {
			out["expirationTime"] = nativeTime(v)
		}
		if v, ok := u["attributes"]; ok {
			out["attributes"] = attrsNative(v)
		}
		for _, f := range []string{"phone", "model", "contact", "category"} {
			if v, ok := out[f]; ok && v == nil {
				out[f] = ""
			}
		}
		if err := setRef(x, out, u, "groupId", "groupId", KindGroup); err != nil {
			return nil, err
		}
		if err := setRef(x, out, u, "calendarId", "calendarId", KindCalendar); err != nil {
			return nil, err
		}
		return out, nil
	},
}

func statusOr(v any) any {
	if s, _ := v.(string); s != "" {
		return s
	}
	return "unknown"
}

// nativeTime converts an upstream time value to RFC 3339 (nil stays nil).
func nativeTime(v any) any {
	s := strOf(v)
	if v == nil || s == "" {
		return nil
	}
	t, err := ParseUpstreamTime(s)
	if err != nil {
		return s // native validation reports it
	}
	return t.Format("2006-01-02T15:04:05.000Z07:00")
}

// ---------------------------------------------------------------- groups

var groupEntity = &entity{
	kind: KindGroup, up: "groups", native: "/groups",
	refs:         map[string]Kind{"parentId": KindGroup},
	searchFields: []string{"name"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": attrsUp(n["attributes"]),
			"groupId": x.legacy(KindGroup, n["parentId"]), "name": n["name"]}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name")
		if v, ok := u["attributes"]; ok {
			out["attributes"] = attrsNative(v)
		}
		if err := setRef(x, out, u, "groupId", "parentId", KindGroup); err != nil {
			return nil, err
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- users

// userPrefKeys are upstream user attributes stored as native preferences.
var userPrefKeys = []string{"speedUnit", "distanceUnit", "volumeUnit", "timezone", "language"}

// userAttrPrefix stores upstream-only user fields in native attributes.
const userAttrPrefix = "traccar."

var userHiddenFields = []string{"latitude", "longitude", "zoom", "poiLayer", "disableReports", "fixedEmail", "login"}

var userEntity = &entity{
	kind: KindUser, up: "users", native: "/users",
	search: "q", searchFields: []string{"name", "email"},
	toUp: func(x *xf, n obj) obj {
		attrs := obj{}
		hidden := obj{}
		for k, v := range mapOf(n["attributes"]) {
			if strings.HasPrefix(k, userAttrPrefix) {
				hidden[strings.TrimPrefix(k, userAttrPrefix)] = v
				continue
			}
			attrs[k] = v
		}
		prefs := mapOf(n["preferences"])
		for _, k := range userPrefKeys {
			if v, ok := prefs[k]; ok && v != "" {
				attrs[k] = v
			}
		}
		return obj{
			"id": int64Of(n["legacyId"]), "attributes": attrs, "name": n["name"], "login": nullable(hidden["login"]),
			"email": n["email"], "phone": nullable(n["phone"]), "readonly": boolOf(n["readonly"]),
			"administrator": strOf(n["role"]) == "admin", "map": nullable(prefs["mapLayer"]),
			"latitude": numOr(hidden["latitude"], 0), "longitude": numOr(hidden["longitude"], 0),
			"zoom": int64Of(hidden["zoom"]), "coordinateFormat": nullable(prefs["coordinateFormat"]),
			"disabled": boolOf(n["disabled"]), "expirationTime": upTime(n["expirationTime"]),
			"deviceLimit": int64Of(n["deviceLimit"]), "userLimit": int64Of(n["userLimit"]),
			"deviceReadonly": boolOf(n["deviceReadonly"]), "limitCommands": boolOf(n["limitCommands"]),
			"disableReports": boolOf(hidden["disableReports"]), "fixedEmail": boolOf(hidden["fixedEmail"]),
			"poiLayer": nullable(hidden["poiLayer"]), "totpKey": nil, "temporary": false, "password": nil,
		}
	},
	toNative: func(x *xf, u obj, prev obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "email", "email", "phone", "phone", "readonly", "readonly",
			"disabled", "disabled", "deviceLimit", "deviceLimit", "userLimit", "userLimit",
			"deviceReadonly", "deviceReadonly", "limitCommands", "limitCommands")
		if v, ok := out["phone"]; ok && v == nil {
			out["phone"] = ""
		}
		if v, ok := u["expirationTime"]; ok {
			out["expirationTime"] = nativeTime(v)
		}
		if pw := strOf(u["password"]); pw != "" {
			out["password"] = pw
		}
		// role: administrator → admin; manager when userLimit != 0; else operator.
		if _, ok := u["administrator"]; ok {
			switch {
			case boolOf(u["administrator"]):
				out["role"] = "admin"
			case int64Of(u["userLimit"]) != 0:
				out["role"] = "manager"
			default:
				role := strOf(prev["role"])
				if role == "" || role == "admin" || role == "manager" {
					role = "operator"
				}
				out["role"] = role
			}
		}
		prevAttrs := mapOf(prev["attributes"])
		prevPrefs := mapOf(prev["preferences"])
		if _, ok := u["attributes"]; ok || hasAny(u, "latitude", "longitude", "zoom", "poiLayer", "map", "coordinateFormat") {
			attrs := obj{}
			for k, v := range prevAttrs { // keep hidden fields unless overwritten below
				if strings.HasPrefix(k, userAttrPrefix) {
					attrs[k] = v
				}
			}
			prefs := copyMap(prevPrefs)
			src := mapOf(u["attributes"])
			if _, ok := u["attributes"]; !ok {
				for k, v := range prevAttrs {
					if !strings.HasPrefix(k, userAttrPrefix) {
						src[k] = v
					}
				}
			}
			for k, v := range src {
				if contains(userPrefKeys, k) {
					s := strOf(v)
					switch {
					case s == "":
						delete(prefs, k)
						continue
					case validPreference(k, s):
						prefs[k] = s
						continue
					}
					// values outside the native whitelist stay upstream attributes
				}
				attrs[k] = v
			}
			for _, f := range userHiddenFields {
				if v, ok := u[f]; ok {
					if v == nil || v == "" || v == false {
						delete(attrs, userAttrPrefix+f)
					} else {
						attrs[userAttrPrefix+f] = v
					}
				}
			}
			if v, ok := u["map"]; ok {
				if s := strOf(v); s != "" {
					prefs["mapLayer"] = s
				} else {
					delete(prefs, "mapLayer")
				}
			}
			if v, ok := u["coordinateFormat"]; ok {
				if s := strOf(v); s != "" {
					prefs["coordinateFormat"] = s
				} else {
					delete(prefs, "coordinateFormat")
				}
			}
			out["attributes"] = attrs
			out["preferences"] = prefs
		}
		return out, nil
	},
}

// validPreference mirrors the identity preference whitelist (values outside
// it are kept as plain user attributes so the native validation never
// rejects an upstream user because of e.g. an unsupported UI language).
func validPreference(k, v string) bool {
	switch k {
	case "speedUnit":
		return contains([]string{"kmh", "mph", "kn"}, v)
	case "distanceUnit":
		return contains([]string{"km", "mi", "nmi"}, v)
	case "volumeUnit":
		return contains([]string{"ltr", "usGal", "impGal"}, v)
	case "language":
		return contains([]string{"en", "id"}, v)
	case "timezone":
		if v == "Local" || len(v) > 64 {
			return false
		}
		_, err := time.LoadLocation(v)
		return err == nil
	}
	return false
}

func hasAny(m obj, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- geofences

var geofenceEntity = &entity{
	kind: KindGeofence, up: "geofences", native: "/geofences",
	refs:   map[string]Kind{"calendarId": KindCalendar},
	search: "q", deviceFilter: true, searchFields: []string{"name", "description"},
	toUp: func(x *xf, n obj) obj {
		attrs := copyMap(mapOf(n["attributes"]))
		delete(attrs, "speedLimit")
		if f, ok := num(n["speedLimit"]); ok && n["speedLimit"] != nil {
			attrs["speedLimit"] = jnum(Knots(f))
		}
		if strOf(n["type"]) == "polyline" {
			if w, ok := num(n["width"]); ok && n["width"] != nil {
				if _, has := attrs["polylineDistance"]; !has {
					attrs["polylineDistance"] = w
				}
			}
		}
		return obj{"id": int64Of(n["legacyId"]), "attributes": attrs, "calendarId": x.legacy(KindCalendar, n["calendarId"]),
			"name": n["name"], "description": nullable(n["description"]), "area": n["area"]}
	},
	toNative: func(x *xf, u obj, prev obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "area", "area")
		if v, ok := u["description"]; ok {
			out["description"] = strOf(v)
		}
		if v, ok := u["attributes"]; ok {
			attrs := copyMap(mapOf(v))
			if f, ok := num(attrs["speedLimit"]); ok && f > 0 {
				out["speedLimit"] = Mps(f)
			} else if prev != nil {
				out["speedLimit"] = nil
			}
			delete(attrs, "speedLimit")
			if d, ok := num(attrs["polylineDistance"]); ok && d > 0 && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(strOf(u["area"]))), "LINESTRING") {
				out["width"] = d
			}
			out["attributes"] = attrs
		}
		if err := setRef(x, out, u, "calendarId", "calendarId", KindCalendar); err != nil {
			return nil, err
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- calendars

var calendarEntity = &entity{
	kind: KindCalendar, up: "calendars", native: "/calendars", searchFields: []string{"name"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]), "name": n["name"],
			"data": base64.StdEncoding.EncodeToString([]byte(strOf(n["data"])))}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "attributes", "attributes")
		if v, ok := u["data"]; ok {
			s := strOf(v)
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
			if err != nil {
				return nil, badRequest("Calendar data must be base64 encoded iCalendar")
			}
			out["data"] = string(b)
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- computed attributes

var attributeEntity = &entity{
	kind: KindAttribute, up: "attributes/computed", native: "/attributes/computed",
	deviceFilter: true, searchFields: []string{"description", "attribute"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "description": n["description"], "attribute": n["attribute"],
			"expression": n["expression"], "type": n["type"], "priority": int64Of(n["priority"])}
	},
	// toNative is completed by the handler (JEXL conversion needs a native call).
	toNative: func(x *xf, u obj, prev obj) (obj, error) {
		out := obj{"description": strOf(u["description"]), "attribute": strOf(u["attribute"]),
			"expression": strOf(u["expression"]), "type": strOf(u["type"]), "priority": int64Of(u["priority"])}
		if prev != nil {
			for _, k := range []string{"description", "attribute", "type", "priority"} {
				if _, ok := u[k]; !ok {
					out[k] = prev[k]
				}
			}
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- drivers / maintenance / orders

var driverEntity = &entity{
	kind: KindDriver, up: "drivers", native: "/drivers", search: "q", deviceFilter: true,
	searchFields: []string{"name", "uniqueId"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]), "name": n["name"], "uniqueId": n["uniqueId"]}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "uniqueId", "uniqueId", "attributes", "attributes")
		return out, nil
	},
}

var maintenanceEntity = &entity{
	kind: KindMaintenance, up: "maintenance", native: "/maintenance", deviceFilter: true,
	searchFields: []string{"name", "type"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]), "name": n["name"],
			"type": n["type"], "start": numOr(n["start"], 0), "period": numOr(n["period"], 0)}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "name", "name", "type", "type", "start", "start", "period", "period", "attributes", "attributes")
		return out, nil
	},
}

var orderEntity = &entity{
	kind: KindOrder, up: "orders", native: "/orders", search: "q",
	searchFields: []string{"uniqueId", "description", "fromAddress", "toAddress"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]), "uniqueId": n["uniqueId"],
			"description": nullable(n["description"]), "fromAddress": nullable(n["fromAddress"]), "toAddress": nullable(n["toAddress"])}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "uniqueId", "uniqueId", "attributes", "attributes")
		for _, f := range []string{"description", "fromAddress", "toAddress"} {
			if v, ok := u[f]; ok {
				out[f] = strOf(v)
			}
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- notifications

var notificationEntity = &entity{
	kind: KindNotification, up: "notifications", native: "/notifications",
	refs:         map[string]Kind{"calendarId": KindCalendar, "commandId": KindCommand},
	searchFields: []string{"type", "description"},
	toUp: func(x *xf, n obj) obj {
		var chans []string
		for _, c := range anySlice(n["channels"]) {
			chans = append(chans, strOf(c))
		}
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]),
			"calendarId": x.legacy(KindCalendar, n["calendarId"]), "type": n["type"],
			"description": nullable(n["description"]), "always": boolOf(n["always"]),
			"commandId": x.legacy(KindCommand, n["commandId"]), "notificators": strings.Join(chans, ",")}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "type", "type", "always", "always", "attributes", "attributes")
		if v, ok := u["description"]; ok {
			out["description"] = strOf(v)
		}
		if v, ok := u["notificators"]; ok {
			chans := []string{}
			for _, c := range strings.Split(strOf(v), ",") {
				if c = strings.TrimSpace(c); c != "" {
					chans = append(chans, c)
				}
			}
			out["channels"] = chans
		}
		if err := setRef(x, out, u, "calendarId", "calendarId", KindCalendar); err != nil {
			return nil, err
		}
		if err := setRef(x, out, u, "commandId", "commandId", KindCommand); err != nil {
			return nil, err
		}
		return out, nil
	},
}

func anySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// ---------------------------------------------------------------- saved commands

var commandEntity = &entity{
	kind: KindCommand, up: "commands", native: "/commands/saved", deviceFilter: true,
	searchFields: []string{"description", "type"},
	toUp: func(x *xf, n obj) obj {
		return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]), "deviceId": 0,
			"type": n["type"], "textChannel": boolOf(n["textChannel"]), "description": nullable(n["description"])}
	},
	toNative: func(x *xf, u obj, _ obj) (obj, error) {
		out := obj{}
		copyPresent(out, u, "type", "type", "textChannel", "textChannel", "attributes", "attributes")
		if v, ok := u["description"]; ok {
			out["description"] = strOf(v)
		}
		return out, nil
	},
}

// ---------------------------------------------------------------- read-only models

// eventUp converts a native event (contracts.Event JSON).
func eventUp(x *xf, n obj) obj {
	pos := int64Of(n["positionId"])
	return obj{"id": int64Of(n["legacyId"]), "attributes": mapOf(n["attributes"]),
		"deviceId": x.legacy(KindDevice, n["deviceId"]), "type": n["type"], "eventTime": upTime(n["eventTime"]),
		"positionId": pos, "geofenceId": x.legacy(KindGeofence, n["geofenceId"]),
		"maintenanceId": x.legacy(KindMaintenance, n["maintenanceId"])}
}

var eventRefs = map[string]Kind{"deviceId": KindDevice, "geofenceId": KindGeofence, "maintenanceId": KindMaintenance}

// positionUp converts a native position (contracts.Position JSON): speed
// m/s → knots, distance/totalDistance into attributes (upstream keys).
func positionUp(x *xf, n obj) obj {
	attrs := copyMap(mapOf(n["attributes"]))
	if v, ok := n["distance"]; ok {
		attrs["distance"] = numOr(v, 0)
	}
	if v, ok := n["totalDistance"]; ok {
		attrs["totalDistance"] = numOr(v, 0)
	}
	var network any
	if nw, ok := n["network"].(map[string]any); ok && len(nw) > 0 {
		network = nw
	}
	return obj{"id": int64Of(n["id"]), "attributes": attrs, "deviceId": x.legacy(KindDevice, n["deviceId"]),
		"protocol": nullable(n["protocol"]), "serverTime": upTime(n["serverTime"]), "deviceTime": upTime(n["deviceTime"]),
		"fixTime": upTime(n["fixTime"]), "valid": boolOf(n["valid"]), "latitude": numOr(n["latitude"], 0),
		"longitude": numOr(n["longitude"], 0), "altitude": numOr(n["altitude"], 0), "speed": jnum(Knots(numOr(n["speed"], 0))),
		"course": numOr(n["course"], 0), "address": nullable(n["address"]), "accuracy": numOr(n["accuracy"], 0),
		"network": network, "geofenceIds": x.legacyList(KindGeofence, n["geofenceIds"])}
}

var positionRefs = map[string]Kind{"deviceId": KindDevice, "geofenceIds": KindGeofence}

// entities lists the generic CRUD resources.
var entities = []*entity{deviceEntity, groupEntity, userEntity, geofenceEntity, calendarEntity, attributeEntity,
	driverEntity, maintenanceEntity, orderEntity, notificationEntity, commandEntity}

func q(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return v
}
