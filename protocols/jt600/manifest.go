// Package jt600 implements the JT600 / JT701 binary ("$") and text ("(...)")
// protocol (PR-020).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt600Protocol,
// Jt600FrameDecoder, Jt600ProtocolDecoder and Jt600ProtocolEncoder @45ae7321.
//
// Framing (TCP): "$" frames carry a 16-bit length at offset 7 (8 for the long
// format, byte 8 == 0) plus 10; "(" frames end at ")" and are unescaped
// ("=" 0x15/0x14/0x11/0x00 -> "(" ")" "," "="); any other first byte is an
// invalid stream (upstream throws ParseException). Identity: every message
// carries the device id (an identifier, not an authenticator). Responses:
// "(P35)" / "(P69,0,<index>)" for binary alarms requiring confirmation,
// "(S39)" for U01-U03, "(S20)" for U06 and "(P69,0,<index>)" for P45.
package jt600

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "jt600"

// MaxFrame is the largest "$" frame (16-bit length + 10); "(" frames are
// bounded by the same limit (upstream unbounded).
const MaxFrame = 0xffff + 10

var commands = []string{
	protocol.CommandEngineResume, protocol.CommandEngineStop, protocol.CommandSetTimezone, protocol.CommandRebootDevice,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "JT600",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5014,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Jt600ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Jt600ProtocolDecoderTest/Jt600FrameDecoderTest/Jt600ProtocolEncoderTest vectors pass. " +
			"Reviewed differences: the '(' frame unescaping of Jt600FrameDecoder happens in Decode (Frame only delimits), " +
			"so the frame decoder test compares unescaped frames in a dedicated test; WLNET peripheral decoder vectors " +
			"(already unescaped, containing raw ')' bytes) skip only the Frame parity check; responses are AckAfterCommit; " +
			"setTimezone uses the zone's standard offset (Java getRawOffset); partially buffered frames are accepted up to MaxFrame (upstream BaseFrameDecoder rejects more than 1024 buffered bytes without a frame). Commands are not idempotent " +
			"(RetrySafe=false). Device id identifies the device (not strong authentication). No physical-device " +
			"verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5014,
	}
}

// Adapter is the JT600 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
