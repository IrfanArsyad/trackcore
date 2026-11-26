package media

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

type handler struct{ s *Service }

func (h handler) routes(r chi.Router) {
	r.Route("/media", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.upload)
		r.Get("/usage", h.usage)
		r.Get("/limits", h.limits)
		r.Get("/{id}", h.get)
		r.Get("/{id}/content", h.content)
		r.Delete("/{id}", h.delete)
	})
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := ListFilter{Limit: page.Limit + 1, Offset: page.Offset}
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ids) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "at most one device"))
		return
	}
	if len(ids) == 1 {
		f.DeviceID = &ids[0]
	}
	if f.From, err = httpx.QueryTime(r, "from", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f.To, err = httpx.QueryTime(r, "to", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.To.After(f.From) {
		httpx.WriteError(w, r, httpx.Invalid("to", "must be after from"))
		return
	}
	items, err := h.s.List(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(httpx.Trim(items, page), page.Next(len(items))))
}

// upload accepts multipart/form-data with a "deviceId" field (or
// ?deviceId=) preceding a single "file" part. The body is streamed; it is
// never buffered in memory or on disk outside the storage backend.
func (h handler) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.s.d.Config.MaxFileBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type",
			Message: "expected multipart/form-data"})
		return
	}
	var deviceID uuid.UUID
	if q := r.URL.Query().Get("deviceId"); q != "" {
		if deviceID, err = uuid.Parse(q); err != nil {
			httpx.WriteError(w, r, httpx.Invalid("deviceId", "invalid id"))
			return
		}
	}
	for parts := 0; parts < 16; parts++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			httpx.WriteError(w, r, mapBodyErr(err))
			return
		}
		switch part.FormName() {
		case "deviceId":
			b, _ := io.ReadAll(io.LimitReader(part, 64))
			if deviceID, err = uuid.Parse(strings.TrimSpace(string(b))); err != nil {
				httpx.WriteError(w, r, httpx.Invalid("deviceId", "invalid id"))
				return
			}
		case "file":
			if deviceID == uuid.Nil {
				httpx.WriteError(w, r, httpx.Invalid("deviceId", "required before the file part"))
				return
			}
			m, err := h.s.Upload(r.Context(), deviceID, part.Header.Get("Content-Type"), part.FileName(), part)
			if err != nil {
				httpx.WriteError(w, r, mapBodyErr(err))
				return
			}
			httpx.Created(w, m)
			return
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<16))
		}
	}
	httpx.WriteError(w, r, httpx.Invalid("file", "required"))
}

func mapBodyErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return httpx.ErrTooLarge
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return err
	}
	if strings.Contains(err.Error(), "multipart") {
		return httpx.BadRequest("malformed multipart body")
	}
	return err
}

func (h handler) usage(w http.ResponseWriter, r *http.Request) {
	u, err := h.s.Usage(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, u)
}

func (h handler) limits(w http.ResponseWriter, r *http.Request) {
	l, err := h.s.Limits(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	httpx.JSON(w, http.StatusOK, l)
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, m)
}

// content streams the blob with Range/conditional support. The response is
// sandboxed (CSP sandbox, nosniff) so a crafted file can never execute in
// the application origin.
func (h handler) content(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rng := r.Header.Get("Range")
	auditIt := r.Method == http.MethodGet && (rng == "" || strings.HasPrefix(rng, "bytes=0-"))
	m, obj, err := h.s.Open(r.Context(), id, auditIt)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer obj.Close()
	disp := "inline"
	if httpx.QueryBool(r, "download") {
		disp = "attachment"
	}
	hd := w.Header()
	hd.Set("Content-Type", m.ContentType)
	hd.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": m.Name}))
	hd.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "private, max-age=3600")
	hd.Set("ETag", `"`+m.SHA256+`"`)
	http.ServeContent(w, r, m.Name, m.CapturedAt, obj)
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
