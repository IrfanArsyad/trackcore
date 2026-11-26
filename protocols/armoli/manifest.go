// Package armoli implements the Armoli "[M...]" text protocol (PR-038).
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ArmoliProtocol,
// ArmoliProtocolDecoder and ArmoliProtocolPoller @45ae7321.
//
// Framing (TCP): CharacterDelimiterFrameDecoder(1024, ";;", ";\r", ";"),
// delimiter stripped. Identity: "[M" position reports carry the IMEI (an
// identifier, not an authenticator); "[W" command results use the
// connection identity. Responses: "[TX,];;" to "[Q" and "[L" messages.
//
// Poller mapping: upstream ArmoliProtocolPoller (BaseProtocolPoller with
// interval 180000 and TimeUnit.SECONDS) writes "[TX,];;" as soon as the
// connection becomes active and then every 180000 s (50 h). The TrackCore
// protocol SDK has no connection-open hook or per-connection timer, so the
// adapter emits the poll request together with the response to the first
// frame decoded on a connection and again with the first frame after each
// further 180000 s of session time (AckImmediate). Exact connect-time
// parity needs a gateway connect hook; this is documented in PARITY.md.
package armoli

import (
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// ID is the protocol identifier.
const ID = "armoli"

// PollInterval is the effective upstream poll period (180000 seconds).
const PollInterval = 180000 * time.Second

// PollRequest is the upstream poll message.
const PollRequest = "[TX,];;"

var framer = groupc.Delimited{Delims: []string{";;", ";\r", ";"}, Strip: true, Max: 1024}

// MaxFrame is upstream BaseProtocol.MAX_FRAME_LENGTH plus the longest delimiter.
var MaxFrame = framer.MaxFrame()

// Manifest returns the adapter manifest.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "Armoli",
		Transports:  []protocol.Transport{protocol.TCP},
		DefaultPort: 5238,
		MaxFrame:    MaxFrame,
		Commands:    []string{},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.ArmoliProtocolDecoder@v6.17.0",
		Auth:        "imei-login",
		Notes: "All upstream ArmoliProtocolDecoderTest vectors pass (decoder vectors lack the stripped ';' delimiters and " +
			"skip only the Frame parity check; stream parity is verified with ';;' appended). Reviewed differences: the " +
			"ArmoliProtocolPoller request ([TX,];;, upstream sent on connect and every 180000 s) is emitted with the first " +
			"decoded frame of a connection and then at most every 180000 s, because the SDK has no connect hook or timer; " +
			"the upstream duplicate adc1 assignment (second ADC overwrites the first) is preserved. No commands upstream. " +
			"IMEI identifies the device (not strong authentication). No physical-device verification recorded.",
		UpstreamPort: 5238,
	}
}

// Adapter is the Armoli adapter.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)
