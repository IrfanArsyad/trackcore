// Package suntech implements the Suntech ST200/ST300/ST340/ST400/ST500/
// ST600/ST900/SA200 and "universal" (STT/ALT/UEX/BLE/RES) protocol (PR-012).
// It is a port of upstream Traccar v6.17.0 (commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0):
// org.traccar.protocol.SuntechFrameDecoder, SuntechProtocolDecoder,
// SuntechProtocolEncoder and SuntechProtocol.
//
// Identity: every message carries the device id (text field or binary BCD
// id); it is reported as Result.Identify on each message. The id is an
// identifier, not an authenticator.
//
// ACK semantics: upstream never answers Suntech messages, so results carry
// no responses (AckNone).
//
// Configuration (protocols.suntech.options, upstream suntech.* config keys
// and device attributes): "protocolType" (ST9xx layout, 0/1), "hbm"
// (hour-meter/battery/driver extension level 0/1/2), "includeAdc",
// "includeRpm", "includeTemp" (ST300/ST600 optional trailing fields).
package suntech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SuntechProtocol@45ae7321.

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "suntech"

// MaxFrame bounds a frame: the largest binary frame upstream can produce is
// 1+2+32767+1 bytes (signed 16-bit length); text frames are bounded to the
// same size (upstream SuntechFrameDecoder buffers without limit).
const MaxFrame = 1 + 2 + 32767 + 1

// Adapter is the Suntech protocol adapter. Per-connection decoder state
// (universal flag, last prefix, crash report reassembly) lives in
// protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	cmds := []string{
		protocol.CommandCustom,
		protocol.CommandOutputControl,
		protocol.CommandRebootDevice,
		protocol.CommandPositionSingle,
		protocol.CommandEngineStop,
		protocol.CommandEngineResume,
		protocol.CommandAlarmArm,
		protocol.CommandAlarmDisarm,
	}
	return protocol.Manifest{
		ID:          ID,
		Name:        "Suntech",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5011,
		MaxFrame:    MaxFrame,
		Commands:    cmds,
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.SuntechProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All active upstream SuntechProtocolDecoderTest/SuntechFrameDecoderTest/SuntechProtocolEncoderTest " +
			"vectors pass (80 decoder, 5 frame, 1 encoder). testDecodeCrash is @Disabled upstream (its 178-byte " +
			"vector cannot satisfy its own expectation) and is kept as a reviewed skip; crash-report reassembly is " +
			"covered by derived fixtures. Reviewed differences: Frame keeps the CR delimiter (stripped by Decode); a " +
			"CR at the start of the buffer is skipped (upstream emits an empty frame or stalls); negative binary " +
			"lengths close the stream; text frames are bounded by MaxFrame (upstream unbounded); crash report " +
			"reassembly is bounded to 64 KiB and reset on malformed data. No responses are sent (upstream sends " +
			"none). Command retry is not safe (no correlation; outputs may toggle twice). No SMS encoder upstream. " +
			"No physical-device verification recorded.",
		UpstreamCommands: []string{"alarmArm", "alarmDisarm", "engineResume", "engineStop", "outputControl", "positionSingle", "rebootDevice"},
		UpstreamPort:     5011,
	}
}
