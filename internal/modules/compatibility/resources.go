package compatibility

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

const maxForm = 64 << 10

func parseForm(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		return badRequest("malformed form body")
	}
	return nil
}

// ---------------------------------------------------------------- session

// account returns the caller's native user object.
func (m *Module) account(r *http.Request) (obj, error) {
	var u obj
	_, err := m.jsonCall(r.Context(), r, http.MethodGet, "/account", nil, nil, &u)
	return u, err
}

func (m *Module) writeUser(w http.ResponseWriter, r *http.Request, p *auth.Principal, cred credential) {
	r = m.withPrincipal(r, p, cred)
	u, err := m.account(r)
	if err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	okJSON(w, userEntity.toUp(m.xf(r), u))
}

func loginStatus(w http.ResponseWriter, r *http.Request, err error) {
	e := httpx.AsError(err)
	switch {
	case e.Code == "totp_required":
		w.Header().Set("WWW-Authenticate", "TOTP")
		writeText(w, http.StatusUnauthorized, "")
	case e.Status == http.StatusTooManyRequests:
		writeText(w, http.StatusTooManyRequests, e.Message)
	case e.Status >= 500:
		writeText(w, e.Status, e.Message)
	default:
		writeText(w, http.StatusUnauthorized, "")
	}
}

// postSession: form email, password, code (SessionResource.add).
func (m *Module) postSession(w http.ResponseWriter, r *http.Request) {
	if m.d.Auth == nil {
		writeText(w, http.StatusServiceUnavailable, "authenticator not wired")
		return
	}
	if err := parseForm(w, r); err != nil {
		writeText(w, http.StatusBadRequest, err.Error())
		return
	}
	if !m.originAllowed(r) {
		writeUpstreamError(w, r, http.StatusForbidden, "Cross-site request rejected")
		return
	}
	email, password := r.PostForm.Get("email"), r.PostForm.Get("password")
	p, err := m.d.Auth.Login(w, r, email, password, r.PostForm.Get("code"))
	if err != nil {
		loginStatus(w, r, err)
		return
	}
	m.writeUser(w, r, p, credential{cookie: cookieFrom(w.Header())})
}

// getSession: ?token= exchanges an API token for a session; otherwise the
// current session user or 404 (as upstream).
func (m *Module) getSession(w http.ResponseWriter, r *http.Request) {
	if m.d.Auth == nil {
		writeText(w, http.StatusServiceUnavailable, "authenticator not wired")
		return
	}
	if tok := r.URL.Query().Get("token"); tok != "" {
		p, err := m.d.Auth.LoginToken(w, r, tok)
		if err != nil {
			writeText(w, http.StatusUnauthorized, "")
			return
		}
		m.writeUser(w, r, p, credential{cookie: cookieFrom(w.Header())})
		return
	}
	p, cred, err := m.authenticate(r)
	if err != nil {
		writeText(w, http.StatusNotFound, "")
		return
	}
	m.writeUser(w, r, p, cred)
}

func (m *Module) deleteSession(w http.ResponseWriter, r *http.Request) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "basic ") {
		if raw, err := decodeBasic(h); err == nil {
			email, pw, _ := strings.Cut(raw, ":")
			m.basic.drop(m.basic.key(email, pw))
		}
		noContent(w)
		return
	}
	cred := credentialFrom(r.Context())
	if cred.cookie != "" {
		_ = m.d.Auth.Logout(w, r)
	}
	noContent(w)
}

