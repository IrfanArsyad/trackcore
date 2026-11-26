// Package envotech implements the Envotech "$80..." text protocol (PR-040).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.EnvotechProtocol
// and EnvotechProtocolDecoder @45ae7321.
//
// Framing (TCP): CharacterDelimiterFrameDecoder(1024, '#'), delimiter
// stripped. Identity: the device id in every message (an identifier, not an
// authenticator). No responses and no commands upstream.
package envotech

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "envotech"

var framer = groupc.Delimited{Delims: []string{"#"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Envotech",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5240,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.EnvotechProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream EnvotechProtocolDecoderTest vectors pass (vectors without the stripped '#' delimiter skip only " +
			"the Frame parity check; stream parity is verified with '#' appended). The upstream attribute key \"out\" " +
			"(Position.PREFIX_OUT without index) is preserved. No responses or commands upstream. Device id identifies " +
			"the device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5240,
	}
}

// Adapter is the Envotech adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
