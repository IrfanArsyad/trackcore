// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808Protocol@45ae7321
//
// Package jt808 implements the JT/T 808 (China road transport terminal)
// binary protocol and its vendor variants (PR-008). It is a port of
// upstream Traccar v6.17.0 (commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562,
// Apache-2.0): org.traccar.protocol.Jt808Protocol, Jt808FrameDecoder,
// Jt808FrameEncoder, Jt808ProtocolDecoder (plus the static
// Jt600ProtocolDecoder.decodeBinaryLocation it reuses for 0x5501/0x5502) and
// Jt808ProtocolEncoder.
//
// Framing: frames are delimited by 0x7e (standard, 0x7d escaping) or 0xe7
// (alternative, 0xe6/0x3e escaping); "(...)" text frames are passed through.
// Frame returns the length of the raw (escaped) wire frame; Decode unescapes
// it exactly like Jt808FrameDecoder before decoding. Every response and
// encoded command is escaped like Jt808FrameEncoder.
//
// Identity: every binary message carries the terminal ID (BCD phone number
// or packed IMEI); Decode reports it in Result.Identify on every message
// (leading zeros stripped, upstream's first lookup candidate). The ID is an
// identifier, not an authenticator; the 0x0102 authentication code is not
// verified (upstream accepts any). Text "(...)" frames need a prior binary
// message on the connection.
//
// ACK semantics: every response upstream writes (0x8001 general response,
// 0x8100 registration response with the terminal ID as auth code, 0x4401
// short response, 0x8109 time sync, BASE,2 text echo, 0x8900 attachment
// request) is returned in Result.Responses with AckAfterCommit.
//
// Configuration (protocols.jt808.options): "timezone" (decoder.timezone;
// default GMT+8 like upstream), "alternative" (jt808.alternative: engine
// commands via 0xA006 oil control), "webUrl" plus "jimiPhotoPort" (upstream
// web.url and jimiphoto.port: request ADAS/DMS attachments), "webUrl" plus
// "jt1078Port" (upstream web.url and jt1078.port: videoStart), "mcc"/"mnc"
// (upstream geolocation.mcc/mnc for 0x5501 cells).
package jt808

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "jt808"

// MaxFrame mirrors upstream Jt808FrameDecoder's BaseFrameDecoder bound
// (BaseProtocol.MAX_FRAME_LENGTH_LARGE, 32 KiB).
const MaxFrame = 32 * 1024

// commands lists Jt808Protocol.setSupportedDataCommands in upstream order.
var commands = []string{
	protocol.CommandCustom,
	protocol.CommandConfiguration,
	protocol.CommandRebootDevice,
	protocol.CommandPositionPeriodic,
	protocol.CommandPositionSingle,
	protocol.CommandPositionStop,
	protocol.CommandAlarmArm,
	protocol.CommandAlarmDisarm,
	protocol.CommandAlarmDismiss,
	protocol.CommandEngineStop,
	protocol.CommandEngineResume,
	protocol.CommandSetConnection,
	protocol.CommandPowerOff,
	protocol.CommandFactoryReset,
	protocol.CommandMessage,
	protocol.CommandVoiceMessage,
	protocol.CommandRequestPhoto,
	protocol.CommandSetSpeedLimit,
	protocol.CommandOutputControl,
	protocol.CommandVideoStart,
	protocol.CommandVideoStop,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "JT808",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5015,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Jt808ProtocolDecoder@v6.17.0",
		Auth:        "terminal-id-in-every-message",
		RetrySafe:   false,
		Notes: "All 137 upstream (119 decoder, 3 frame-decoder, 1 frame-encoder, 14 encoder) Jt808ProtocolDecoderTest/Jt808FrameDecoderTest/Jt808FrameEncoderTest/" +
			"Jt808ProtocolEncoderTest vectors pass. Decoder-test vectors are post-frame-decoder bytes, so they " +
			"are fed as wire bytes (Jt808FrameEncoder escaping applied); frame-decoder vectors are compared after " +
			"unescaping (Frame returns the raw frame length, Decode unescapes); encoder vectors whose model/protocol-" +
			"version setup the fixture extractor cannot translate are covered by derived fixtures. Reviewed " +
			"differences: responses are written after commit (AckAfterCommit); identity is the leading-zero " +
			"stripped terminal ID only (upstream also tries the zero-padded form); complete frames longer than 32 KiB are rejected (upstream only bounds buffered partial data); a malformed body returns " +
			"ErrInvalidFrame without the general response upstream may already have sent before throwing; " +
			"web.url/jimiphoto.port/jt1078.port/geolocation.mcc/mnc are protocol options; the 0xA006 oil-control " +
			"timestamp uses UTC instead of the JVM default zone. Command retry is not safe (responses are not " +
			"correlated; engine commands could execute twice). No physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5015,
	}
}

// Adapter is the JT808 protocol adapter. It is stateless; per-connection
// state (delimiter and protocol version of the last message) lives in
// protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
