package positions

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

func parseIDs(r *http.Request) ([]int64, error) {
	var out []int64
	for _, v := range r.URL.Query()["id"] {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.ParseInt(part, 10, 64)
			if err != nil || n <= 0 {
				return nil, httpx.Invalid("id", "invalid position id "+part)
			}
			out = append(out, n)
		}
	}
	return out, nil
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	var q Query
	var err error
	if q.IDs, err = parseIDs(r); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	devs, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(devs) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "exactly one deviceId expected"))
		return
	}
	if len(devs) == 1 {
		q.DeviceID = &devs[0]
	}
	if q.From, err = httpx.QueryTime(r, "from", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.To, err = httpx.QueryTime(r, "to", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, httpx.Invalid("limit", "must be a positive integer"))
			return
		}
		q.Limit = n
	}
	if q.Cursor, err = DecodeCursor(r.URL.Query().Get("cursor")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.ListPositions(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, r, httpx.NotFound("position"))
		return
	}
	var fix *time.Time
	if t, err := httpx.QueryTime(r, "fixTime", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if !t.IsZero() {
		fix = &t
	}
	p, err := h.s.GetPosition(r.Context(), id, fix)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, p)
}

func (h handler) deleteRange(w http.ResponseWriter, r *http.Request) {
	devs, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(devs) != 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "exactly one deviceId required"))
		return
	}
	from, to, err := httpx.TimeRange(r, 0)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := h.s.DeleteRange(r.Context(), devs[0], from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("X-Deleted-Count", strconv.FormatInt(n, 10))
	httpx.NoContent(w)
}

func (h handler) accumulators(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "deviceId"))
	if err != nil {
		httpx.WriteError(w, r, httpx.NotFound("device"))
		return
	}
	var in Accumulators
	if err := httpx.Decode(w, r, &in, 4<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := h.s.UpdateAccumulators(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, p)
}
