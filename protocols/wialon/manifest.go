// Package wialon implements the Wialon IPS text protocol (PR-009) over TCP
// (line framed) and UDP (one message per datagram).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.WialonProtocol,
// WialonProtocolDecoder and WialonProtocolEncoder@45ae7321. Material
// modifications are listed in PARITY.md and the manifest notes.
//
// Identity: "#L#imei;password" (or "#L#2.0;imei;password;crc") identifies
// the session; the password is not verified (upstream ignores it too), so
// the IMEI is an identifier, not an authenticator. Wialon 2.0 UDP packets
// ("2.0;imei#D#...") and "imei#SD#..." carry the identifier in every
// message.
//
// Options (protocols.wialon.options, upstream "wialon.*"): "utf8" (upstream
// wialon.utf8 / Keys.PROTOCOL_UTF8): decode frames as UTF-8; default is
// ISO-8859-1 (byte transparent).
package wialon

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "wialon"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE, the
// LineBasedFrameDecoder line bound, plus the CRLF delimiter kept in frames.
const MaxFrame = 32*1024 + 2

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Wialon",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5039,
		MaxFrame:    MaxFrame,
		Commands: []string{protocol.CommandCustom, protocol.CommandRebootDevice, protocol.CommandSendUSSD,
			protocol.CommandIdentification, protocol.CommandOutputControl},
		Status:   protocol.StatusImplemented,
		Upstream: "org.traccar.protocol.WialonProtocolDecoder@v6.17.0",
		Auth:     "imei-login",
		Notes: "auth: tcp=imei-login (#L# identifies the session; the password is not verified, like upstream), " +
			"udp/2.0 and imei#SD# packets carry the IMEI in every message. All 27 upstream WialonProtocolDecoderTest " +
			"vectors pass (26 extracted, the cell-tower vector hand-converted to derived-network.json; the two " +
			"Cyrillic #B# vectors are fed as UTF-8 with option utf8 because the fixture text field is ISO-8859-1). " +
			"Reviewed differences: replies (#AL#1, #AP#, #AD#1, #AB#n, #AM#1) are written after commit " +
			"(AckAfterCommit) and only once the session is bound to a device; a line longer than 32 KiB closes the " +
			"connection (upstream LineBasedFrameDecoder discards it and continues); the default charset is " +
			"ISO-8859-1 (upstream JVM default charset). Command retry is not safe (no correlation). No physical-device " +
			"verification recorded.",
		UpstreamCommands: []string{protocol.CommandIdentification, protocol.CommandOutputControl,
			protocol.CommandRebootDevice, protocol.CommandSendUSSD},
		UpstreamPort: 5039,
		RetrySafe:    false,
	}
}
