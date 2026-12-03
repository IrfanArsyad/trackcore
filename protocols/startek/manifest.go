// Package startek implements the iStartek "&&" text protocol (PR-041).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.StartekProtocol,
// StartekFrameDecoder, StartekProtocolDecoder and StartekProtocolEncoder
// @45ae7321.
//
// Framing (TCP, StartekFrameDecoder): "&&<index><length>,<imei>,<type>,..."
// frames whose total length is the offset of the first ',' after the 3-byte
// "&&<index>" header plus 4 plus the decimal length field; the frame keeps
// its trailing CR LF. Identity: every message carries the IMEI (an
// identifier, not an authenticator). Responses: none (upstream sends no
// acknowledgement).
//
// Messages: type 000 is a position report, 710 a CAN/J1939 serial dump
// (T1/T2 records) and every other type a command result (outdated position
// with the type and content).
package startek

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "startek"

// MaxFrame bounds a declared frame length (upstream
// BaseProtocol.MAX_FRAME_LENGTH_LARGE; the upstream frame decoder itself has
// no bound).
const MaxFrame = 32 * 1024

var commands = []string{
	protocol.CommandCustom, protocol.CommandOutputControl,
	protocol.CommandEngineStop, protocol.CommandEngineResume,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Startek",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5222,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.StartekProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream StartekProtocolDecoderTest/StartekFrameDecoderTest/StartekProtocolEncoderTest vectors pass. " +
			"Reviewed differences: a declared frame length above 32 KiB or a non-numeric/non-positive length field is " +
			"rejected immediately (upstream keeps buffering or throws in the frame decoder); values upstream would fail to " +
			"parse drop the frame with a decode error. IMEI identifies the device (not strong authentication). No " +
			"physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5222,
	}
}

// Adapter is the Startek adapter. It is stateless.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
