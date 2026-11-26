// Package gt02 implements the GT02 binary protocol (PR-025).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gt02Protocol
// and Gt02ProtocolDecoder @45ae7321.
//
// Framing (TCP): LengthFieldBasedFrameDecoder(1024, 2, 1, 2, 0): header
// 0x6868, one length byte, then length+2 bytes. Identity: the IMEI in every
// message (an identifier, not an authenticator). Responses: heartbeats (0x1A)
// are answered with 54 68 1A 0D 0A (AckImmediate). No commands upstream.
package gt02

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "gt02"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH.
const MaxFrame = 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "GT02",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5022,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Gt02ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Gt02ProtocolDecoderTest vectors pass. Heartbeat responses are AckImmediate. The length " +
			"field is trusted like upstream (no header validation). No commands upstream. IMEI identifies the device " +
			"(not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5022,
	}
}

// Adapter is the GT02 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
