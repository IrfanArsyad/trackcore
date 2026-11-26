// Package stb implements the STB battery-cabinet JSON protocol (PR-029).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.StbProtocol
// and StbProtocolDecoder @45ae7321.
//
// Framing (TCP): JsonFrameDecoder (brace nesting). Identity: every message
// carries devId (an identifier, not an authenticator). Responses: every
// message is answered with {"msgType": type+1, "devId", "result": 1,
// "txnNo"}. No commands upstream.
package stb

import (
	"trackcore/internal/protocol"
)

// ID is the protocol identifier.
const ID = "stb"

// MaxFrame bounds a JSON frame. Upstream BaseFrameDecoder rejects more than
// 1024 buffered bytes without a complete frame but accepts larger frames
// that arrive complete; property reports exceed 1024 bytes, so 64 KiB is
// used for both.
const MaxFrame = 64 * 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "STB",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5229,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.StbProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream StbProtocolDecoderTest vectors pass. Reviewed differences: incomplete JSON frames are bounded " +
			"at 64 KiB (upstream 1024 bytes buffered, unbounded when a frame arrives complete); alarm (410) reports, " +
			"which carry no location upstream, are marked outdated instead of having no time; responses are " +
			"AckImmediate for login/other messages and AckAfterCommit for property/alarm reports. No commands upstream. " +
			"devId identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5229,
	}
}

// Adapter is the STB adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
