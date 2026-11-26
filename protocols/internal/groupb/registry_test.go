package groupb_test

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/aplicom"
	"trackcore/protocols/atrack"
	"trackcore/protocols/dualcam"
	"trackcore/protocols/meitrack"
	"trackcore/protocols/navis"
	"trackcore/protocols/naviset"
	"trackcore/protocols/progress"
	"trackcore/protocols/suntech"
	"trackcore/protocols/wialon"
	"trackcore/protocols/xexun2"
)

// TestGroupBRegisters registers every group B adapter into one registry
// (upstream candidate catalogue) and checks id, port, transports and command
// declarations against the pinned upstream candidate entries.
func TestGroupBRegisters(t *testing.T) {
	adapters := []protocol.Adapter{suntech.New(), navis.New(), naviset.New(), atrack.New(), aplicom.New(),
		meitrack.New(), wialon.New(), progress.New(), dualcam.New(), xexun2.New()}
	candidates := registry.New()
	r := registry.New()
	for _, a := range adapters {
		m := a.Manifest()
		c, ok := candidates.Manifest(m.ID)
		if !ok {
			t.Errorf("%s: not an upstream candidate id", m.ID)
			continue
		}
		if err := registry.Validate(m, true, false); err != nil {
			t.Error(err)
		}
		if m.DefaultPort != c.UpstreamPort || m.UpstreamPort != c.UpstreamPort {
			t.Errorf("%s: port %d/%d, upstream %d", m.ID, m.DefaultPort, m.UpstreamPort, c.UpstreamPort)
		}
		if len(m.Transports) != len(c.Transports) {
			t.Errorf("%s: transports %v, upstream %v", m.ID, m.Transports, c.Transports)
		}
		for _, uc := range c.UpstreamCommands {
			if !m.Supports(uc) {
				t.Errorf("%s: upstream command %s not encodable", m.ID, uc)
			}
		}
		if !m.Supports(protocol.CommandCustom) {
			t.Errorf("%s: custom command (upstream BaseProtocol fallback) missing", m.ID)
		}
		if m.Status != protocol.StatusImplemented && m.Status != protocol.StatusPartial {
			t.Errorf("%s: status %s", m.ID, m.Status)
		}
		if err := r.Register(a); err != nil {
			t.Error(err)
		}
	}
}
