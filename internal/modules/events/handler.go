package events

import (
	"net/http"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

// parseListFilter validates GET /events query parameters.
func (h handler) parseListFilter(r *http.Request) (ListFilter, error) {
	var f ListFilter
	page, err := httpx.ParsePage(r, DefaultRangeLimit, h.s.d.Tracking.MaxPageSize)
	if err != nil {
		return f, err
	}
	f.Page = page
	if f.DeviceIDs, err = httpx.QueryUUIDs(r, "deviceId"); err != nil {
		return f, err
	}
	if f.Types, err = ValidTypes(r.URL.Query()["type"]); err != nil {
		return f, err
	}
	if f.From, f.To, err = httpx.TimeRange(r, h.s.d.Tracking.MaxQueryRange.Duration); err != nil {
		return f, err
	}
	return f, nil
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	f, err := h.parseListFilter(r)
	if err != nil {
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

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("event"))
		return
	}
	e, err := h.s.GetVisible(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, e)
}
