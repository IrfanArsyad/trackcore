// Package galileo implements the Galileosky binary protocol (PR-014).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.GalileoProtocol,
// GalileoFrameDecoder, GalileoProtocolDecoder and GalileoProtocolEncoder
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
//
// Material modifications (reviewed, see PARITY.md): ACKs are written after
// commit (AckAfterCommit) instead of before; photo reassembly is bounded by
// option mediaMaxBytes and completed photos are returned as Result.Media; a
// final photo part without a buffered photo yields no position (upstream NPE /
// empty file); encoded command text is limited to 255 bytes (upstream writes a
// truncated one-byte length); frames are bounded by MaxFrame before
// allocation.
//
// Identity: the IMEI tag 0x03 (main packets) or the IMEI field of Iridium
// SBD packets identifies the device (Result.Identify). It is an identifier,
// not an authenticator. Main packets without tag 0x03 and compressed packets
// require a previously identified session.
//
// Configuration (protocols.galileo.options): "compressed" or "extended"
// (upstream galileo.extended / decoder.setCompressed: Iridium data uses the
// compressed minimal data set; default false), "mediaMaxBytes" (photo
// reassembly bound, default 8 MiB; upstream media.bufferSize).
package galileo

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "galileo"

// MaxFrame bounds a frame: the largest main packet GalileoFrameDecoder can
// produce is 5 + 0x7fff bytes; upstream BaseFrameDecoder rejects buffered
// data beyond MAX_FRAME_LENGTH_LARGE (32 KiB) without a frame. Iridium
// packets declaring more than MaxFrame are rejected as too large.
const MaxFrame = 5 + 0x7fff

// DefaultMediaMax bounds a photo transfer (upstream media.bufferSize).
const DefaultMediaMax = 8 << 20

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Galileo",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5034,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom, protocol.CommandOutputControl},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.GalileoProtocolDecoder@v6.17.0",
		Auth:        "imei-in-message",
		RetrySafe:   false,
		Notes: "All 19 upstream GalileoProtocolDecoderTest/GalileoFrameDecoderTest/GalileoProtocolEncoderTest vectors pass. " +
			"auth: IMEI tag 0x03 (or Iridium IMEI) identifies the device; packets without it need a prior identification " +
			"on the connection (not strong authentication). Reviewed differences: ACKs (0x02/0x07 + echoed checksum) " +
			"are written after commit; the packet checksum is echoed, never verified (as upstream); photo reassembly " +
			"bounded by option mediaMaxBytes (default 8 MiB) and emitted as Result.Media; tag 0xE1 command replies also " +
			"emitted as command results; command text limited to 255 " +
			"bytes; Iridium packets larger than MaxFrame rejected. Commands are not correlated (RetrySafe=false). " +
			"The upstream compressed Iridium vector is commented out upstream and untested. No physical-device verification recorded.",
		UpstreamCommands: []string{protocol.CommandCustom, protocol.CommandOutputControl},
		UpstreamPort:     5034,
	}
}

// Adapter is the Galileo adapter. It is stateless; per-connection state
// (photo buffer) lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
