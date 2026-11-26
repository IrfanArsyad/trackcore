// Package manpower implements the ManPower "simei:" text protocol (PR-028).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ManPowerProtocol
// and ManPowerProtocolDecoder @45ae7321.
//
// Framing (TCP): CharacterDelimiterFrameDecoder(1024, ';'), delimiter
// stripped. Identity: every message carries the IMEI (an identifier, not an
// authenticator). No responses and no commands upstream.
package manpower

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier (upstream ManPowerProtocol).
const ID = "manpower"

var framer = groupc.Delimited{Delims: []string{";"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "ManPower",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5042,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.ManPowerProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream ManPowerProtocolDecoderTest vectors pass (decoder vectors lack the stripped ';' delimiter and " +
			"skip only the Frame parity check; stream parity is verified with ';' appended). No responses or commands " +
			"upstream. Frames over 1024 bytes close the connection. IMEI identifies the device (not strong " +
			"authentication). No physical-device verification recorded.",
		UpstreamPort: 5042,
	}
}

// Adapter is the ManPower adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
