// Package dsf22 implements the DSF22 binary protocol (PR-036).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Dsf22Protocol,
// Dsf22FrameDecoder and Dsf22ProtocolDecoder @45ae7321.
//
// Framing (TCP, Dsf22FrameDecoder): header(2) id(2) count(1) then count
// 16-byte records; at least 21 bytes are needed before the length is
// evaluated. UDP datagrams are decoded whole. Identity: the 16-bit device id
// in every message (an identifier, not an authenticator). Responses: 0x01
// after every message. No commands upstream.
package dsf22

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "dsf22"

// recordSize is 4 + 4 + 4 + 1 + 2 + 1.
const recordSize = 16

// MaxFrame is the largest possible frame (255 records).
const MaxFrame = 5 + 255*recordSize

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "DSF22",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5236,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Dsf22ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Dsf22ProtocolDecoderTest/Dsf22FrameDecoderTest vectors pass. Reviewed differences: partially " +
			"buffered frames are accepted up to the largest possible frame (4085 bytes; upstream BaseFrameDecoder rejects " +
			"more than 1024 buffered bytes); the 0x01 acknowledgement is AckAfterCommit. No commands upstream. Device id " +
			"identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5236,
	}
}

// Adapter is the DSF22 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
