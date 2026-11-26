// Package b2316 implements the B2316 smart-band JSON UDP protocol (PR-030).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.B2316Protocol
// and B2316ProtocolDecoder @45ae7321.
//
// Transport: UDP only; each datagram is one JSON object {"imei", "data":
// [records]}. Identity: imei (an identifier, not an authenticator). No
// responses and no commands upstream.
package b2316

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "b2316"

// MaxFrame bounds a datagram (upstream UDP receive buffer).
const MaxFrame = 2048

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "B2316",
		Transports:  []protocol.Transport{protocol.UDP},
		DefaultPort: 5230,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.B2316ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream B2316ProtocolDecoderTest vectors pass. UDP only, no responses or commands upstream. Malformed " +
			"JSON or fields (upstream JsonException/NumberFormatException) are decode errors. IMEI identifies the device " +
			"(not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5230,
	}
}

// Adapter is the B2316 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
