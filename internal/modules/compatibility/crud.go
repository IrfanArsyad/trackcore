package compatibility

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

func badRequest(msg string) error { return httpx.BadRequest(msg) }

// pathID parses the upstream numeric {id}.
func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	return id
}

// linkedTo returns the property ids linked to an owner (native permissions
// API), e.g. devices linked to user 5 (upstream ?userId=5).
func (m *Module) linkedTo(r *http.Request, x *xf, owner Kind, ownerLegacy int64, prop Kind) (map[uuid.UUID]bool, error) {
	oid, err := x.uuid(owner, ownerLegacy)
	if err != nil {
		return nil, err
	}
	items, err := m.listAll(r.Context(), r, "/permissions", q("ownerType", string(owner), "ownerId", oid.String(), "propertyType", string(prop)))
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	for _, it := range items {
		if strOf(it["propertyType"]) == string(prop) {
			out[uuidOf(it["propertyId"])] = true
		}
	}
	return out, nil
}

// latestPositionIDs maps device UUID → latest position id (native latest).
func (m *Module) latestPositionIDs(ctx context.Context, r *http.Request, devices []uuid.UUID) map[uuid.UUID]int64 {
	out := map[uuid.UUID]int64{}
	if len(devices) == 0 {
		return out
	}
	// native GET /positions takes one deviceId; without it it returns the
	// latest position of every visible device.
	qv := url.Values{}
	if len(devices) == 1 {
		qv.Set("deviceId", devices[0].String())
	}
	items, err := m.listAll(ctx, r, "/positions", qv)
	if err != nil {
		return out
	}
	for _, p := range items {
		out[uuidOf(p["deviceId"])] = int64Of(p["id"])
	}
	return out
}

func (m *Module) listEntity(e *entity) http.HandlerFunc {
	return m.authed(func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		qv := r.URL.Query()
		nq := url.Values{}
		kw := strings.TrimSpace(qv.Get("keyword"))
		if kw != "" && e.search != "" {
			nq.Set(e.search, kw)
		}
		var restrict map[uuid.UUID]bool
		intersect := func(s map[uuid.UUID]bool) {
			if restrict == nil {
				restrict = s
				return
			}
			for id := range restrict {
				if !s[id] {
					delete(restrict, id)
				}
			}
		}
		if uid := int64Of(qv.Get("userId")); uid > 0 {
			s, err := m.linkedTo(r, x, KindUser, uid, e.kind)
			if err != nil {
				m.fail(w, r, KindUser, err)
				return
			}
			intersect(s)
		}
		if gid := int64Of(qv.Get("groupId")); gid > 0 {
			if e.kind == KindDevice {
				g, err := x.uuid(KindGroup, gid)
				if err != nil {
					m.fail(w, r, KindGroup, err)
					return
				}
				nq.Set("groupId", g.String())
			} else {
				s, err := m.linkedTo(r, x, KindGroup, gid, e.kind)
				if err != nil {
					m.fail(w, r, KindGroup, err)
					return
				}
				intersect(s)
			}
		}
		if did := int64Of(qv.Get("deviceId")); did > 0 && e.kind != KindDevice {
			s, err := m.linkedTo(r, x, KindDevice, did, e.kind)
			if err != nil {
				if !e.deviceFilter {
					m.fail(w, r, KindDevice, err)
					return
				}
				d, err2 := x.uuid(KindDevice, did)
				if err2 != nil {
					m.fail(w, r, KindDevice, err2)
					return
				}
				nq.Set("deviceId", d.String())
			} else {
				intersect(s)
			}
		}
		if e.kind == KindDevice {
			for _, v := range qv["id"] {
				id, err := x.uuid(KindDevice, int64Of(v))
				if err != nil {
					continue // upstream silently omits unknown ids
				}
				nq.Add("id", id.String())
			}
			if len(qv["id"]) > 0 && len(nq["id"]) == 0 {
				okJSON(w, []obj{})
				return
			}
		}
		items, err := m.listAll(r.Context(), r, e.native, nq)
		if err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		if e.kind == KindDevice && len(qv["uniqueId"]) > 0 {
			want := map[string]bool{}
			for _, u := range qv["uniqueId"] {
				want[u] = true
			}
			items = filterItems(items, func(it obj) bool { return want[strOf(it["uniqueId"])] })
		}
		if restrict != nil {
			items = filterItems(items, func(it obj) bool { return restrict[uuidOf(it["id"])] })
		}
		if kw != "" && e.search == "" {
			lk := strings.ToLower(kw)
			items = filterItems(items, func(it obj) bool {
				for _, f := range e.searchFields {
					if strings.Contains(strings.ToLower(strOf(it[f])), lk) {
						return true
					}
				}
				return false
			})
		}
		out := m.toUpList(r, x, e, items)
		sortByID(out)
		if off := int(int64Of(qv.Get("offset"))); off > 0 {
			if off >= len(out) {
				out = out[:0]
			} else {
				out = out[off:]
			}
		}
		if lim := int(int64Of(qv.Get("limit"))); lim > 0 && lim < len(out) {
			out = out[:lim]
		}
		if boolOf(qv.Get("excludeAttributes")) {
			for _, o := range out {
				delete(o, "attributes")
			}
		}
		okJSON(w, out)
	})
}

