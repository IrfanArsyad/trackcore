// Package teratrack implements the TeraTrack e-seal JSON protocol (PR-039).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TeraTrackProtocol
// and TeraTrackProtocolDecoder @45ae7321.
//
// Framing (TCP): JsonFrameDecoder. Identity: upstream looks the device up by
// MDeviceID or IMEI (getDeviceSession(..., deviceId, imei)); the TrackCore
// SDK identifies a connection by one unique id, so MDeviceID is used
// (falling back to IMEI when empty) unless option "uniqueId" is "imei".
// Responses: "{01}" when MessageAck is "1". No commands upstream.
package teratrack

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream TeraTrackProtocol).
const ID = "teratrack"

// MaxFrame bounds a JSON frame (upstream bounds incomplete frames at 1024
// bytes but accepts complete larger frames; reports with slave locks
// exceed 1024 bytes).
const MaxFrame = 64 * 1024

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "TeraTrack",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5239,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.TeraTrackProtocolDecoder@v6.17.0",
		Auth:        "imei-in-every-message",
		Notes: "All upstream TeraTrackProtocolDecoderTest vectors pass. Reviewed differences: one identity is offered " +
			"(MDeviceID, or IMEI with option uniqueId=imei / when MDeviceID is empty) where upstream tries both; " +
			"incomplete JSON frames are bounded at 64 KiB (upstream 1024 bytes buffered); the {01} acknowledgement is " +
			"AckAfterCommit. No commands upstream. The id identifies the device (not strong authentication). No " +
			"physical-device verification recorded.",
		UpstreamPort: 5239,
	}
}

// Adapter is the TeraTrack adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
