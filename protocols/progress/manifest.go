// Package progress implements the Progress tracker binary protocol (PR-019)
// over TCP: little-endian type/length framed messages carrying device
// identification, single points, alarms and archived log records.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ProgressProtocol
// and ProgressProtocolDecoder@45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
// Upstream has no protocol encoder; "custom" commands are sent as raw hex
// like upstream BaseProtocol.sendDataCommand on a binary pipeline.
//
// Identity: MSG_IDENT / MSG_IDENT_FULL carry the device identifier (the
// third length-prefixed string, Result.Identify); points, alarms and log
// records require a prior identification on the same connection. The
// identifier is not an authenticator.
//
// Per-connection state (archive indexes for MSG_LOG_SYNC requests) lives in
// protocol.Session.Values.
package progress

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "progress"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH used by the
// LengthFieldBasedFrameDecoder in ProgressProtocol.
const MaxFrame = 1024

// Adapter is the Progress protocol adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Progress",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5012,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.ProgressProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		RetrySafe:   false,
		Notes: "The single upstream ProgressProtocolDecoderTest vector (MSG_IDENT) passes; points, alarms, log " +
			"records, alarm ACK (0xC9) and MSG_LOG_SYNC archive requests are covered by synthetic fixtures built " +
			"from the upstream decoder source. Reviewed differences: alarm ACKs and archive requests are returned " +
			"with AckAfterCommit instead of being written during decoding; a record that fails mid-message keeps " +
			"the ACKs already produced and drops the records (upstream throws after writing them); points before " +
			"identification return ErrNotIdentified. Custom command = hex data (BaseProtocol binary pipeline " +
			"fallback); no SMS encoder. No physical-device verification recorded.",
		UpstreamPort: 5012,
	}
}