func filterItems(items []obj, keep func(obj) bool) []obj {
	out := items[:0:0]
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

func sortByID(out []obj) {
	sort.SliceStable(out, func(i, j int) bool { return int64Of(out[i]["id"]) < int64Of(out[j]["id"]) })
}

// toUpList converts native items (prefetching references, device positionIds).
func (m *Module) toUpList(r *http.Request, x *xf, e *entity, items []obj) []obj {
	x.prefetch(items, e.refs)
	for _, it := range items {
		x.ids.put(e.kind, int64Of(it["legacyId"]), uuidOf(it["id"]))
	}
	if e.kind == KindDevice {
		ids := make([]uuid.UUID, 0, len(items))
		for _, it := range items {
			ids = append(ids, uuidOf(it["id"]))
		}
		pos := m.latestPositionIDs(r.Context(), r, ids)
		for _, it := range items {
			it["positionId"] = pos[uuidOf(it["id"])]
		}
	}
	out := make([]obj, 0, len(items))
	for _, it := range items {
		out = append(out, e.toUp(x, it))
	}
	return out
}

// getNative loads the native object for an upstream id.
func (m *Module) getNative(r *http.Request, x *xf, e *entity, legacy int64) (uuid.UUID, obj, error) {
	id, err := x.uuid(e.kind, legacy)
	if err != nil {
		return uuid.Nil, nil, err
	}
	var n obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodGet, e.native+"/"+id.String(), nil, nil, &n); err != nil {
		return id, nil, err
	}
	return id, n, nil
}

func (m *Module) upOne(r *http.Request, x *xf, e *entity, n obj) obj {
	return m.toUpList(r, x, e, []obj{n})[0]
}

func (m *Module) getEntity(e *entity) http.HandlerFunc {
	return m.authed(func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		_, n, err := m.getNative(r, x, e, pathID(r))
		if err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		okJSON(w, m.upOne(r, x, e, n))
	})
}

// prepareHook lets a resource adjust the native body (JEXL conversion).
type prepareHook func(r *http.Request, x *xf, u, prev, body obj) error

func (m *Module) createEntity(e *entity, hook prepareHook) http.HandlerFunc {
	return m.authed(func(w http.ResponseWriter, r *http.Request) {
		m.doCreate(w, r, e, hook)
	})
}

func (m *Module) doCreate(w http.ResponseWriter, r *http.Request, e *entity, hook prepareHook) {
	x := m.xf(r)
	var u obj
	if err := decodeUpstream(w, r, &u, 0); err != nil {
		m.fail(w, r, e.kind, err)
		return
	}
	body, err := e.toNative(x, u, nil)
	if err != nil {
		m.fail(w, r, e.kind, err)
		return
	}
	if hook != nil {
		if err := hook(r, x, u, nil, body); err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
	}
	var n obj
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, e.native, nil, body, &n); err != nil {
		m.fail(w, r, e.kind, err)
		return
	}
	okJSON(w, m.upOne(r, x, e, n))
}

