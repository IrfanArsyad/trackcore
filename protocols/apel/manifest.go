// Package apel implements the Apel binary protocol (PR-027).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ApelProtocol
// and ApelProtocolDecoder @45ae7321.
//
// Framing (TCP): LengthFieldBasedFrameDecoder(LITTLE_ENDIAN, 1024, 2, 2, 4,
// 0): type(2) length(2) payload(length) crc32(4). Identity: the
// MSG_TRACKER_ID_EXT login carries the device id (an identifier, not an
// authenticator); data messages require a prior login on the connection.
// Responses: MSG_ACK_ALARM for alarm-flagged messages,
// MSG_REQUEST_LAST_LOG_INDEX after current data and MSG_REQUEST_LOG_RECORDS
// archive requests (state lastIndex/newIndex is per connection), each with
// a CRC32 trailer.
package apel

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "apel"

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH.
const MaxFrame = 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Apel",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5041,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.ApelProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		Notes: "Upstream ApelProtocolDecoderTest has no active vectors (all are commented out); the commented upstream " +
			"frames are ported as derived fixtures (login, T104 state, last log index, archive records) and pass. " +
			"Responses (alarm ack, log index and archive requests) are AckAfterCommit; the CRC32 trailer is not " +
			"verified, like upstream. Frames over 1024 bytes close the connection. No commands upstream. Device id " +
			"identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5041,
	}
}

// Adapter is the Apel adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
