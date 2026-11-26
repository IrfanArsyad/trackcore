package protocol

import "time"

// Sample is one synthetic device state used by traffic builders (simulator,
// load tests, fixture generation). Units are SI like Position.
type Sample struct {
	Time       time.Time
	Latitude   float64
	Longitude  float64
	Altitude   float64 // metres
	Speed      float64 // m/s
	Course     float64 // degrees
	Satellites int
	Valid      bool
	Ignition   bool
	// Alarm is a protocol.Alarm* value ("" = none).
	Alarm    string
	Battery  float64 // volts (0 = unknown)
	Power    float64 // external power volts (0 = unknown)
	Odometer float64 // metres
	Fuel     float64 // percent (0 = unknown)
	// Temperature in Celsius (NaN/0 = unknown).
	Temperature float64
	// Cell is the serving cell (MCC 0 = none).
	MCC, MNC int
	LAC      int64
	CellID   int64
}

// SimMessage is a synthesized device message: one or more frames written
// together (TCP) or one datagram (UDP), and the number of server responses
// a conforming server sends back for it (0 when the protocol does not ACK).
type SimMessage struct {
	Data []byte
	Acks int
}

// SimBuilder is implemented by stream protocol packages that can synthesize
// device traffic (TC-27). Frames must decode with the package's Adapter to
// the given values (verified by each package's tests).
type SimBuilder interface {
	Manifest() Manifest
	// SimLogin returns the identification message, or a zero SimMessage when
	// the protocol identifies in every message for the given transport.
	SimLogin(t Transport, uniqueID string, seq int) (SimMessage, error)
	// SimHeartbeat returns a keep-alive, or a zero SimMessage when none exists.
	SimHeartbeat(t Transport, uniqueID string, seq int) (SimMessage, error)
	// SimPositions encodes samples (len >= 1; protocols without batching
	// return concatenated frames) for the transport.
	SimPositions(t Transport, uniqueID string, seq int, samples []Sample) (SimMessage, error)
	// SimSplitResponse frames the server-to-device byte stream (ACKs,
	// commands): it returns the length of the first complete response,
	// ErrNeedMore, or ErrInvalidFrame.
	SimSplitResponse(t Transport, buf []byte) (int, error)
}

// SimHTTPBuilder is implemented by HTTP protocol packages.
type SimHTTPBuilder interface {
	Manifest() Manifest
	// SimRequest returns the request a device sends for one sample.
	SimRequest(uniqueID string, s Sample) (method, target, contentType string, body []byte, err error)
}
