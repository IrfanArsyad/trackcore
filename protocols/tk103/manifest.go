// Package tk103 implements the TK103 / Coban "(" ... ")" text protocol
// (PR-005).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Tk103Protocol,
// Tk103FrameDecoder, Tk103ProtocolDecoder and Tk103ProtocolEncoder @45ae7321.
//
// Framing (TCP): a frame starts at "(" and ends at the first ")" preceded by
// an even number of "$" (free text may contain ")"); noise before "(" is
// discarded, and more than 1024 buffered bytes without a frame end are
// discarded up to the next "(" (Tk103FrameDecoder). UDP datagrams are decoded
// whole. Identity: every message carries the 12-digit device id or IMEI (an
// identifier, not an authenticator). Responses: "(<id>AP01HSO)" to BP00
// handshakes and "(<id>AP05)" to BP05 logins (AckImmediate).
//
// Options (protocols.tk103.options): "decodeLow" (tk103.decodeLow: report
// inactive input/output bits), "speed" (tk103.speed unit, default kmh),
// "alternative" (tk103.alternative: "[begin]sms2,...,[end]" command
// syntax), "devicePassword" (default 123456).
package tk103

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "tk103"

// MaxFrame bounds one frame. Upstream buffers at most 1024 bytes without a
// frame end; a frame that arrives complete may be longer (BMS payloads), so
// complete frames up to 32 KiB are accepted.
const MaxFrame = 32 * 1024

// discardThreshold is the Tk103FrameDecoder 1024-byte bound for data
// without a complete frame.
const discardThreshold = 1024

var commands = []string{
	protocol.CommandCustom, protocol.CommandGetDeviceStatus, protocol.CommandIdentification,
	protocol.CommandModeDeepSleep, protocol.CommandModePowerSaving, protocol.CommandAlarmSOS,
	protocol.CommandSetConnection, protocol.CommandSOSNumber, protocol.CommandPositionSingle,
	protocol.CommandPositionPeriodic, protocol.CommandPositionStop, protocol.CommandGetVersion,
	protocol.CommandPowerOff, protocol.CommandRebootDevice, protocol.CommandSetOdometer,
	protocol.CommandEngineStop, protocol.CommandEngineResume, protocol.CommandOutputControl,
}

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "TK103",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5002,
		MaxFrame:    MaxFrame,
		Commands:    append([]string(nil), commands...),
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.Tk103ProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream Tk103ProtocolDecoderTest/Tk103FrameDecoderTest/Tk103ProtocolEncoderTest vectors pass. " +
			"Reviewed differences: encoder tests constructed with forceAlternative=true run with option alternative=true " +
			"(equivalent upstream device/config attribute); handshake/login responses are AckImmediate; noise before '(' " +
			"is skipped as soon as it is seen (upstream drops it with the next frame); once more than 1024 bytes without a " +
			"frame end are buffered the data is discarded up to the next '(' and framing resumes immediately; command " +
			"device passwords come from the command attribute or option devicePassword (default 123456). Commands are " +
			"not idempotent (RetrySafe=false). Device id identifies the device (not strong authentication). No " +
			"physical-device verification recorded.",
		UpstreamCommands: append([]string(nil), commands...),
		UpstreamPort:     5002,
	}
}

// Adapter is the TK103 adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
