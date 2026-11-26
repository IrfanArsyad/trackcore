// Package gl200 implements the Queclink GL200/GV/GL/GT family "@Track"
// protocol (PR-007 queclink), ASCII and binary variants over TCP and UDP.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gl200Protocol,
// Gl200FrameDecoder, Gl200ProtocolDecoder, Gl200TextProtocolDecoder,
// Gl200BinaryProtocolDecoder and Gl200ProtocolEncoder @45ae7321
// (commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562).
//
// Identity: every message carries the device IMEI (text field 2, binary
// header); it identifies the device but does not authenticate it (docs/05).
// Each decoded frame returns Result.Identify and stamps positions with the
// IMEI, so UDP peers and TCP connections need no separate login.
//
// ACK semantics: "+ACK:GTHBD" heartbeats are answered with
// "+SACK:GTHBD,<protocol version>,<count>$" (AckImmediate, nothing to
// persist). With option "ack" (upstream gl200.ack) every text message is
// answered with "+SACK:<count>$" after the positions are committed
// (AckAfterCommit; upstream writes before persistence).
//
// Configuration (protocols.gl200.options, upstream "gl200.*"):
// "ack" (send +SACK), "ignoreFixTime" (use the message send time as fix
// time), "devicePassword" (command password, default empty). The device
// model (Session.Model, upstream device model / model override) selects
// firmware variants; otherwise the model is derived from the protocol
// version prefix like upstream PROTOCOL_MODELS.
package gl200

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "gl200"

// MaxFrame bounds buffered data: binary frames declare at most 0xFFFF bytes
// (16-bit length); text frames end at '$'. Upstream Gl200FrameDecoder has no
// explicit bound.
const MaxFrame = 64 * 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	cmds := []string{protocol.CommandPositionSingle, protocol.CommandEngineStop, protocol.CommandEngineResume,
		protocol.CommandIdentification, protocol.CommandRebootDevice}
	return protocol.Manifest{
		ID:          ID,
		Name:        "Queclink GL200",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5004,
		MaxFrame:    MaxFrame,
		Commands:    cmds,
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Gl200ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All 219 upstream Gl200TextProtocolDecoderTest, Gl200BinaryProtocolDecoderTest and Gl200FrameDecoderTest " +
			"vectors pass (24 text vectors without '$' skip only the frame parity check; see protocols/gl200/PARITY.md). IMEI in every message identifies the device (not strong " +
			"authentication). Reviewed differences: decoder exceptions (malformed fields) return ErrInvalidFrame; " +
			"optional +SACK responses are written after commit; a zero binary length field is rejected instead of " +
			"stalling the pipeline; TCP text frames include their '$'/NUL delimiter, which Decode strips. Command " +
			"retry is not safe (AT+GT commands are not correlated). No physical-device verification recorded.",
		UpstreamCommands: cmds,
		UpstreamPort:     5004,
	}
}

// Adapter is the GL200 protocol adapter. It is stateless.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
