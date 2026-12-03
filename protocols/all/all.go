// Package all wires every implemented protocol adapter into a registry.
//
// To add a protocol: implement protocols/<name> (protocol.Adapter and/or
// protocol.HTTPAdapter with a validated manifest) and append one line to
// Adapters. Candidate manifests for the remaining upstream protocols are
// provided by registry.New.
package all

import (
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/apel"
	"trackcore/protocols/aplicom"
	"trackcore/protocols/armoli"
	"trackcore/protocols/atrack"
	"trackcore/protocols/b2316"
	"trackcore/protocols/bce"
	"trackcore/protocols/carscop"
	"trackcore/protocols/dsf22"
	"trackcore/protocols/dualcam"
	"trackcore/protocols/envotech"
	"trackcore/protocols/flexapi"
	"trackcore/protocols/galileo"
	"trackcore/protocols/gl200"
	"trackcore/protocols/gps103"
	"trackcore/protocols/gt02"
	"trackcore/protocols/gt06"
	"trackcore/protocols/h02"
	"trackcore/protocols/hoopo"
	"trackcore/protocols/jido"
	"trackcore/protocols/jt600"
	"trackcore/protocols/jt808"
	"trackcore/protocols/manpower"
	"trackcore/protocols/meitrack"
	"trackcore/protocols/navis"
	"trackcore/protocols/naviset"
	"trackcore/protocols/osmand"
	"trackcore/protocols/progress"
	"trackcore/protocols/pt502"
	"trackcore/protocols/ruptela"
	"trackcore/protocols/skypatrol"
	"trackcore/protocols/startek"
	"trackcore/protocols/stb"
	"trackcore/protocols/suntech"
	"trackcore/protocols/techtocruz"
	"trackcore/protocols/teltonika"
	"trackcore/protocols/teratrack"
	"trackcore/protocols/tk103"
	"trackcore/protocols/topflytech"
	"trackcore/protocols/tr20"
	"trackcore/protocols/v680"
	"trackcore/protocols/wialon"
	"trackcore/protocols/xexun2"
)

// Adapters returns fresh instances of all implemented adapters
// (planning package PR-001..PR-040, plus naviset which upstream ships as a
// separate protocol alongside navis, and the additional startek adapter).
func Adapters() []any {
	return []any{
		gt06.New(),       // PR-001
		teltonika.New(),  // PR-002
		osmand.New(),     // PR-003
		gps103.New(),     // PR-004
		tk103.New(),      // PR-005
		h02.New(),        // PR-006
		gl200.New(),      // PR-007 (queclink)
		jt808.New(),      // PR-008
		wialon.New(),     // PR-009
		ruptela.New(),    // PR-010
		meitrack.New(),   // PR-011
		suntech.New(),    // PR-012
		topflytech.New(), // PR-013
		galileo.New(),    // PR-014
		navis.New(),      // PR-015
		naviset.New(),    // PR-015 (separate upstream protocol)
		atrack.New(),     // PR-016
		aplicom.New(),    // PR-017
		bce.New(),        // PR-018
		progress.New(),   // PR-019
		jt600.New(),      // PR-020
		v680.New(),       // PR-021
		pt502.New(),      // PR-022
		tr20.New(),       // PR-023
		skypatrol.New(),  // PR-024
		gt02.New(),       // PR-025
		carscop.New(),    // PR-026
		apel.New(),       // PR-027
		manpower.New(),   // PR-028
		stb.New(),        // PR-029
		b2316.New(),      // PR-030
		hoopo.New(),      // PR-031
		dualcam.New(),    // PR-032
		xexun2.New(),     // PR-033
		techtocruz.New(), // PR-034
		flexapi.New(),    // PR-035
		dsf22.New(),      // PR-036
		jido.New(),       // PR-037
		armoli.New(),     // PR-038
		teratrack.New(),  // PR-039
		envotech.New(),   // PR-040
		startek.New(),    // PR-041 (iStartek; additional)
	}
}

// Register adds all implemented adapters to r.
func Register(r *registry.Registry) error {
	for _, a := range Adapters() {
		if err := r.Register(a); err != nil {
			return err
		}
	}
	return nil
}

// NewRegistry returns the upstream candidate catalogue with every
// implemented adapter registered.
func NewRegistry() (*registry.Registry, error) {
	r := registry.New()
	if err := Register(r); err != nil {
		return nil, err
	}
	return r, nil
}
