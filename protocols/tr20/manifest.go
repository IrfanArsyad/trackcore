// Package tr20 implements the TR20 "%%" text protocol (PR-023).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tr20Protocol
// and Tr20ProtocolDecoder @45ae7321.
//
// Framing: TCP lines (LineBasedFrameDecoder(1024), line break stripped); UDP
// datagrams are decoded whole. Identity: every message carries the device id
// (an identifier, not an authenticator). Responses: keep-alive pings
// "%%<id>,<n>" are answered with "&&<n>\r\n" (AckImmediate). No commands.
package tr20

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "tr20"

var framer = groupc.Line(1024)

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the line break.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "TR20",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5018,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Tr20ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Tr20ProtocolDecoderTest vectors pass (decoder vectors lack the stripped line break and skip " +
			"only the Frame parity check; stream parity is verified with CRLF appended). Keep-alive answers are " +
			"AckImmediate; lines over 1024 bytes close the connection. No commands upstream. Device id identifies the " +
			"device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5018,
	}
}

// Adapter is the TR20 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