// postSessionToken issues a TrackCore API token (form expiration).
func (m *Module) postSessionToken(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(w, r); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	in := obj{"name": "Traccar API token"}
	if s := r.PostForm.Get("expiration"); s != "" {
		t, err := ParseUpstreamTime(s)
		if err != nil {
			writeText(w, http.StatusBadRequest, "invalid expiration")
			return
		}
		in["expiresAt"] = t.Format(time.RFC3339)
	}
	var created struct {
		Token string `json:"token"`
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/tokens", nil, in, &created); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(created.Token))
}

// postSessionTokenRevoke revokes one of the caller's tokens (form token).
func (m *Module) postSessionTokenRevoke(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(w, r); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	tok := strings.TrimSpace(r.PostForm.Get("token"))
	probe, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, "/", nil)
	probe.Header.Set("Authorization", "Bearer "+tok)
	tp, err := m.d.Auth.Authenticate(probe)
	p := rc(r.Context()).p
	if err != nil || tp.TokenID == uuid.Nil || tp.UserID != p.UserID {
		writeText(w, http.StatusBadRequest, "Invalid token")
		return
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodDelete, "/tokens/"+tp.TokenID.String(), nil, nil, nil); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	noContent(w)
}

func (m *Module) openIDAuth(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/api/v1/session/oidc/login", http.StatusSeeOther)
}

func (m *Module) openIDCallback(w http.ResponseWriter, r *http.Request) {
	target := "/api/v1/session/oidc/callback"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// ---------------------------------------------------------------- server

// serverSettingKeys maps upstream Server fields to admin setting keys.
var serverSettingKeys = map[string]string{
	"registration": "registration", "readonly": "server.readonly", "deviceReadonly": "server.deviceReadonly",
	"limitCommands": "server.limitCommands", "disableReports": "server.disableReports", "mapUrl": "map.tileUrl",
	"overlayUrl": "map.overlayUrl", "poiLayer": "map.poiLayer", "latitude": "map.defaultLatitude",
	"longitude": "map.defaultLongitude", "zoom": "map.defaultZoom", "forceSettings": "ui.forceSettings",
	"coordinateFormat": "ui.coordinateFormat", "announcement": "server.announcement",
}

// serverAttrSettingKeys maps upstream server attributes to admin settings.
var serverAttrSettingKeys = map[string]string{"speedUnit": "ui.speedUnit", "distanceUnit": "ui.distanceUnit",
	"volumeUnit": "ui.volumeUnit", "timezone": "ui.timezone", "language": "ui.language"}

func (m *Module) serverObject(r *http.Request) (obj, error) {
	var info obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/server/info", nil, nil, &info); err != nil {
		return nil, err
	}
	mp := mapOf(info["map"])
	s := obj{
		"id": 1, "attributes": obj{"trackcoreVersion": m.d.Version}, "registration": boolOf(info["registration"]),
		"readonly": false, "deviceReadonly": false, "map": nil, "bingKey": nil, "mapUrl": nullable(mp["tileUrl"]),
		"overlayUrl": nil, "latitude": numOr(mp["defaultLatitude"], 0), "longitude": numOr(mp["defaultLongitude"], 0),
		"zoom": int64Of(mp["defaultZoom"]), "forceSettings": false, "coordinateFormat": nil, "limitCommands": false,
		"disableReports": false, "fixedEmail": false, "poiLayer": nil, "announcement": nil, "emailEnabled": false,
		"geocoderEnabled": true, "textEnabled": false, "storageSpace": nil, "newServer": boolOf(info["setupRequired"]),
		"openIdEnabled": boolOf(info["oidcEnabled"]), "openIdForce": boolOf(info["oidcForce"]), "version": UpstreamVersion,
	}
	if c := rc(r.Context()); c != nil && c.p.ServerAdmin {
		var st struct {
			Values obj `json:"values"`
		}
		if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/admin/settings", nil, nil, &st); err == nil {
			for f, k := range serverSettingKeys {
				if v, ok := st.Values[k]; ok && v != nil && v != "" {
					s[f] = v
				}
			}
			attrs := mapOf(s["attributes"])
			for f, k := range serverAttrSettingKeys {
				if v, ok := st.Values[k]; ok && v != nil && v != "" {
					attrs[f] = v
				}
			}
			if v, ok := st.Values["geocoder.enabled"]; ok {
				s["geocoderEnabled"] = boolOf(v)
			}
		}
	}
	return s, nil
}

