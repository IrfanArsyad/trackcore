// Package dualcam implements the Teltonika DualCam camera transfer protocol
// (PR-032).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.DualcamProtocol,
// DualcamFrameDecoder and DualcamProtocolDecoder (BaseMediaProtocolDecoder)@45ae7321.
//
// Flow: the camera sends INIT (protocol id, 64-bit IMEI, settings); the
// server answers with a path request, a file request (%photof, %photor,
// %videof, %videor) or INIT. START announces the size (packet count below
// 8192, byte count otherwise), DATA packets are reassembled and the
// completed file is returned as Result.Media together with an outdated
// position carrying attribute image (jpg) or video (h265) = file name; the
// server then requests the next file (INIT_REQUEST 0x0009).
//
// Identity: the IMEI in INIT identifies the session (identifier, not an
// authenticator); every other message requires a prior INIT.
//
// Options (protocols.dualcam.options): "mediaBufferSize" bounds the
// reassembly buffer per session (default 4 MiB; upstream media.bufferSize
// defaults to 32 MiB).
package dualcam

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "dualcam"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE used by
// DualcamFrameDecoder.
const MaxFrame = 32 * 1024

// DefaultMediaBufferSize bounds file reassembly per session.
const DefaultMediaBufferSize = 4 << 20

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Dualcam",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5232,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.DualcamProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		RetrySafe:   false,
		Notes: "All 6 upstream DualcamProtocolDecoderTest and 2 DualcamFrameDecoderTest vectors pass. " +
			"Upstream declares no data commands; custom commands are sent as raw hex (BaseProtocol fallback). " +
			"Reviewed differences: responses are written after the gateway identified the device / committed " +
			"(AckAfterCommit) instead of immediately; completed files are returned as Result.Media (stored by the " +
			"media module, which may reject raw H.265 video outside its content-type whitelist) instead of being " +
			"written by MediaManager; reassembly is bounded by option mediaBufferSize (default 4 MiB, upstream " +
			"32 MiB) and an overflow drops the transfer; frames above 32 KiB are rejected even when received " +
			"in one read (upstream only bounds partially buffered data). No physical-device verification recorded.",
		UpstreamPort: 5232,
	}
}

// Adapter is the Dualcam adapter; per-connection transfer state lives in
// protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
