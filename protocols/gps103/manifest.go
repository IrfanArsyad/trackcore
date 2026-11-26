// Package gps103 implements the GPS103 / TK103-2 / Coban text protocol
// (PR-004).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gps103Protocol,
// Gps103ProtocolDecoder and Gps103ProtocolEncoder @45ae7321.
//
// Framing: TCP frames end at "\r\n", "\n", ";" or "*" and keep the delimiter
// (CharacterDelimiterFrameDecoder(32 KiB, stripDelimiter=false)); UDP
// datagrams are decoded whole. Identity: every message carries "imei:<id>"
// (an identifier, not an authenticator). Responses: "LOAD" to the logon
// request, "ON" to heartbeats and "**,imei:<id>,E;" to the SOS alarm
// (upstream writes them before decoding; here logon/heartbeat responses are
// AckImmediate and the SOS acknowledgement AckAfterCommit).
//
// Options (protocols.gps103.options): "mcc"/"mnc" (geolocation defaults for
// LAC/CID cells), "mediaBufferSize" (photo reassembly bound, default 4 MiB).
package gps103

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "gps103"

// maxPayload is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE (frame length
// without the delimiter); MaxFrame adds the longest delimiter.
const (
	maxPayload = 32 * 1024
	MaxFrame   = maxPayload + 2
)

var commands = []string{
	protocol.CommandCustom, protocol.CommandPositionSingle, protocol.CommandPositionPeriodic,
	protocol.CommandPositionStop, protocol.CommandEngineStop, protocol.CommandEngineResume,
	protocol.CommandAlarmArm, protocol.CommandAlarmDisarm, protocol.CommandRequestPhoto,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "GPS103",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5001,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Gps103ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Gps103ProtocolDecoderTest/Gps103ProtocolEncoderTest vectors pass. Reviewed differences: " +
			"upstream decoder vectors without a trailing delimiter skip only the Frame parity check (stream parity is " +
			"verified with ';' appended); logon/heartbeat responses are AckImmediate and the SOS acknowledgement " +
			"AckAfterCommit (upstream writes before decoding); frames over 32 KiB close the connection; photo reassembly " +
			"is bounded by option mediaBufferSize (default 4 MiB) and completed photos are returned as Result.Media. " +
			"IMEI identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5001,
	}
}

// Adapter is the GPS103 adapter; per-connection state lives in the session.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
