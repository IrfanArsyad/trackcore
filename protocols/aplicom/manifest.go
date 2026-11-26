// Package aplicom implements the Aplicom D/E/F/H binary protocol (PR-017).
//
// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.protocol.AplicomProtocol, AplicomFrameDecoder and
// AplicomProtocolDecoder@45ae7321.
//
// Identity: every frame carries the unit id (version bit 7: full IMEI,
// otherwise a 24-bit unit id that is expanded to an IMEI through the
// TC65/TC65i bases and a Luhn check, exactly like upstream). The IMEI is an
// identifier, not an authenticator. Aplicom devices expect no response;
// AckPolicy is AckNone.
//
// Options (protocols.aplicom.options, upstream "aplicom.*"): "can"
// (Keys.PROTOCOL_CAN, decode the CAN block of event 119 messages; default
// false).
package aplicom

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "aplicom"

// MaxFrame is the largest frame the header can describe: 1+1+3+4 header,
// 2 length bytes, 3 selector bytes and a 65535-byte body. Upstream
// AplicomFrameDecoder sets no explicit bound.
const MaxFrame = 1 + 1 + 3 + 4 + 2 + 3 + 0xffff

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Aplicom",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5049,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.AplicomProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All 26 upstream AplicomProtocolDecoderTest and 2 AplicomFrameDecoderTest vectors pass " +
			"(three decoder vectors are not single frames - a CIF message, a truncated frame and three " +
			"concatenated frames - and skip only the Frame parity check). " +
			"Upstream declares no data commands; custom commands are sent as raw hex (BaseProtocol fallback). " +
			"No response is written (upstream sends none). Reviewed differences: leading alive digits are " +
			"skipped through Frame skips; truncated frames are rejected (upstream throws); frames are bounded " +
			"by the largest length the header can describe (65549 bytes) instead of upstream's 1024-byte " +
			"partial-buffer limit (BaseFrameDecoder default), so large frames split across TCP reads are " +
			"accepted. No physical-device verification recorded.",
		UpstreamPort: 5049,
	}
}

// Adapter is the stateless Aplicom adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
