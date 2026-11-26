// Package hoopo implements the Hoopo JSON protocol (PR-031).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.HoopoProtocol
// and HoopoProtocolDecoder @45ae7321.
//
// Framing (TCP): JsonFrameDecoder. Identity: deviceId in every message (an
// identifier, not an authenticator). No responses and no commands upstream.
package hoopo

import "trackcore/internal/protocol"

// ID is the protocol identifier.
const ID = "hoopo"

// MaxFrame bounds a JSON frame (see stb: upstream bounds incomplete frames
// at 1024 bytes but accepts complete larger frames).
const MaxFrame = 64 * 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Hoopo",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5231,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.HoopoProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream HoopoProtocolDecoderTest vectors pass. Incomplete JSON frames are bounded at 64 KiB " +
			"(upstream 1024 bytes buffered). No responses or commands upstream. deviceId identifies the device (not " +
			"strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5231,
	}
}

// Adapter is the Hoopo adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
