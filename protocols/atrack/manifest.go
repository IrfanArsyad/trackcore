// Package atrack implements the ATrack AX/AK/AT family protocol (PR-016):
// binary "@P" position reports, "@R" photo transfers, the ASCII "@P,..."
// report format (with optional custom data forms), "$INFO"/"$OK"/"$ERROR"
// command replies and 0xFE02 keep-alives, over TCP and UDP.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AtrackProtocol,
// AtrackFrameDecoder, AtrackProtocolDecoder and AtrackProtocolEncoder
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562. Material modifications are
// listed in the manifest notes and PARITY.md.
//
// Identity: binary and ASCII reports carry the 64-bit unit id (binary) or
// the IMEI/unit id header field (ASCII) in every message (Result.Identify);
// "$INFO" carries the unit id; "$OK"/"$ERROR" replies need a prior report on
// the same connection. The id is an identifier, not an authenticator.
//
// Options (protocols.atrack.options, upstream "atrack.*"): "longDate",
// "decimalFuel", "custom", "frameMask", "form" (implies custom), "alarmMap"
// ("type=alarm,..."), "mediaBufferSize" (photo reassembly bound, default
// 4 MiB; upstream media.bufferSize).
package atrack

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "atrack"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE used by
// AtrackFrameDecoder.
const MaxFrame = 32 * 1024

// DefaultMediaBufferSize bounds photo reassembly per session.
const DefaultMediaBufferSize = 4 << 20

// Adapter is the ATrack protocol adapter; per-connection state lives in
// protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Atrack",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5044,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.AtrackProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All 39 upstream AtrackProtocolDecoderTest (32) / AtrackFrameDecoderTest (7) vectors pass (7 decoder " +
			"vectors are not single TCP frames upstream and skip only the Frame parity check). " +
			"Reviewed differences: report ACKs (0xFE02+id+index) are returned with AckAfterCommit instead of " +
			"being written before decoding; when a record fails to decode after the ACK (upstream exception " +
			"after sendResponse) the ACK is still returned and the records are dropped, like upstream; " +
			"0xFE02 keep-alives are echoed only once the connection is identified (gateway writes no " +
			"responses on unbound sessions); a leading CRLF is skipped instead of stalling the TCP framer; " +
			"completed @R photos are returned as Result.Media bounded by option mediaBufferSize (default " +
			"4 MiB) and the image attribute is the media name <id>.jpg. Custom command: data + CRLF " +
			"(no SMS text encoder upstream). No physical-device verification recorded.",
		UpstreamCommands: []string{protocol.CommandCustom},
		UpstreamPort:     5044,
	}
}