func (m *Module) getServer(w http.ResponseWriter, r *http.Request) {
	if rc(r.Context()) == nil {
		r = r.WithContext(withCredential(r.Context(), credential{}))
	}
	s, err := m.serverObject(r)
	if err != nil {
		m.fail(w, r, "", err)
		return
	}
	okJSON(w, s)
}

func (m *Module) putServer(w http.ResponseWriter, r *http.Request) {
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		m.fail(w, r, "", err)
		return
	}
	cur, err := m.serverObject(r)
	if err != nil {
		m.fail(w, r, "", err)
		return
	}
	set := obj{}
	for f, k := range serverSettingKeys {
		if v, ok := u[f]; ok && !jsonEqual(v, cur[f]) {
			if v == "" {
				v = nil
			}
			set[k] = v
		}
	}
	curAttrs := mapOf(cur["attributes"])
	for f, k := range serverAttrSettingKeys {
		if v, ok := mapOf(u["attributes"])[f]; ok && !jsonEqual(v, curAttrs[f]) {
			set[k] = v
		}
	}
	if len(set) > 0 {
		if _, err := m.jsonCall(r.Context(), r, http.MethodPut, "/admin/settings", nil, set, nil); err != nil {
			m.fail(w, r, "", err)
			return
		}
	}
	m.getServer(w, r)
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func (m *Module) serverGeocode(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	var g struct {
		Address string `json:"address"`
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/location/geocode", q("lat", qv.Get("latitude"), "lon", qv.Get("longitude")), nil, &g); err != nil {
		m.fail(w, r, "", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(g.Address))
}

func (m *Module) serverTimezones(w http.ResponseWriter, r *http.Request) { okJSON(w, Timezones()) }

func (m *Module) health(w http.ResponseWriter, r *http.Request) {
	if m.d.DB == nil || m.d.DB.Ping(r.Context()) != nil {
		writeText(w, http.StatusInternalServerError, "")
		return
	}
	writeText(w, http.StatusOK, "OK")
}

// ---------------------------------------------------------------- users

// postUser: authenticated → create; anonymous → self-registration.
func (m *Module) postUser(w http.ResponseWriter, r *http.Request) {
	if rc(r.Context()) != nil {
		m.doCreate(w, r, userEntity, nil)
		return
	}
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		writeText(w, http.StatusBadRequest, err.Error())
		return
	}
	r = r.WithContext(withCredential(r.Context(), credential{}))
	res, err := m.call(r.Context(), r, http.MethodPost, "/register", nil,
		obj{"email": strOf(u["email"]), "name": strOf(u["name"]), "password": strOf(u["password"])})
	if err == nil {
		err = res.asError()
	}
	if err != nil {
		var ne *nativeError
		if errors.As(err, &ne) && (ne.Status == http.StatusNotFound || ne.Status == http.StatusForbidden) {
			writeText(w, http.StatusBadRequest, "Registration disabled")
			return
		}
		m.fail(w, r, KindUser, err)
		return
	}
	var created obj
	_ = json.Unmarshal(res.Body, &created)
	if usr, ok := created["user"].(map[string]any); ok {
		created = usr
	}
	okJSON(w, obj{"id": int64Of(created["legacyId"]), "name": created["name"], "email": created["email"],
		"attributes": obj{}, "readonly": false, "administrator": false, "disabled": false, "deviceLimit": int64Of(created["deviceLimit"]),
		"userLimit": int64Of(created["userLimit"]), "deviceReadonly": false, "limitCommands": false, "password": nil})
}

func (m *Module) postUserTOTP(w http.ResponseWriter, r *http.Request) {
	var t obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/account/totp", nil, obj{}, &t); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(strOf(t["secret"])))
}

// ---------------------------------------------------------------- password

func (m *Module) passwordReset(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(w, r); err != nil {
		writeText(w, http.StatusBadRequest, err.Error())
		return
	}
	r = r.WithContext(withCredential(r.Context(), credential{}))
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/password/reset", nil, obj{"email": r.PostForm.Get("email")}, nil); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	noContent(w)
}

