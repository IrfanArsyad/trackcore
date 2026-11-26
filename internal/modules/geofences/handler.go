package geofences

import (
	"net/http"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

// maxGeofenceBody allows large polygons (10k vertices) in one request.
const maxGeofenceBody = 2 << 20

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 500, 5000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := ListFilter{Query: r.URL.Query().Get("q"), Page: page}
	ds, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ds) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "at most one device"))
		return
	}
	if len(ds) == 1 {
		f.DeviceID = &ds[0]
	}
	items, next, err := h.s.List(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, g)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.Decode(w, r, &in, maxGeofenceBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, g)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in Input
	if err := httpx.Decode(w, r, &in, maxGeofenceBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, g)
}

func (h handler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.Delete(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) visits(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 1000, 10000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	from, to, err := httpx.TimeRange(r, h.s.d.MaxRange)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := VisitFilter{From: from, To: to}
	if f.DeviceIDs, err = httpx.QueryUUIDs(r, "deviceId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f.GeofenceIDs, err = httpx.QueryUUIDs(r, "geofenceId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(f.DeviceIDs) > 500 || len(f.GeofenceIDs) > 500 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "at most 500 ids per filter"))
		return
	}
	items, next, err := h.s.Visits(r.Context(), f, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}
