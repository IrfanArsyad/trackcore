// Package jido implements the Jido "*...#" text protocol (PR-037).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.JidoProtocol
// and JidoProtocolDecoder @45ae7321.
//
// Framing (TCP): CharacterDelimiterFrameDecoder(1024, '#'), delimiter
// stripped. Identity: the IMEI in every message (an identifier, not an
// authenticator). No responses and no commands upstream.
package jido

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "jido"

var framer = groupc.Delimited{Delims: []string{"#"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Jido",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5237,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.JidoProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream JidoProtocolDecoderTest vectors pass (decoder vectors lack the stripped '#' delimiter and skip " +
			"only the Frame parity check; stream parity is verified with '#' appended). The checksum is matched as two hex " +
			"digits but not verified, like upstream. No responses or commands upstream. IMEI identifies the device (not " +
			"strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5237,
	}
}

// Adapter is the Jido adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
