package trips

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: validate, delegate. Authorization
// lives in the service.
type handler struct{ s *Service }

func (h handler) query(w http.ResponseWriter, r *http.Request) ([]uuid.UUID, time.Time, time.Time, bool) {
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err == nil && len(ids) == 0 {
		err = httpx.Invalid("deviceId", "required")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return nil, time.Time{}, time.Time{}, false
	}
	from, to, err := httpx.TimeRange(r, h.s.d.MaxRange)
	if err != nil {
		httpx.WriteError(w, r, err)
		return nil, time.Time{}, time.Time{}, false
	}
	return ids, from, to, true
}

func (h handler) listTrips(w http.ResponseWriter, r *http.Request) {
	ids, from, to, ok := h.query(w, r)
	if !ok {
		return
	}
	items, err := h.s.ListTrips(r.Context(), ids, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) listStops(w http.ResponseWriter, r *http.Request) {
	ids, from, to, ok := h.query(w, r)
	if !ok {
		return
	}
	items, err := h.s.ListStops(r.Context(), ids, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) summary(w http.ResponseWriter, r *http.Request) {
	ids, from, to, ok := h.query(w, r)
	if !ok {
		return
	}
	items, err := h.s.Summaries(r.Context(), ids, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) recalculate(w http.ResponseWriter, r *http.Request) {
	var in RecalculateInput
	if err := httpx.Decode(w, r, &in, 4<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.s.Recalculate(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}
