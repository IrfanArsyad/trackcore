// Package naviset implements the Naviset GT-10/GT-20 binary protocol.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisetFrameDecoder,
// NavisetProtocolDecoder and NavisetProtocol@45ae7321. Naviset is a
// separate upstream protocol (own port 5194), unrelated to Navis/NTCB.
//
// Identity: the header message (type 0b00) carries the 15-digit IMEI
// (Result.Identify); it is an identifier, not an authenticator. Data
// messages require a prior header on the same connection.
//
// ACK: upstream writes 0x01 + the frame's trailing two bytes (CRC) for every
// frame before decoding it; here the same reply is returned with
// AckAfterCommit (written after identification / ingest commit).
package naviset

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "naviset"

// MaxFrame is the largest frame the 12-bit length field can describe
// (2 + 4095 + 2).
const MaxFrame = 2 + 0xFFF + 2

// Adapter is the Naviset protocol adapter (stateless).
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Naviset",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5194,
		MaxFrame:    MaxFrame,
		// upstream declares no data commands; BaseProtocol always accepts
		// custom (hex data on this binary pipeline)
		Commands:  []string{protocol.CommandCustom},
		Status:    protocol.StatusImplemented,
		Upstream:  "org.traccar.protocol.NavisetProtocolDecoder@v6.17.0",
		Auth:      "imei-login",
		RetrySafe: false,
		Notes: "Header IMEI identifies the device (not strong authentication). All upstream " +
			"NavisetProtocolDecoderTest and NavisetFrameDecoderTest vectors pass. Reviewed differences: the " +
			"0x01+CRC reply is written after identification/commit (upstream writes it before decoding, also for " +
			"malformed frames and unidentified data); a malformed frame returns an error and no reply. The upstream " +
			"duplicate check of block bit 4 (second block presumably meant bit 5) is reproduced. Custom commands " +
			"are raw hex (BaseProtocol fallback). No physical-device verification recorded.",
		UpstreamPort: 5194,
	}
}
