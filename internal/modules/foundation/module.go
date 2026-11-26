// Package foundation exposes build provenance and the pinned upstream
// parity inventory (TC-00-001 freeze, TC-00-002 inventory) to server
// administrators. It has no runtime dependencies.
package foundation

import (
	"encoding/csv"
	"io/fs"
	"net/http"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/go-chi/chi/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

// Build carries build-time metadata (set via -ldflags in Makefile/Dockerfile).
type Build struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Module is the foundation module.
type Module struct {
	module.Base
	build  Build
	parity fs.FS
}

// New creates the module.
func New(b Build, parityFS fs.FS) *Module { return &Module{build: b, parity: parityFS} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{ID: "foundation", Version: "1.0.0", Required: true,
		Routes:      []string{"/api/v1/admin/build", "/api/v1/admin/parity"},
		Description: "Build provenance, pinned upstream inventory and parity matrices"}
}

// Routes implements module.Router.
func (m *Module) Routes(r chi.Router) {
	r.Get("/admin/build", m.buildInfo)
	r.Get("/admin/parity", m.parityIndex)
	r.Get("/admin/parity/{name}", m.parityFile)
}

func (m *Module) buildInfo(w http.ResponseWriter, r *http.Request) {
	if _, err := auth.RequireServerAdmin(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	deps := []map[string]string{}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			deps = append(deps, map[string]string{"path": d.Path, "version": d.Version})
		}
	}
	httpx.OK(w, map[string]any{"build": m.build, "go": runtime.Version(), "dependencies": deps})
}

// files exposed by name.
var parityFiles = map[string]string{
	"pin":                 "upstream/PIN.txt",
	"api":                 "upstream/api.csv",
	"protocols":           "upstream/protocols.csv",
	"ports":               "upstream/ports.csv",
	"config":              "upstream/config-candidates.csv",
	"feature-matrix":      "feature-matrix.csv",
	"protocol-candidates": "protocol-candidates.csv",
}

func (m *Module) parityIndex(w http.ResponseWriter, r *http.Request) {
	if _, err := auth.RequireServerAdmin(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pin, _ := fs.ReadFile(m.parity, parityFiles["pin"])
	pinMap := map[string]string{}
	for _, line := range strings.Split(string(pin), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			pinMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	counts := map[string]int{}
	for name, path := range parityFiles {
		if name == "pin" {
			continue
		}
		rows, err := m.readCSV(path)
		if err == nil && len(rows) > 0 {
			counts[name] = len(rows) - 1
		}
	}
	status := map[string]int{}
	if rows, err := m.readCSV(parityFiles["feature-matrix"]); err == nil && len(rows) > 1 {
		idx := indexOf(rows[0], "status")
		for _, row := range rows[1:] {
			if idx >= 0 && idx < len(row) {
				status[row[idx]]++
			}
		}
	}
	httpx.OK(w, map[string]any{"pin": pinMap, "counts": counts, "featureStatus": status})
}

func (m *Module) parityFile(w http.ResponseWriter, r *http.Request) {
	if _, err := auth.RequireServerAdmin(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	path, ok := parityFiles[chi.URLParam(r, "name")]
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("parity file"))
		return
	}
	rows, err := m.readCSV(path)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(rows) == 0 {
		httpx.OK(w, map[string]any{"columns": []string{}, "rows": [][]string{}})
		return
	}
	httpx.OK(w, map[string]any{"columns": rows[0], "rows": rows[1:]})
}

func (m *Module) readCSV(path string) ([][]string, error) {
	f, err := m.parity.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cr := csv.NewReader(f)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err == nil && len(rows) > 0 && len(rows[0]) > 0 {
		rows[0][0] = strings.TrimPrefix(rows[0][0], "\xef\xbb\xbf")
	}
	return rows, err
}

func indexOf(cols []string, name string) int {
	for i, c := range cols {
		if c == name {
			return i
		}
	}
	return -1
}
