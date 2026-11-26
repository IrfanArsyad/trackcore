// Package flexapi implements the InHand FlexAPI ("$" + JSON) line protocol
// (PR-035).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.FlexApiProtocol
// and FlexApiProtocolDecoder @45ae7321.
//
// Framing (TCP): LineBasedFrameDecoder(32 KiB), line break stripped; each
// line is "$" + JSON object + two trailing characters (checksum). Identity:
// the client id in the MQTT-style topic "v1/<clientId>/..." (an identifier,
// not an authenticator). No responses and no commands upstream.
package flexapi

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier (upstream FlexApiProtocol).
const ID = "flexapi"

var framer = groupc.Line(32 * 1024)

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE plus the line break.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "FlexApi",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5235,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.FlexApiProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream FlexApiProtocolDecoderTest vectors pass (decoder vectors lack the stripped line break and skip " +
			"only the Frame parity check; stream parity is verified with CRLF appended). The two trailing characters are " +
			"not verified, like upstream. No responses or commands upstream. The topic client id identifies the device " +
			"(not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5235,
	}
}

// Adapter is the FlexApi adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
