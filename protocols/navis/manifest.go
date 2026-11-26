// Package navis implements the Navis / NTCB (Navitel, Navtelecom
// "Signal" family) binary protocol with FLEX 1.0/2.0/3.0 extensions
// (PR-015).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisFrameDecoder,
// NavisProtocolDecoder, NavisProtocolEncoder and NavisProtocol@45ae7321.
//
// Identity: the NTCB handshake "*>S:<IMEI>" identifies the device
// (Result.Identify); it is an identifier, not an authenticator. Every
// other message requires a prior handshake on the same connection.
//
// Per-connection state (NTCB prefix and addresses, negotiated FLEX
// bitfield, the frame decoder's FLEX record size) lives in
// protocol.Session.Values; see state.
package navis

import "trackcore/internal/protocol"

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "navis"

// MaxFrame bounds a frame. Upstream NavisFrameDecoder has no bound; the
// largest well-formed frames are an NTCB message with a 65535-byte body
// (65551 bytes) and a FLEX "~A" array of 127 records of the largest FLEX
// 3.0 record (733 bytes): 93095 bytes. 96 KiB covers both.
const MaxFrame = 96 * 1024

// Adapter is the Navis protocol adapter. It is stateless; per-connection
// state lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Manifest implements protocol.Adapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Navis",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5019,
		MaxFrame:    MaxFrame,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.NavisProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		RetrySafe:   false,
		Notes: "NTCB handshake IMEI identifies the device (not strong authentication). All upstream " +
			"NavisProtocolDecoderTest (4 methods), NavisFrameDecoderTest and NavisProtocolEncoderTest vectors pass; " +
			"NavisFrameDecoderTest.testDecodeFlex30Data is @Disabled upstream (it fails upstream too: a fresh frame " +
			"decoder has no FLEX size) and is skipped; the frameDecoder.setFlexDataSize(73) call of testDecodeFlex10 " +
			"is applied as a session preset. Reviewed differences: FLEX frames are cut at their computed length " +
			"instead of upstream's whole buffered data; in FLEX mode an '@' byte starts an NTCB frame and any other " +
			"unknown FLEX type is an invalid frame (upstream stalls); negative signed FLEX record counts are invalid; " +
			"frames are bounded by MaxFrame (96 KiB); replies are written after commit (AckAfterCommit); custom " +
			"commands are not correlated (RetrySafe=false). No physical-device verification recorded.",
		UpstreamCommands: []string{protocol.CommandCustom},
		UpstreamPort:     5019,
	}
}
