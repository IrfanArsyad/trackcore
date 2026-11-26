package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the services: validate, delegate. Authorization
// lives in the services.
type handler struct{ m *Module }

func (h handler) settingsSchema(w http.ResponseWriter, r *http.Request) {
	defs, err := h.m.Settings.Schema(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(defs, ""))
}

func (h handler) getSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.m.Settings.View(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]json.RawMessage
	if err := httpx.Decode(w, r, &in, MaxSettingsBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.m.Settings.Update(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) listModules(w http.ResponseWriter, r *http.Request) {
	mods, err := h.m.Modules.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(mods, ""))
}

type moduleInput struct {
	Enabled *bool `json:"enabled"`
}

func (h handler) putModule(w http.ResponseWriter, r *http.Request) {
	var in moduleInput
	if err := httpx.Decode(w, r, &in, 1<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Enabled == nil {
		httpx.WriteError(w, r, httpx.Invalid("enabled", "required"))
		return
	}
	res, err := h.m.Modules.SetEnabled(r.Context(), chi.URLParam(r, "id"), *in.Enabled)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func optionalUUID(r *http.Request, name string) (*uuid.UUID, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, httpx.Invalid(name, "must be a UUID")
	}
	return &id, nil
}

func (h handler) audit(w http.ResponseWriter, r *http.Request) {
	q := AuditQuery{Action: r.URL.Query().Get("action"), ObjectType: r.URL.Query().Get("objectType"),
		ObjectID: r.URL.Query().Get("objectId"), Outcome: r.URL.Query().Get("outcome")}
	var err error
	if r.URL.Query().Get("from") == "" && r.URL.Query().Get("to") == "" {
		q.To = h.m.d.Now().UTC().Add(time.Second)
		q.From = q.To.Add(-7 * 24 * time.Hour)
	} else if q.From, q.To, err = httpx.TimeRange(r, MaxAuditRange); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.ActorID, err = optionalUUID(r, "actorId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.TenantID, err = optionalUUID(r, "tenantId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := httpx.ParsePage(withoutCursor(r), 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q.Limit = page.Limit
	if q.BeforeID, err = ParseAuditCursor(r.URL.Query().Get("cursor")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.m.Audit.Query(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) statistics(w http.ResponseWriter, r *http.Request) {
	var q StatsQuery
	var err error
	if q.From, err = httpx.QueryTime(r, "from", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.To, err = httpx.QueryTime(r, "to", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if q.TenantID, err = optionalUUID(r, "tenantId"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	st, err := h.m.Stats.Get(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, st)
}

func (h handler) health(w http.ResponseWriter, r *http.Request) {
	hl, err := h.m.Ops.Health(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, hl)
}

func (h handler) jobs(w http.ResponseWriter, r *http.Request) {
	js, err := h.m.Ops.Jobs(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(js, ""))
}

func (h handler) runJob(w http.ResponseWriter, r *http.Request) {
	res, err := h.m.Ops.RunJob(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func (h handler) outbox(w http.ResponseWriter, r *http.Request) {
	v, err := h.m.Ops.Outbox(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) requeue(w http.ResponseWriter, r *http.Request) {
	consumer := chi.URLParam(r, "consumer")
	n, err := h.m.Ops.Requeue(r.Context(), consumer)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"consumer": consumer, "requeued": n})
}

func (h handler) listBackups(w http.ResponseWriter, r *http.Request) {
	list, err := h.m.Backups.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(list, ""))
}

func (h handler) createBackup(w http.ResponseWriter, r *http.Request) {
	info, err := h.m.Backups.Create(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, info)
}

type restoreInput struct {
	Confirm string `json:"confirm"`
}

func (h handler) restoreBackup(w http.ResponseWriter, r *http.Request) {
	var in restoreInput
	if err := httpx.Decode(w, r, &in, 1<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.m.Backups.Restore(r.Context(), chi.URLParam(r, "name"), in.Confirm)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func (h handler) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := h.m.Backups.Delete(r.Context(), chi.URLParam(r, "name")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) downloadBackup(w http.ResponseWriter, r *http.Request) {
	f, info, err := h.m.Backups.Open(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+info.Name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Backup-Size", strconv.FormatInt(info.Size, 10))
	http.ServeContent(w, r, info.Name, info.CreatedAt, f)
}

// withoutCursor returns a shallow copy of r without the cursor parameter so
// httpx.ParsePage (offset cursors) only parses ?limit= for keyset lists.
func withoutCursor(r *http.Request) *http.Request {
	q := r.URL.Query()
	if q.Get("cursor") == "" {
		return r
	}
	q.Del("cursor")
	u := *r.URL
	u.RawQuery = q.Encode()
	c := r.Clone(r.Context())
	c.URL = &u
	return c
}
