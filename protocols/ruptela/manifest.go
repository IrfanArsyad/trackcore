// Package ruptela implements the Ruptela FM-Eco/FM-Pro/FM-Tco/Trace binary
// protocol (PR-010).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.RuptelaProtocol
// (LengthFieldBasedFrameDecoder(1024, 0, 2, 2, 0)), RuptelaProtocolDecoder and
// RuptelaProtocolEncoder @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
//
// Material modifications (reviewed, see PARITY.md): responses are written
// after commit (AckAfterCommit); file (photo) transfers are bounded by
// option mediaMaxBytes and completed files are returned as Result.Media;
// command replies are additionally emitted as Result.CommandResults; the
// trailing CRC-16/KERMIT is verified only with option verifyCrc=true
// (upstream never verifies); commands with missing required attributes are
// rejected instead of encoding "null".
//
// Identity: every packet carries the IMEI (Result.Identify on every frame).
// It is an identifier, not an authenticator.
package ruptela

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "ruptela"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH (1024), the bound of the
// LengthFieldBasedFrameDecoder in RuptelaProtocol.
const MaxFrame = 1024

// DefaultMediaMax bounds a file transfer (upstream media.bufferSize).
const DefaultMediaMax = 8 << 20

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	cmds := []string{
		protocol.CommandCustom, protocol.CommandEngineStop, protocol.CommandEngineResume,
		protocol.CommandRequestPhoto, protocol.CommandConfiguration, protocol.CommandGetVersion,
		protocol.CommandFirmwareUpdate, protocol.CommandOutputControl, protocol.CommandSetConnection,
		protocol.CommandSetOdometer,
	}
	return protocol.Manifest{
		ID:          ID,
		Name:        "Ruptela",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5046,
		MaxFrame:    MaxFrame,
		Commands:    cmds,
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.RuptelaProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		RetrySafe:   false,
		Notes: "All 18 upstream RuptelaProtocolDecoderTest/RuptelaProtocolEncoderTest vectors pass (two decoder vectors " +
			"declare a shorter length than their bytes and skip only the Frame parity check). auth: IMEI in every packet " +
			"(not strong authentication). Reviewed differences: ACKs (records 0002640113bc, DTCs 00026d01c4a4, " +
			"identification/heartbeat and file-transfer replies) are written after commit; CRC-16/KERMIT verified only " +
			"with option verifyCrc=true (upstream never verifies); file transfers bounded by option mediaMaxBytes " +
			"(default 8 MiB) and emitted as Result.Media; command replies (types 2,3,4,7,17) also emitted as command " +
			"results; configuration/setConnection without data rejected instead of encoding \"null\". Commands are not " +
			"correlated (RetrySafe=false). No physical-device verification recorded.",
		UpstreamCommands: cmds,
		UpstreamPort:     5046,
	}
}

// Adapter is the Ruptela adapter. It is stateless; per-connection state
// (file transfer buffer) lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