func (m *Module) passwordUpdate(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(w, r); err != nil {
		writeText(w, http.StatusBadRequest, err.Error())
		return
	}
	r = r.WithContext(withCredential(r.Context(), credential{}))
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/password/update", nil,
		obj{"token": r.PostForm.Get("token"), "password": r.PostForm.Get("password")}, nil); err != nil {
		m.fail(w, r, KindUser, err)
		return
	}
	noContent(w)
}

// ---------------------------------------------------------------- devices extras

func (m *Module) putAccumulators(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	legacy := pathID(r)
	if legacy <= 0 {
		legacy = int64Of(u["deviceId"])
	}
	id, err := x.uuid(KindDevice, legacy)
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	body := obj{}
	if v, ok := u["totalDistance"]; ok {
		body["totalDistance"] = numOr(v, 0)
	}
	if v, ok := u["hours"]; ok {
		body["hours"] = numOr(v, 0)
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodPut, "/positions/accumulators/"+id.String(), nil, body, nil); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	noContent(w)
}

// ---------------------------------------------------------------- positions

// devicesQuery maps upstream deviceId parameters to native UUIDs.
func devicesQuery(x *xf, vals []string, nq url.Values) error {
	for _, v := range vals {
		id, err := x.uuid(KindDevice, int64Of(v))
		if err != nil {
			return err
		}
		nq.Add("deviceId", id.String())
	}
	return nil
}

func timeQuery(qv, nq url.Values, names ...string) error {
	for _, n := range names {
		if s := qv.Get(n); s != "" {
			t, err := ParseUpstreamTime(s)
			if err != nil {
				return badRequest("invalid " + n)
			}
			nq.Set(n, t.Format(time.RFC3339Nano))
		}
	}
	return nil
}

func (m *Module) getPositions(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	qv := r.URL.Query()
	nq := url.Values{}
	if err := devicesQuery(x, qv["deviceId"], nq); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	for _, id := range qv["id"] {
		nq.Add("id", id)
	}
	if err := timeQuery(qv, nq, "from", "to"); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	items, err := m.listAll(r.Context(), r, "/positions", nq)
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	x.prefetch(items, positionRefs)
	out := make([]obj, 0, len(items))
	for _, it := range items {
		out = append(out, positionUp(x, it))
	}
	okJSON(w, out)
}

func (m *Module) deletePositions(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	qv := r.URL.Query()
	nq := url.Values{}
	if err := devicesQuery(x, qv["deviceId"], nq); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	if err := timeQuery(qv, nq, "from", "to"); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodDelete, "/positions", nq, nil, nil); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	noContent(w)
}

func (m *Module) deletePosition(w http.ResponseWriter, r *http.Request) {
	var p obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/positions/"+chi.URLParam(r, "id"), nil, nil, &p); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	fix, err := httpx.ParseTime(strOf(p["fixTime"]))
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	nq := q("deviceId", strOf(p["deviceId"]), "from", fix.Format(time.RFC3339Nano), "to", fix.Add(time.Microsecond).Format(time.RFC3339Nano))
	if _, err := m.jsonCall(r.Context(), r, http.MethodDelete, "/positions", nq, nil, nil); err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	noContent(w)
}

// exportPositions maps /api/positions/{kml,csv,gpx} to native history export.
func (m *Module) exportPositions(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		qv := r.URL.Query()
		nq := url.Values{"format": {format}}
		if err := devicesQuery(x, qv["deviceId"][:min(1, len(qv["deviceId"]))], nq); err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		if err := timeQuery(qv, nq, "from", "to"); err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		m.passThrough(w, r, "/history/export", nq, KindDevice)
	}
}

