package devices

import (
	"net/http"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

func (h handler) listDevices(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 500, 5000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := ListFilter{Query: r.URL.Query().Get("q"), Status: r.URL.Query().Get("status"),
		UniqueID: r.URL.Query().Get("uniqueId"), Page: page}
	if gs, err := httpx.QueryUUIDs(r, "groupId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if len(gs) > 0 {
		f.GroupID = &gs[0]
	}
	if f.IDs, err = httpx.QueryUUIDs(r, "id"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.List(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getDevice(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, d)
}

func (h handler) createDevice(w http.ResponseWriter, r *http.Request) {
	var in DeviceInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, d)
}

func (h handler) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in DeviceInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, d)
}

func (h handler) deleteDevice(w http.ResponseWriter, r *http.Request) {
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

func (h handler) effectiveAttributes(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	attrs, err := h.s.EffectiveAttributesFor(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"deviceId": id, "attributes": attrs})
}

func (h handler) listGroups(w http.ResponseWriter, r *http.Request) {
	gs, err := h.s.ListGroups(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(gs, ""))
}

func (h handler) getGroup(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.GetGroup(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, g)
}

func (h handler) createGroup(w http.ResponseWriter, r *http.Request) {
	var in GroupInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.CreateGroup(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, g)
}

func (h handler) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in GroupInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	g, err := h.s.UpdateGroup(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, g)
}

func (h handler) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.DeleteGroup(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
