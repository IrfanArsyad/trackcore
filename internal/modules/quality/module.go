// Package quality registers the release-gate module of TC-31 in the module
// graph. It has no runtime behaviour; its dependency list mirrors
// docs/modules/quality.md so the registry proves every quality-gated module
// is present. The gate itself lives in tests/ (security, isolation, fuzz,
// load, soak, restore, E2E) and docs/RELEASE-GATE.md.
package quality

import "trackcore/internal/core/module"

// Module is the manifest-only quality module.
type Module struct{ module.Base }

// New creates the module.
func New() *Module { return &Module{} }

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{ID: "quality", Version: "1.0.0", Required: false,
		Dependencies: []string{"compatibility", "operations", "ui", "simulator", "reports", "notifications",
			"commands", "media", "forwarding", "admin", "sharing", "orders", "poi", "location", "attributes", "history"},
		Description: "Release gate: isolation, security, fuzz, load, soak, restore and E2E evidence"}
}
