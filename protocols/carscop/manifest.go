// Package carscop implements the Carscop "*...^" text protocol (PR-026).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.CarscopProtocol
// and CarscopProtocolDecoder @45ae7321.
//
// Framing (TCP): CharacterDelimiterFrameDecoder(1024, '^'), delimiter
// stripped. Identity: "UB05" messages carry the IMEI (an identifier, not an
// authenticator); other messages use the connection identity. No responses
// and no commands upstream.
package carscop

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "carscop"

var framer = groupc.Delimited{Delims: []string{"^"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Carscop",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5040,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.CarscopProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		Notes: "All upstream CarscopProtocolDecoderTest vectors pass (decoder vectors lack the stripped '^' delimiter and " +
			"skip only the Frame parity check; stream parity is verified with '^' appended). No responses or commands " +
			"upstream. Frames over 1024 bytes close the connection. IMEI identifies the device (not strong " +
			"authentication). No physical-device verification recorded.",
		UpstreamPort: 5040,
	}
}

// Adapter is the Carscop adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