// passThrough streams a binary native response (exports, xlsx reports).
func (m *Module) passThrough(w http.ResponseWriter, r *http.Request, path string, nq url.Values, k Kind) {
	res, err := m.call(r.Context(), r, http.MethodGet, path, nq, nil)
	if err == nil {
		err = res.asError()
	}
	if err != nil {
		m.fail(w, r, k, err)
		return
	}
	for _, h := range []string{"Content-Type", "Content-Disposition"} {
		if v := res.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Body)
}

// ---------------------------------------------------------------- events

func (m *Module) getEvent(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	id, err := x.uuid(KindEvent, pathID(r))
	if err != nil {
		m.fail(w, r, KindEvent, err)
		return
	}
	var e obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, "/events/"+id.String(), nil, nil, &e); err != nil {
		m.fail(w, r, KindEvent, err)
		return
	}
	x.prefetch([]obj{e}, eventRefs)
	okJSON(w, eventUp(x, e))
}

// ---------------------------------------------------------------- commands

func (m *Module) commandsForDevice(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	nq := url.Values{}
	if d := int64Of(r.URL.Query().Get("deviceId")); d > 0 {
		id, err := x.uuid(KindDevice, d)
		if err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		nq.Set("deviceId", id.String())
	}
	items, err := m.listAll(r.Context(), r, "/commands/saved", nq)
	if err != nil {
		m.fail(w, r, KindCommand, err)
		return
	}
	okJSON(w, m.toUpList(r, x, commandEntity, items))
}

func newIdempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "compat-" + hex.EncodeToString(b)
}

func (m *Module) sendCommand(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		m.fail(w, r, KindCommand, err)
		return
	}
	dev, err := x.uuid(KindDevice, int64Of(u["deviceId"]))
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	in := obj{"deviceId": dev.String(), "type": strOf(u["type"]), "attributes": mapOf(u["attributes"]), "channel": "auto"}
	if boolOf(u["textChannel"]) {
		in["channel"] = "sms"
	}
	if sid := int64Of(u["id"]); sid > 0 {
		s, err := x.uuid(KindCommand, sid)
		if err != nil {
			m.fail(w, r, KindCommand, err)
			return
		}
		in["savedCommandId"] = s.String()
		delete(in, "type")
		delete(in, "attributes")
	}
	body, _ := json.Marshal(in)
	res, err := m.callWithHeaders(r, http.MethodPost, "/commands/send", body, http.Header{"Idempotency-Key": {newIdempotencyKey()}})
	if err == nil {
		err = res.asError()
	}
	if err != nil {
		m.fail(w, r, KindCommand, err)
		return
	}
	var c obj
	_ = json.Unmarshal(res.Body, &c)
	out := obj{"id": int64Of(u["id"]), "attributes": mapOf(c["attributes"]), "deviceId": int64Of(u["deviceId"]),
		"type": c["type"], "textChannel": boolOf(u["textChannel"]), "description": nullable(u["description"])}
	status := http.StatusOK
	if boolOf(c["queuedOffline"]) || strOf(c["state"]) == "pending_approval" {
		status = http.StatusAccepted
	}
	writeJSON(w, status, out)
}

// callWithHeaders is call with extra headers (Idempotency-Key).
func (m *Module) callWithHeaders(r *http.Request, method, path string, body []byte, extra http.Header) (*nativeResponse, error) {
	return m.call(withExtraHeaders(r.Context(), extra), r, method, path, nil, body)
}

func (m *Module) commandTypes(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	qv := r.URL.Query()
	nq := url.Values{}
	if d := int64Of(qv.Get("deviceId")); d > 0 {
		id, err := x.uuid(KindDevice, d)
		if err != nil {
			m.fail(w, r, KindDevice, err)
			return
		}
		nq.Set("deviceId", id.String())
	}
	if v := qv.Get("textChannel"); v != "" {
		nq.Set("textChannel", v)
	}
	if v := qv.Get("protocol"); v != "" {
		nq.Set("protocol", v)
	}
	items, err := m.listAll(r.Context(), r, "/commands/types", nq)
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	out := make([]obj, 0, len(items))
	for _, it := range items {
		out = append(out, obj{"type": it["type"]})
	}
	okJSON(w, out)
}

