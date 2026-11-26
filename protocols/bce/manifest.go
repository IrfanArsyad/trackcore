// Package bce implements the BCE (FMS/Black Box) binary protocol (PR-018).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.BceProtocol,
// BceFrameDecoder, BceProtocolDecoder and BceProtocolEncoder@45ae7321.
//
// Identity: every frame starts with the 8-byte little-endian IMEI, so the
// device identifies itself in every message (identifier, not an
// authenticator; docs/05). The optional "#BCE#\r\n" handshake that opens a
// connection is consumed by Frame.
//
// ACK semantics: for every asynchronous stack block (type 0xA5) upstream
// writes the 13-byte confirmation IMEI(8) 0x0002 0x19 confirmKey sum8. The
// responses are returned in Result.Responses with AckPolicy AckAfterCommit,
// so the device retransmits a stack the server failed to persist (upstream
// confirms before persistence). Time-triggered blocks (0xA0) are not
// confirmed, as upstream.
package bce

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "bce"

// MaxFrame bounds one frame: IMEI(8) + one full 16-bit block length +
// length field + checksum, rounded up. Upstream BceFrameDecoder has no bound.
const MaxFrame = 8 + 2 + 0xffff + 1 + 12

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "BCE",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5080,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandOutputControl},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.BceProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All 18 upstream BceProtocolDecoderTest/BceFrameDecoderTest/BceProtocolEncoderTest vectors pass " +
			"(the 14 decoder vectors also pass the Frame parity check). IMEI in every frame identifies the device " +
			"(not strong authentication). Command retry is not safe: output control (0x41) is not correlated " +
			"upstream (RetrySafe=false). Reviewed differences: stack confirmations (0x19) are written after " +
			"commit (AckAfterCommit) instead of before; the 7-byte connection preamble is skipped only when it " +
			"is the \"#BCE#\\r\\n\" handshake (upstream skips the first 7 bytes unconditionally); frames are " +
			"bounded by MaxFrame (upstream unbounded); a malformed/truncated block rejects the whole frame " +
			"without confirmations (upstream throws after writing the confirmations of earlier blocks); NaN " +
			"coordinates are treated like out-of-range ones (position invalid). No physical-device verification recorded.",
		UpstreamCommands: []string{protocol.CommandOutputControl},
		UpstreamPort:     5080,
	}
}

// Adapter is the BCE adapter. It is stateless; per-connection state (the
// handshake flag) lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
