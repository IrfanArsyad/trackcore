package calendars

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

// maxJSONBody leaves room for JSON escaping of a maximal iCalendar payload.
const maxJSONBody = 2*MaxDataBytes + 64<<10

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.List(r.Context(), page)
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
	c, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.Decode(w, r, &in, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, c)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in Input
	if err := httpx.Decode(w, r, &in, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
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

// importICS accepts a raw .ics body (text/calendar, text/plain or
// application/octet-stream), at most MaxDataBytes.
func (h handler) importICS(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
	switch ct {
	case "text/calendar", "text/plain", "application/octet-stream", "application/ics":
	default:
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type",
			Message: "expected text/calendar"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxDataBytes))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			httpx.WriteError(w, r, httpx.ErrTooLarge)
			return
		}
		httpx.WriteError(w, r, httpx.BadRequest("unreadable body"))
		return
	}
	c, err := h.s.Import(r.Context(), r.URL.Query().Get("name"), body)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, c)
}

func (h handler) check(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in CheckInput
	if r.ContentLength != 0 {
		if err := httpx.Decode(w, r, &in, 4096); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	var t = h.s.d.Now()
	if in.Time != nil {
		t = in.Time.UTC()
	}
	res, err := h.s.Check(r.Context(), id, t)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}
