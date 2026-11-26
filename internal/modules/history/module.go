// Package history implements TC-08: bounded, keyset-paginated historical
// routes with speed-band segments, stop and event markers, timeline
// support (time-ordered points, seek index), Douglas–Peucker
// simplification that preserves first/last, stop and event points,
// optional map matching with explicit provenance, and GPX/KML/CSV/GeoJSON
// export (CSV formula-injection safe).
package history

import (
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// Module wires the history service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "history", Version: "1.0.0", Required: false,
		Dependencies: []string{"positions", "tracking"},
		Permissions:  []string{"history:read", "history:export"},
		Routes:       []string{"/api/v1/history/route", "/api/v1/history/export"},
		OwnedTables:  []string{},
		Description:  "Historical routes, simplification, markers and export",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	r.Get("/history/route", m.route)
	r.Get("/history/export", m.export)
}

func parseFloats(s string) ([]float64, error) {
	if s == "" {
		return nil, nil
	}
	var out []float64
	for _, part := range strings.Split(s, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return nil, httpx.Invalid("bands", "must be comma separated km/h thresholds")
		}
		out = append(out, v)
	}
	return out, nil
}

func deviceParam(r *http.Request) (q RouteQuery, err error) {
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		return q, err
	}
	if len(ids) != 1 {
		return q, httpx.Invalid("deviceId", "exactly one deviceId required")
	}
	q.DeviceID = ids[0]
	if q.From, q.To, err = httpx.TimeRange(r, 0); err != nil {
		return q, err
	}
	return q, nil
}

func (m *Module) route(w http.ResponseWriter, r *http.Request) {
	q, err := deviceParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v := r.URL.Query()
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, httpx.Invalid("limit", "must be a positive integer"))
			return
		}
		q.Limit = n
	}
	if q.Cursor, err = DecodeCursor(v.Get("cursor")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q.Simplify = httpx.QueryBool(r, "simplify")
	if s := v.Get("tolerance"); s != "" {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			httpx.WriteError(w, r, httpx.Invalid("tolerance", "must be a number of metres"))
			return
		}
		q.Tolerance, q.Simplify = f, true
	}
	q.Matched = httpx.QueryBool(r, "matched")
	if q.Bands, err = parseFloats(v.Get("bands")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if t, err := httpx.QueryTime(r, "seek", false); err != nil {
		httpx.WriteError(w, r, err)
		return
	} else if !t.IsZero() {
		q.Seek = &t
	}
	route, err := m.Service.Route(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, route)
}

func (m *Module) export(w http.ResponseWriter, r *http.Request) {
	q, err := deviceParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "gpx"
	}
	f, err := m.Service.Export(r.Context(), q.DeviceID, q.From, q.To, format)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.FileName}))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Export-Points", strconv.Itoa(f.Points))
	if err := f.Render(w); err != nil {
		m.Service.d.Log.Warn("history export write failed", "err", err)
	}
}
