// Package techtocruz implements the TechtoCruz "$$A" text protocol (PR-034).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TechtoCruzProtocol,
// TechtoCruzFrameDecoder and TechtoCruzProtocolDecoder @45ae7321.
//
// Framing (TCP): "$$A<length>,..." where the frame is 3 + length bytes.
// Identity: the IMEI in every position (an identifier, not an
// authenticator). No responses and no commands upstream.
package techtocruz

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream TechtoCruzProtocol).
const ID = "techtocruz"

// MaxFrame is upstream BaseFrameDecoder's default bound (MAX_FRAME_LENGTH).
const MaxFrame = 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "TechtoCruz",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5234,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.TechtoCruzProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream TechtoCruzProtocolDecoderTest/TechtoCruzFrameDecoderTest vectors pass. A non-numeric or " +
			"negative length field (upstream NumberFormatException/IndexOutOfBounds in the frame decoder) closes the " +
			"connection; frames over 1024 bytes are rejected. No responses or commands upstream. IMEI identifies the " +
			"device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5234,
	}
}

// Adapter is the TechtoCruz adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
