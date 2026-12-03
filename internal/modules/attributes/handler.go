package attributes

import (
	"net/http"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

const maxBody = 64 << 10

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 500, 5000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := ListFilter{Page: page}
	ds, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ds) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "only one device may be given"))
		return
	}
	if len(ds) == 1 {
		f.DeviceID = &ds[0]
	}
	gs, err := httpx.QueryUUIDs(r, "groupId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(gs) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("groupId", "only one group may be given"))
		return
	}
	if len(gs) == 1 {
		f.GroupID = &gs[0]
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
	a, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, a)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in AttributeInput
	if err := httpx.Decode(w, r, &in, maxBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, a)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in AttributeInput
	if err := httpx.Decode(w, r, &in, maxBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, a)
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

func (h handler) test(w http.ResponseWriter, r *http.Request) {
	var in TestInput
	if err := httpx.Decode(w, r, &in, maxBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.s.Test(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func (h handler) convert(w http.ResponseWriter, r *http.Request) {
	var in ConvertInput
	if err := httpx.Decode(w, r, &in, maxBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.s.ConvertJEXL(r.Context(), in.Expression, in.Attribute)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}
