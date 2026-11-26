// Package protocolsdk is the protocol SDK module (TC-04). It owns the
// protocol registry instance shared by the gateway (listeners), the
// commands module (capability discovery: SupportedCommands, EncodeText,
// PermitsRetry) and admin views, and exposes it through registry.Catalog.
// The SDK itself lives in internal/protocol (registry, framing, binary,
// checksum, protocoltest); adapters live in protocols/<name>.
package protocolsdk

import (
	"fmt"

	"trackcore/internal/core/module"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/all"
)

// Deps are the module dependencies.
type Deps struct {
	// Registry is the shared registry. When nil, New builds the upstream
	// candidate catalogue with every adapter of protocols/all registered.
	Registry *registry.Registry
}

// Module is the protocolsdk module.
type Module struct {
	module.Base
	reg *registry.Registry
}

// New constructs the module.
func New(d Deps) (*Module, error) {
	r := d.Registry
	if r == nil {
		var err error
		if r, err = all.NewRegistry(); err != nil {
			return nil, fmt.Errorf("protocolsdk: %w", err)
		}
	}
	return &Module{reg: r}, nil
}

// Manifest implements module.Module.
func (m *Module) Manifest() module.Manifest {
	return module.Manifest{
		ID: "protocolsdk", Version: "1.0.0", Required: true,
		Dependencies: []string{"gateway"},
		Description:  "Protocol adapter registry, framing/binary/checksum SDK, fixtures and command capabilities",
	}
}

// Registry returns the shared registry.
func (m *Module) Registry() *registry.Registry { return m.reg }

// Catalog returns the read-only catalogue (commands module dependency).
func (m *Module) Catalog() registry.Catalog { return m.reg }

var _ module.Module = (*Module)(nil)
