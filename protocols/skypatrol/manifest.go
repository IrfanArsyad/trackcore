// Package skypatrol implements the Skypatrol binary UDP protocol (PR-024).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.SkypatrolProtocol
// and SkypatrolProtocolDecoder @45ae7321.
//
// Transport: UDP only (one datagram = one message, no frame decoder). The
// field mask comes from the message (when the mask length byte is 4) or the
// "mask" protocol option (skypatrol.mask). Identity: the 8- or 22-character
// device id field (an identifier, not an authenticator). No responses and no
// commands upstream.
package skypatrol

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "skypatrol"

// MaxFrame bounds a datagram (upstream UDP receive buffer 2048 bytes,
// BaseProtocol.MAX_FRAME_LENGTH_LARGE is not applied to UDP).
const MaxFrame = 2048

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Skypatrol",
		Transports:  []protocol.Transport{protocol.UDP},
		DefaultPort: 5021,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.SkypatrolProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream SkypatrolProtocolDecoderTest vectors pass. UDP only, no responses or commands upstream. " +
			"Truncated datagrams (upstream IndexOutOfBoundsException) are decode errors. Device id identifies the " +
			"device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5021,
	}
}

// Adapter is the Skypatrol adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