// ---------------------------------------------------------------- notifications extras

func typeList(items []obj, keys ...string) []obj {
	out := make([]obj, 0, len(items))
	for _, it := range items {
		for _, k := range keys {
			if s := strOf(it[k]); s != "" {
				out = append(out, obj{"type": s})
				break
			}
		}
	}
	return out
}

// listOfStringsOrObjects reads {items:[...]} where items are strings or objects.
func (m *Module) listTypes(r *http.Request, path string, keys ...string) ([]obj, error) {
	var l struct {
		Items []json.RawMessage `json:"items"`
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, path, nil, nil, &l); err != nil {
		return nil, err
	}
	var items []obj
	for _, raw := range l.Items {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			items = append(items, obj{"type": s})
			continue
		}
		var o obj
		if json.Unmarshal(raw, &o) == nil {
			items = append(items, o)
		}
	}
	return typeList(items, append(keys, "type")...), nil
}

func (m *Module) notificationTypes(w http.ResponseWriter, r *http.Request) {
	out, err := m.listTypes(r, "/notifications/types", "type", "id", "name")
	if err != nil {
		m.fail(w, r, KindNotification, err)
		return
	}
	okJSON(w, out)
}

func (m *Module) notificators(w http.ResponseWriter, r *http.Request) {
	out, err := m.listTypes(r, "/notifications/channels", "channel", "id", "name", "type")
	if err != nil {
		m.fail(w, r, KindNotification, err)
		return
	}
	okJSON(w, out)
}

func (m *Module) notificationTest(w http.ResponseWriter, r *http.Request) {
	body := obj{}
	if n := chi.URLParam(r, "notificator"); n != "" {
		body["channel"] = n
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/notifications/test", nil, body, nil); err != nil {
		m.fail(w, r, KindNotification, err)
		return
	}
	noContent(w)
}

// ---------------------------------------------------------------- computed attribute test

func (m *Module) attributeTest(w http.ResponseWriter, r *http.Request) {
	x := m.xf(r)
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		m.fail(w, r, KindAttribute, err)
		return
	}
	dev, err := x.uuid(KindDevice, int64Of(r.URL.Query().Get("deviceId")))
	if err != nil {
		m.fail(w, r, KindDevice, err)
		return
	}
	cel, _, err := m.convertJEXL(r, strOf(u["expression"]), "")
	if err != nil {
		m.fail(w, r, KindAttribute, err)
		return
	}
	var res obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/attributes/computed/test", nil,
		obj{"deviceId": dev.String(), "expression": cel, "type": strOf(u["type"])}, &res); err != nil {
		m.fail(w, r, KindAttribute, err)
		return
	}
	if e := strOf(res["error"]); e != "" {
		writeText(w, http.StatusBadRequest, e)
		return
	}
	okJSON(w, res["result"])
}

// ---------------------------------------------------------------- permissions

// permissionKeys maps upstream permission keys to object kinds.
var permissionKeys = map[string]Kind{"userId": KindUser, "deviceId": KindDevice, "groupId": KindGroup,
	"geofenceId": KindGeofence, "notificationId": KindNotification, "calendarId": KindCalendar,
	"attributeId": KindAttribute, "driverId": KindDriver, "managedUserId": KindUser, "commandId": KindCommand,
	"maintenanceId": KindMaintenance, "orderId": KindOrder}

type kv struct {
	key string
	val int64
}

