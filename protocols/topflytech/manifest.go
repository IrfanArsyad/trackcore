// Package topflytech implements the legacy Topflytech text protocol
// (PR-013): "(" IMEI ... yymmdd hhmmss A|V lat lon speed course ")".
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TopflytechProtocol
// and TopflytechProtocolDecoder@45ae7321. Upstream TopflytechProtocolDecoder
// extends BaseProtocolDecoder directly and reuses only the shared helpers
// (CharacterDelimiterFrameDecoder, PatternBuilder/Parser, DateBuilder,
// coordinate parsing), which are ported privately here. The newer Topflytech
// binary devices are served upstream by the separate t800x protocol, which
// is out of scope for this adapter.
//
// Identity: every message carries the IMEI (identifier, not an
// authenticator; docs/05). Upstream sends no responses and has no encoder.
package topflytech

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "topflytech"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH (1024) used by the
// CharacterDelimiterFrameDecoder, plus the ')' delimiter.
const MaxFrame = maxPayload + 1

// maxPayload is the frame length limit excluding the delimiter.
const maxPayload = 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Topflytech",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5047,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.TopflytechProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "The single upstream TopflytechProtocolDecoderTest vector passes (fed without its ')' delimiter, like " +
			"upstream, so only the Frame parity check is disabled for it). IMEI in every message identifies the " +
			"device (not strong authentication). No commands and no responses upstream. Reviewed differences: " +
			"data beyond 1024 bytes without ')' is ErrFrameTooLarge (gateway closes the connection) instead of " +
			"Netty's discard-until-delimiter; coordinates outside the valid range reject the frame (upstream " +
			"IllegalArgumentException). No physical-device verification recorded.",
		UpstreamPort: 5047,
	}
}

// Adapter is the Topflytech adapter (stateless).
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