func (m *Module) updateEntity(e *entity, hook prepareHook) http.HandlerFunc {
	return m.authed(func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		var u obj
		if err := decodeUpstream(w, r, &u, 0); err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		legacy := pathID(r)
		if legacy <= 0 {
			legacy = int64Of(u["id"])
		}
		id, prev, err := m.getNative(r, x, e, legacy)
		if err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		body, err := e.toNative(x, u, prev)
		if err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		if hook != nil {
			if err := hook(r, x, u, prev, body); err != nil {
				m.fail(w, r, e.kind, err)
				return
			}
		}
		var n obj
		if _, err := m.jsonCall(r.Context(), r, http.MethodPut, e.native+"/"+id.String(), nil, body, &n); err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		okJSON(w, m.upOne(r, x, e, n))
	})
}

func (m *Module) deleteEntity(e *entity) http.HandlerFunc {
	return m.authed(func(w http.ResponseWriter, r *http.Request) {
		x := m.xf(r)
		id, err := x.uuid(e.kind, pathID(r))
		if err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		if _, err := m.jsonCall(r.Context(), r, http.MethodDelete, e.native+"/"+id.String(), nil, nil, nil); err != nil {
			m.fail(w, r, e.kind, err)
			return
		}
		noContent(w)
	})
}

// jexlHook converts upstream JEXL expressions with the attributes module's
// converter. Unsupported constructs are rejected with the converter
// diagnostics (never silently converted). An unchanged expression on update
// (the stored CEL echoed back by a client) is kept as is.
func (m *Module) jexlHook(r *http.Request, x *xf, u, prev, body obj) error {
	expr := strOf(u["expression"])
	if _, ok := u["expression"]; !ok && prev != nil {
		body["expression"] = prev["expression"]
		return nil
	}
	if prev != nil && expr == strOf(prev["expression"]) {
		body["expression"] = expr
		return nil
	}
	cel, _, err := m.convertJEXL(r, expr, strOf(body["attribute"]))
	if err != nil {
		return err
	}
	body["expression"] = cel
	return nil
}

// jexlDiagnostic is a converter message.
type jexlDiagnostic struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Position int    `json:"position"`
}

// convertJEXL calls the native converter. attribute is the target of the
// computed attribute ("" when the result is not stored); the diagnostics of
// a successful conversion describe changed semantics.
func (m *Module) convertJEXL(r *http.Request, expr, attribute string) (string, []jexlDiagnostic, error) {
	var conv struct {
		CEL         string           `json:"cel"`
		Supported   bool             `json:"supported"`
		Diagnostics []jexlDiagnostic `json:"diagnostics"`
	}
	if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/attributes/computed/convert-jexl", nil,
		obj{"expression": expr, "attribute": attribute}, &conv); err != nil {
		return "", nil, err
	}
	if !conv.Supported || conv.CEL == "" {
		var parts []string
		for _, d := range conv.Diagnostics {
			parts = append(parts, d.Severity+" at "+strconv.Itoa(d.Position)+": "+d.Message)
		}
		return "", nil, badRequest("Unsupported JEXL expression: " + strings.Join(parts, "; "))
	}
	return conv.CEL, conv.Diagnostics, nil
}

// mountEntity registers the five CRUD routes of a resource.
func (m *Module) mountEntity(r chi.Router, e *entity, hook prepareHook, create http.HandlerFunc) {
	base := "/api/" + e.up
	r.Get(base, m.listEntity(e))
	if create == nil {
		create = m.createEntity(e, hook)
	}
	r.Post(base, create)
	r.Get(base+"/{id:[0-9]+}", m.getEntity(e))
	r.Put(base+"/{id:[0-9]+}", m.updateEntity(e, hook))
	r.Delete(base+"/{id:[0-9]+}", m.deleteEntity(e))
}
