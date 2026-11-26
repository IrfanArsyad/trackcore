// Package v680 implements the V680 "#"-separated text protocol (PR-021).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.V680Protocol
// and V680ProtocolDecoder @45ae7321.
//
// Framing: TCP frames end at "##" (CharacterDelimiterFrameDecoder(1024,
// "##"), delimiter stripped); UDP datagrams are decoded whole. Identity: a
// 16-character "#<imei>" login, or the IMEI field of a position (an
// identifier, not an authenticator); positions without IMEI use the
// connection identity. No responses, no commands upstream.
package v680

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "v680"

var framer = groupc.Delimited{Delims: []string{"##"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "V680",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5016,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.V680ProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		Notes: "All upstream V680ProtocolDecoderTest vectors pass (decoder vectors lack the stripped '##' delimiter and " +
			"skip only the Frame parity check; stream parity is verified with '##' appended). No commands or responses " +
			"upstream. Frames over 1024 bytes close the connection. IMEI identifies the device (not strong " +
			"authentication). No physical-device verification recorded.",
		UpstreamPort: 5016,
	}
}

// Adapter is the V680 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
