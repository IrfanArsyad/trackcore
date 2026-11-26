// Package teltonika implements the Teltonika FMxxx/GH/TAT/FT protocol
// adapter (PR-002): TCP and connectionless UDP, codecs 7 (GH3000), 8, 8E,
// 16, 12 (serial/command responses, camera transfers) and 13.
//
// Ported from upstream Traccar v6.17.0 (commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0):
// org.traccar.protocol.TeltonikaFrameDecoder, TeltonikaProtocolDecoder,
// TeltonikaProtocolEncoder and TeltonikaProtocol.
//
// Identity: on TCP the device sends "<len><IMEI>" once (Result.Identify);
// on UDP every datagram carries the IMEI. The IMEI is an identifier, not an
// authenticator. Session options: "extended" (upstream
// teltonika.extended), "verifyCrc" (default false like upstream, which never verifies the AVL CRC; several upstream vectors carry invalid CRCs),
// "mcc"/"mnc" (upstream geolocation.mcc/mnc defaults for cell towers),
// "mediaMaxBytes" (camera transfer bound, default 8 MiB).
package teltonika

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "teltonika"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH_LARGE used by
// TeltonikaFrameDecoder.
const MaxFrame = 32 * 1024

// DefaultMediaMax bounds a camera transfer (upstream media.bufferSize is 32 MiB).
const DefaultMediaMax = 8 << 20

// Adapter implements protocol.Adapter and protocol.SimBuilder.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var (
	_ protocol.Adapter    = (*Adapter)(nil)
	_ protocol.SimBuilder = (*Adapter)(nil)
)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Teltonika",
		Transports:  []protocol.Transport{protocol.TCP, protocol.UDP},
		DefaultPort: 5027,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom, protocol.CommandEngineStop, protocol.CommandEngineResume},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.TeltonikaProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		RetrySafe:   false,
		Notes: "Command retry is not safe: codec 12 responses are not correlated to a request id, so a resend may execute twice (RetrySafe=false); no SMS text encoder upstream (custom SMS only). auth: tcp=imei-login (IMEI identification frame, ACK 0x01 written after the gateway identifies the device; " +
			"unknown devices are disconnected instead of upstream's 0x00 reply), udp=imei-in-every-message. " +
			"AVL ACK (record count) after commit; codec 12/13 responses also emitted as command results; " +
			"camera transfers (codec 12 type 0x0D) produce Result.Media bounded by mediaMaxBytes; " +
			"AVL CRC-16/IBM verified only with option verifyCrc=true (upstream never verifies). " +
			"Not ported: TeltonikaIridium (separate upstream protocol). Physical devices not verified.",
	}
}

// Frame implements protocol.Adapter (TeltonikaFrameDecoder).
func (a *Adapter) Frame(buf []byte, s *protocol.Session) (int, error) { return frame(buf, s) }

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return a.decode(frame, s)
}

// Encode implements protocol.Adapter (TeltonikaProtocolEncoder).
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	return encode(cmd)
}