// orderedPermission decodes one permission object preserving key order
// (upstream Permission(LinkedHashMap): first key = owner, second = property).
func orderedPermission(dec *json.Decoder) ([]kv, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, badRequest("permission must be an object")
	}
	var out []kv
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var v json.Number
		if err := dec.Decode(&v); err != nil {
			return nil, badRequest("permission ids must be numbers")
		}
		n, _ := v.Int64()
		out = append(out, kv{key, n})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Module) nativeLink(x *xf, p []kv) (obj, error) {
	if len(p) != 2 {
		return nil, badRequest("permission requires exactly two keys")
	}
	ok, okk := permissionKeys[p[0].key]
	pk, pkk := permissionKeys[p[1].key]
	if !okk || !pkk || p[0].key == "managedUserId" {
		return nil, badRequest("unsupported permission keys " + p[0].key + "/" + p[1].key)
	}
	oid, err := x.uuid(ok, p[0].val)
	if err != nil {
		return nil, err
	}
	pid, err := x.uuid(pk, p[1].val)
	if err != nil {
		return nil, err
	}
	return obj{"ownerType": string(ok), "ownerId": oid.String(), "propertyType": string(pk), "propertyId": pid.String()}, nil
}

func (m *Module) changePermissions(bulk, add bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		var perms [][]kv
		if bulk {
			t, err := dec.Token()
			if d, ok := t.(json.Delim); err != nil || !ok || d != '[' {
				writeText(w, http.StatusBadRequest, "expected a JSON array")
				return
			}
			for dec.More() {
				p, err := orderedPermission(dec)
				if err != nil {
					m.fail(w, r, "", badRequest(err.Error()))
					return
				}
				perms = append(perms, p)
			}
		} else {
			p, err := orderedPermission(dec)
			if err != nil {
				m.fail(w, r, "", badRequest(err.Error()))
				return
			}
			perms = append(perms, p)
		}
		links := make([]obj, 0, len(perms))
		var keys string
		for i, p := range perms {
			ks := ""
			for _, e := range p {
				ks += e.key + ","
			}
			if i > 0 && ks != keys { // checkPermissionTypes
				writeText(w, http.StatusBadRequest, "")
				return
			}
			keys = ks
			l, err := m.nativeLink(x, p)
			if err != nil {
				m.fail(w, r, permissionKeys[p[len(p)-1].key], err)
				return
			}
			links = append(links, l)
		}
		method := http.MethodPost
		if !add {
			method = http.MethodDelete
		}
		var err error
		if len(links) == 1 && !bulk {
			_, err = m.jsonCall(r.Context(), r, method, "/permissions", nil, links[0], nil)
		} else if len(links) > 0 {
			_, err = m.jsonCall(r.Context(), r, method, "/permissions/bulk", nil, links, nil)
		}
		if err != nil {
			m.fail(w, r, "", err)
			return
		}
		noContent(w)
	}
}

// getPermissions: ?<ownerKey>=<id>&<propertyKey>=<id> (admin, upstream order).
func (m *Module) getPermissions(w http.ResponseWriter, r *http.Request) {
	if !rc(r.Context()).p.IsAdmin() {
		writeText(w, http.StatusBadRequest, "Administrator access required")
		return
	}
	x := m.xf(r)
	parts := strings.Split(r.URL.RawQuery, "&")
	if len(parts) < 2 {
		writeText(w, http.StatusBadRequest, "owner and property parameters required")
		return
	}
	var p []kv
	for _, s := range parts[:2] {
		k, v, _ := strings.Cut(s, "=")
		p = append(p, kv{k, int64Of(v)})
	}
	l, err := m.nativeLink(x, p)
	if err != nil {
		m.fail(w, r, "", err)
		return
	}
	items, err := m.listAll(r.Context(), r, "/permissions", q("ownerType", strOf(l["ownerType"]), "ownerId", strOf(l["ownerId"]),
		"propertyType", strOf(l["propertyType"])))
	if err != nil {
		m.fail(w, r, "", err)
		return
	}
	out := []obj{}
	for _, it := range items {
		if strOf(it["propertyId"]) == strOf(l["propertyId"]) {
			out = append(out, obj{p[0].key: p[0].val, p[1].key: p[1].val})
		}
	}
	okJSON(w, out)
}

func decodeBasic(h string) (string, error) {
	_, val, _ := strings.Cut(h, " ")
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(val))
	return string(b), err
}
