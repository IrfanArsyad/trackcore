// Package pt502 implements the PT502 / PT600 text protocol with binary photo
// chunks (PR-022).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Pt502Protocol,
// Pt502FrameDecoder, Pt502ProtocolDecoder and Pt502ProtocolEncoder @45ae7321.
//
// Framing (TCP, Pt502FrameDecoder): text lines end at the first '\r' (or
// '\n' when no '\r' is buffered) and may carry a 5-byte 0xBF header; photo
// chunks are 0xBF-headed binary frames whose little-endian length at offset
// 3 covers the header, a "$PHD" payload and a 2-byte line break. Frame only
// delimits; the header/trailer strip is done in Decode. Identity: every
// position carries the device id (an identifier, not an authenticator).
//
// Photos: "$PHO<size>" announces a JPEG; the server requests fragments with
// "#PHD<offset>,<size>\r\n" (at most 960 bytes) until the buffer is full and
// then emits an outdated position with the image (Result.Media).
package pt502

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "pt502"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE.
const MaxFrame = 32 * 1024

var commands = []string{
	protocol.CommandCustom, protocol.CommandSetTimezone, protocol.CommandAlarmSpeed,
	protocol.CommandOutputControl, protocol.CommandRequestPhoto,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "PT502",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5017,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Pt502ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Pt502ProtocolDecoderTest/Pt502FrameDecoderTest/Pt502ProtocolEncoderTest vectors pass. " +
			"Reviewed differences: Frame only delimits (the 0xBF header and binary trailer strip of Pt502FrameDecoder is " +
			"done in Decode), so the frame decoder vectors are verified through Frame+payload in a dedicated test and the " +
			"decoder vectors (stripped frames) skip only the Frame parity check (stream parity is verified with the line " +
			"break or binary header restored); CR/LF left before a frame is skipped (upstream stalls on a leading CR); photo " +
			"fragment requests are AckImmediate; photo reassembly is bounded by option mediaBufferSize (default 4 MiB, " +
			"upstream media.bufferSize 32 MiB); setTimezone uses the zone's standard offset (Java getRawOffset). " +
			"Device id identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5017,
	}
}

// Adapter is the PT502 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
