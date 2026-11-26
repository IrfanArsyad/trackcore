// Package poi implements TC-20: points of interest (CRUD, category,
// coordinates stored as PostGIS points with a GIST index), text + bbox
// search, GeoJSON import/export with validation and limits, and the
// tenant-administered external overlay map layer configuration.
package poi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// Module wires the POI service into the module registry.
type Module struct {
	module.Base
	Service *Service
}

// New constructs the module.
func New(d Deps) *Module { return &Module{Service: NewService(d)} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "poi", Version: "1.0.0", Required: false,
		Dependencies: []string{"identity"},
		Permissions:  []string{"poi:read", "poi:write", "map.layers:write"},
		Routes:       []string{"/api/v1/poi", "/api/v1/map/layers"},
		OwnedTables:  []string{"pois", "map_layers"},
		Description:  "Points of interest, search, GeoJSON import/export and external overlay layers",
	}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	h := handler{m.Service}
	r.Route("/poi", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/search", h.search)
		r.Post("/import", h.importGeoJSON)
		r.Get("/export", h.export)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Delete("/{id}", h.delete)
	})
	r.Get("/map/layers", h.layers)
	r.Put("/map/layers", h.setLayers)
}

type handler struct{ s *Service }

func (h handler) filter(r *http.Request) (SearchFilter, error) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		return SearchFilter{}, err
	}
	q := r.URL.Query()
	bbox, err := ParseBBox(q.Get("bbox"))
	if err != nil {
		return SearchFilter{}, err
	}
	return SearchFilter{Query: q.Get("q"), Category: q.Get("category"), BBox: bbox, Page: page}, nil
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	f, err := h.filter(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, next, err := h.s.Search(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) search(w http.ResponseWriter, r *http.Request) {
	f, err := h.filter(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f.Query == "" && f.BBox == nil && f.Category == "" {
		httpx.WriteError(w, r, httpx.Invalid("q", "q, bbox or category required"))
		return
	}
	items, next, err := h.s.Search(r.Context(), f)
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
	p, err := h.s.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, p)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var in POIInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := h.s.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, p)
}

func (h handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in POIInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := h.s.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, p)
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

func (h handler) importGeoJSON(w http.ResponseWriter, r *http.Request) {
	fc, err := ReadCollection(w, r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rep, err := h.s.Import(r.Context(), fc, httpx.QueryBool(r, "dryRun"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rep)
}

func (h handler) export(w http.ResponseWriter, r *http.Request) {
	fc, err := h.s.Export(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="poi.geojson"`)
	w.Header().Set("Content-Type", "application/geo+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = jsonEncode(w, fc)
}

func (h handler) layers(w http.ResponseWriter, r *http.Request) {
	ls, err := h.s.Layers(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"layers": ls})
}

func (h handler) setLayers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Layers []LayerInput `json:"layers"`
	}
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ls, err := h.s.SetLayers(r.Context(), in.Layers)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"layers": ls})
}
