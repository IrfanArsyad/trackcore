package reports

import (
	"bytes"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

const maxScheduleBody = 64 << 10

func (h handler) run(w http.ResponseWriter, r *http.Request) {
	kind := Kind(chi.URLParam(r, "kind"))
	format := Format(r.URL.Query().Get("format"))
	if format == "" {
		format = FormatJSON
	}
	if !format.Valid() {
		httpx.WriteError(w, r, httpx.Invalid("format", "must be json, csv or xlsx"))
		return
	}
	in, err := FiltersFromQuery(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rep, prefs, err := h.s.Run(r.Context(), kind, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if format == FormatJSON {
		httpx.OK(w, rep)
		return
	}
	var buf bytes.Buffer
	if err := Render(&buf, rep, format, prefs); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeFile(w, format.ContentType(), FileName(rep, format), buf.Bytes())
}

func writeFile(w http.ResponseWriter, ct, name string, b []byte) {
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (h handler) createJob(w http.ResponseWriter, r *http.Request) {
	var in JobInput
	if err := httpx.Decode(w, r, &in, maxScheduleBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := h.s.CreateJob(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, j)
}

func (h handler) listJobs(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 50, 500)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.ListJobs(r.Context(), page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := h.s.GetJob(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, j)
}

func (h handler) download(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	d, err := h.s.OpenDownload(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer func() { _ = d.File.Close() }()
	w.Header().Set("Content-Type", d.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.Name}))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, d.Name, d.ModTime, d.File)
}

func (h handler) listSchedules(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 500)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.ListSchedules(r.Context(), page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sc, err := h.s.GetSchedule(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, sc)
}

func (h handler) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in ScheduleInput
	if err := httpx.Decode(w, r, &in, maxScheduleBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sc, err := h.s.CreateSchedule(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, sc)
}

func (h handler) updateSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in ScheduleInput
	if err := httpx.Decode(w, r, &in, maxScheduleBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sc, err := h.s.UpdateSchedule(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, sc)
}

func (h handler) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.DeleteSchedule(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
