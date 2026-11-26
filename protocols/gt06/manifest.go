// Package gt06 implements the Concox/Jimi GT06 family binary protocol
// (PR-001). It is a port of upstream Traccar v6.17.0 (commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0):
// org.traccar.protocol.Gt06FrameDecoder, Gt06ProtocolDecoder,
// Gt06ProtocolEncoder and Gt06Protocol.
//
// Identity: the IMEI in the login message (0x01) is an identifier, not an
// authenticator; any peer that knows an IMEI can impersonate the device
// (docs/05 "IMEI alone is identifier not strong authentication"). All other
// messages require a prior login on the same connection.
//
// ACK semantics: every response the upstream decoder writes is returned in
// Result.Responses with AckPolicy AckAfterCommit; the gateway writes login
// responses only after the device identified successfully and data
// responses only after the ingest commit, so a device retransmits when the
// server failed to persist (upstream ACKs before persistence).
//
// Configuration (protocols.gt06.options, upstream "gt06.*" / device
// attributes): "timezone" (decoder.timezone, IANA name or +HH:MM; default
// UTC unless the login extension carries a zone), "language" (encoder adds
// the language field), "alternative" (DYD/HFYD engine commands),
// "devicePassword" (default 123456), "checksum" ("true" verifies CRC16-X25
// on every frame; upstream never verifies, so the default is off),
// "mediaBufferSize" (photo reassembly bound, default 4 MiB; upstream
// media.bufferSize defaults to 32 MiB).
package gt06

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "gt06"

// MaxFrame mirrors upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE (32 KiB),
// the bound Gt06FrameDecoder applies to buffered data without a frame.
const MaxFrame = 32 * 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "GT06",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5023,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom, protocol.CommandEngineResume, protocol.CommandEngineStop},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Gt06ProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		RetrySafe:   false,
		Notes: "Command retry is not safe: GT06 0x80 commands carry a server flag but upstream does not correlate responses, so a resend may execute engine commands twice (RetrySafe=false); no SMS text encoder upstream (custom SMS only). IMEI login identifies the device (not strong authentication). All 198 upstream " +
			"Gt06ProtocolDecoderTest/Gt06FrameDecoderTest/Gt06ProtocolEncoderTest vectors pass (two decoder vectors " +
			"are not single frames upstream and skip only the Frame parity check). Reviewed differences: responses " +
			"are written after commit (AckAfterCommit) instead of before; noise before a 0x7878/0x7979 header is " +
			"skipped; the CRLF fallback is not applied to a partially buffered frame unless the buffer ends in CRLF " +
			"with < 6 declared bytes missing (fragmentation safety); photo reassembly is bounded by option " +
			"mediaBufferSize (default 4 MiB) and completed photos are returned as Result.Media; incomplete 0x41 " +
			"multimedia chunks yield an outdated position instead of a time-less one; CRC16-X25 verification is " +
			"opt-in (option checksum). No physical-device verification recorded.",
		IdleTimeout:      0,
		UpstreamCommands: []string{protocol.CommandCustom, protocol.CommandEngineResume, protocol.CommandEngineStop},
		UpstreamPort:     5023,
	}
}

// Adapter is the GT06 protocol adapter. It is stateless; per-connection
// state lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var (
	_ protocol.Adapter    = (*Adapter)(nil)
	_ protocol.SimBuilder = (*Adapter)(nil)
)
