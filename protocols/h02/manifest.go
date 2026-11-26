// Package h02 implements the H02 ("*HQ,...#" text and "$" binary) protocol
// (PR-006).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.H02Protocol,
// H02FrameDecoder, H02ProtocolDecoder and H02ProtocolEncoder @45ae7321.
//
// Framing (TCP, H02FrameDecoder): bytes before a '*', '$' or 'X' marker are
// discarded; '*' frames end at '#' (CR/LF after it is dropped); '$' binary
// frames have the per-connection length chosen on the first '$' frame (45
// when exactly 45 bytes are buffered, else 32) unless option messageLength
// (h02.messageLength) fixes it; 'X' frames are 32 bytes. UDP datagrams are
// decoded whole. Identity: every message carries the device id (an
// identifier, not an authenticator).
//
// Responses: heartbeats (V0/HTBT) are echoed, V1 positions are answered with
// "*HQ,<id>,V4,V1,<yyyyMMddHHmmss>#", NBR with "*HQ,<id>,V4,NBR,<time>#",
// and with option ack (h02.ack) other positions with "*HQ,<id>,R12,<HHmmss>#".
//
// Options (protocols.h02.options): "messageLength", "ack", "alternative"
// (h02.alternative: D1 periodic command), "mcc"/"mnc".
package h02

import (
	"time"

	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "h02"

// MaxFrame is the upstream BaseFrameDecoder default bound (MAX_FRAME_LENGTH):
// more buffered bytes without a complete frame fail the stream.
const MaxFrame = 1024

var commands = []string{
	protocol.CommandAlarmArm, protocol.CommandAlarmDisarm, protocol.CommandEngineStop,
	protocol.CommandEngineResume, protocol.CommandPositionPeriodic,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "H02",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5013,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.H02ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream H02ProtocolDecoderTest/H02FrameDecoderTest/H02ProtocolEncoderTest vectors pass. Reviewed " +
			"differences: binary '$' decoder vectors skip only the Frame parity check (their frame length is " +
			"per-connection state verified by the frame decoder tests); encoder tests use the upstream fixed-time " +
			"constructor equivalent (NewWithEncoderTime); command and response times are UTC (upstream uses the JVM " +
			"default zone for commands); incomplete frames are bounded at 1024 bytes like upstream BaseFrameDecoder (complete frames are also limited to 1024 bytes); heartbeat echoes are " +
			"AckImmediate, position acknowledgements AckAfterCommit. Commands are not idempotent (RetrySafe=false). " +
			"Device id identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5013,
	}
}

// Adapter is the H02 adapter.
type Adapter struct {
	// encoderTime fixes the command time (upstream H02ProtocolEncoder(protocol, time)).
	encoderTime *time.Time
}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// NewWithEncoderTime returns an adapter whose commands carry the given time
// (upstream H02ProtocolEncoder(protocol, time) constructor).
func NewWithEncoderTime(t time.Time) *Adapter { return &Adapter{encoderTime: &t} }

var _ protocol.Adapter = (*Adapter)(nil)
