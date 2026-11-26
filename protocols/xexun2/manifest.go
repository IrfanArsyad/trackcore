// Package xexun2 implements the Xexun (XEXUN2, 0xFAAF flag) binary protocol
// (PR-033).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Xexun2Protocol@45ae7321
// together with Xexun2FrameDecoder, Xexun2FrameEncoder, Xexun2ProtocolDecoder
// and Xexun2ProtocolEncoder. Material modifications: see PARITY.md (frames
// are delivered escaped and unescaped inside Decode; noise before a 0xFAAF
// flag is skipped; responses are written after commit; frame and command
// sizes are bounded).
//
// Identity: every frame carries the IMEI (8 bytes, hex dump truncated to 15
// digits); it is reported as Result.Identify on every frame. The IMEI is an
// identifier, not an authenticator.
package xexun2

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "xexun2"

// MaxFrame bounds a buffered frame (escaped wire bytes). Upstream uses an
// unbounded BaseFrameDecoder; the 10-bit payload length (max 1023 bytes)
// plus the 18-byte header and 2-byte trailer, escaped at most 1.5x, fits.
const MaxFrame = 4096

// maxContent bounds an encoded command text (10-bit payload length field).
const maxContent = 0x3ff

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	cmds := []string{protocol.CommandCustom, protocol.CommandPositionPeriodic, protocol.CommandPowerOff, protocol.CommandRebootDevice}
	return protocol.Manifest{
		ID:          ID,
		Name:        "Xexun2",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5233,
		MaxFrame:    MaxFrame,
		Commands:    cmds,
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Xexun2ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All upstream Xexun2ProtocolDecoderTest (7), Xexun2FrameDecoderTest (2), Xexun2FrameEncoderTest (1) and " +
			"Xexun2ProtocolEncoderTest (2) vectors pass. Reviewed differences: Frame returns the escaped wire frame and " +
			"Decode unescapes it (the FrameDecoderTest unescape vector is asserted by TestFrameDecoderUnescape instead " +
			"of a frame-mode fixture step); bytes before a 0xFAAF flag are skipped (upstream folds them into the next " +
			"frame); frames are bounded by MaxFrame (4096) and command text by the 10-bit length (1023 bytes); " +
			"responses are written after commit (AckAfterCommit) instead of before; command responses (type 0x07) are " +
			"ignored like upstream. Command retry is not safe (no correlation id). No SMS text encoder upstream. " +
			"No physical-device verification recorded.",
		UpstreamCommands: cmds,
		UpstreamPort:     5233,
	}
}
