// Package meitrack implements the Meitrack (MVT/T/TC/P series) protocol
// (PR-011) over TCP and UDP: "$$<flag><len>,<imei>,<cmd>,...*CS\r\n" text
// reports, binary CCC/CCE buffered reports, D00 photo transfer, D82
// command results and AAC heartbeats.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.MeitrackProtocol,
// MeitrackFrameDecoder, MeitrackProtocolDecoder and MeitrackProtocolEncoder@45ae7321.
// Material modifications are listed in PARITY.md and the manifest notes.
//
// Identity: every message carries the IMEI (Result.Identify); it is an
// identifier, not an authenticator.
//
// Options (protocols.meitrack.options, upstream "meitrack.*"):
// "alternative" (upstream meitrack.alternative: B21 arm/disarm commands),
// "mediaBufferSize" (photo reassembly bound, default 4 MiB; upstream
// media.bufferSize defaults to 32 MiB). The device model (Session.Model)
// selects the ADC battery/power scaling like upstream getDeviceModel.
package meitrack

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "meitrack"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE used by
// MeitrackFrameDecoder.
const MaxFrame = 32 * 1024

// DefaultMediaBufferSize bounds photo reassembly per session.
const DefaultMediaBufferSize = 4 << 20

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	cmds := []string{protocol.CommandAlarmArm, protocol.CommandAlarmDisarm, protocol.CommandCustom,
		protocol.CommandEngineResume, protocol.CommandEngineStop, protocol.CommandPositionSingle,
		protocol.CommandRequestPhoto, protocol.CommandSendSMS}
	return protocol.Manifest{
		ID:          ID,
		Name:        "Meitrack",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5020,
		MaxFrame:    MaxFrame,
		Commands:    cmds,
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.MeitrackProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream MeitrackProtocolDecoderTest (51), MeitrackFrameDecoderTest (1) and " +
			"MeitrackProtocolEncoderTest (3) vectors pass. Reviewed differences: responses (AAC heartbeat reply, " +
			"CCC record ACK, D00/D03 photo packet requests) are returned for writing after commit (AckAfterCommit) and " +
			"only once the session is bound; AAC/D03 frames identify the session by their IMEI (upstream replies " +
			"without a device lookup); photos are reassembled into Result.Media bounded by option mediaBufferSize " +
			"(default 4 MiB, upstream 32 MiB) and the image attribute holds the media name; a declared frame length " +
			"above 32 KiB is rejected as soon as it is read (upstream waits until 32 KiB are buffered). Command retry " +
			"is not safe (no correlation). No physical-device verification recorded.",
		UpstreamCommands: cmds,
		UpstreamPort:     5020,
		RetrySafe:        false,
	}
}
