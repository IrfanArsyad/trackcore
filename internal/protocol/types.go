// Package protocol is the TrackCore protocol SDK (contracts/protocol-sdk.md).
//
// An Adapter declares its ID, transports, default port, frame limits and
// supported commands. Frame(buffer, state) returns the consumed length,
// ErrNeedMore or ErrInvalidFrame; Decode(frame, state) returns normalized
// messages plus the ACK policy; Encode(command, state) returns bounded bytes.
// Decoders never access the business database and never log unbounded payloads.
package protocol

import (
	"errors"
	"net"
	"net/http"
	"time"
)

// Transport kinds.
type Transport string

const (
	TCP  Transport = "tcp"
	UDP  Transport = "udp"
	HTTP Transport = "http"
)

// Sentinel errors returned by Frame/Decode/Encode.
var (
	ErrNeedMore           = errors.New("protocol: need more data")
	ErrInvalidFrame       = errors.New("protocol: invalid frame")
	ErrFrameTooLarge      = errors.New("protocol: frame exceeds limit")
	ErrChecksum           = errors.New("protocol: checksum mismatch")
	ErrUnsupportedCommand = errors.New("protocol: unsupported command")
	ErrNotIdentified      = errors.New("protocol: device not identified")
)

// SkipError is returned by Adapter.Frame to discard N leading bytes (noise
// or resynchronisation) without decoding them; the gateway drops the bytes
// and calls Frame again. N must be > 0.
type SkipError struct{ N int }

func (e *SkipError) Error() string { return "protocol: skip " + itoa(e.N) + " bytes" }

// Is makes errors.Is(err, ErrInvalidFrame) false for skips (they are not fatal).
func (e *SkipError) Is(target error) bool { _, ok := target.(*SkipError); return ok }

// Skip returns a *SkipError for n bytes.
func Skip(n int) error { return &SkipError{N: n} }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Status of an adapter implementation (parity honesty).
const (
	StatusImplemented = "implemented" // decoder + fixtures from pinned upstream tests pass
	StatusPartial     = "partial"     // subset of message types; gaps documented in manifest Notes
	StatusCandidate   = "candidate"   // registered for inventory only; no decoder
)

// Manifest describes an adapter.
type Manifest struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Transports  []Transport `json:"transports"`
	DefaultPort int         `json:"defaultPort"`
	MaxFrame    int         `json:"maxFrame"`
	Commands    []string    `json:"commands"`
	Status      string      `json:"status"`
	// Upstream is the pinned reference class, e.g. "org.traccar.protocol.Gt06ProtocolDecoder@v6.17.0".
	Upstream string `json:"upstream"`
	// Auth describes identity/authentication capability, e.g. "imei-login", "imei-in-every-message", "none".
	Auth  string `json:"auth"`
	Notes string `json:"notes,omitempty"`
	// IdleTimeout overrides gateway idle timeout for this protocol (0 = default).
	IdleTimeout time.Duration `json:"idleTimeout,omitempty"`
	// UpstreamCommands lists the command types the pinned upstream protocol
	// declares (setSupportedDataCommands/setSupportedTextCommands). It is
	// informational for candidates; only Commands are encodable here.
	UpstreamCommands []string `json:"upstreamCommands,omitempty"`
	// UpstreamPort is the default port in upstream ProtocolConfig (0 = none).
	UpstreamPort int `json:"upstreamPort,omitempty"`
	// TextCommands lists command types with an SMS/text representation
	// (upstream setSupportedTextCommands + text encoder; adapter must
	// implement TextEncoder). "custom" is always text-encodable as its raw
	// data, like upstream BaseProtocol.sendTextCommand.
	TextCommands []string `json:"textCommands,omitempty"`
	// RetrySafe reports whether re-sending a command is safe for this
	// protocol (idempotent or correlated responses). Default false.
	RetrySafe bool `json:"retrySafe"`
}

// TextEncoder is implemented by adapters with an SMS/text command encoder
// (upstream *ProtocolSmsEncoder / StringProtocolEncoder).
type TextEncoder interface {
	EncodeText(cmd Command, s *Session) (string, error)
}

// HTTPCommandEncoder is implemented by HTTP adapters that deliver commands
// in the response to the device's next request (pull model). Encoded bytes
// are placed in Result.Reply by the gateway.
type HTTPCommandEncoder interface {
	EncodeHTTPCommand(cmd Command, s *Session) ([]byte, error)
}

// HasTransport reports whether the manifest declares transport t.
func (m Manifest) HasTransport(t Transport) bool {
	for _, x := range m.Transports {
		if x == t {
			return true
		}
	}
	return false
}

// Supports reports whether the adapter can encode command type t.
func (m Manifest) Supports(t string) bool {
	for _, c := range m.Commands {
		if c == t {
			return true
		}
	}
	return false
}

// Session is the per-connection (TCP) or per-peer (UDP) protocol state.
type Session struct {
	Protocol  string
	Transport Transport
	Remote    net.Addr
	// UniqueID is set once the device identified itself (login or per message).
	UniqueID string
	// Values holds adapter-private state (sequence numbers, codec versions...).
	Values map[string]any
	// Now is injectable for deterministic tests.
	Now func() time.Time
	// Model is the device model (device record, or a model override), used
	// like upstream BaseProtocolDecoder.getDeviceModel to select variants.
	Model string
	// Options are the protocol configuration options (config
	// protocols.<id>.options, upstream "<protocol>.<key>" config keys).
	Options map[string]string
}

// Option returns a protocol option or def when unset.
func (s *Session) Option(key, def string) string {
	if s != nil && s.Options != nil {
		if v, ok := s.Options[key]; ok {
			return v
		}
	}
	return def
}

// BoolOption returns a boolean protocol option ("true"/"1"/"yes").
func (s *Session) BoolOption(key string, def bool) bool {
	switch s.Option(key, "") {
	case "":
		return def
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

// Value returns adapter state stored in Values.
func (s *Session) Value(key string) (any, bool) {
	if s == nil || s.Values == nil {
		return nil, false
	}
	v, ok := s.Values[key]
	return v, ok
}

// SetValue stores adapter state, allocating Values lazily.
func (s *Session) SetValue(key string, v any) {
	if s.Values == nil {
		s.Values = map[string]any{}
	}
	s.Values[key] = v
}

// NewSession creates a session.
func NewSession(protocol string, t Transport, remote net.Addr) *Session {
	return &Session{Protocol: protocol, Transport: t, Remote: remote, Values: map[string]any{}, Now: time.Now}
}

// Time returns the session clock in UTC.
func (s *Session) Time() time.Time {
	if s.Now == nil {
		return time.Now().UTC()
	}
	return s.Now().UTC()
}

// AckPolicy says when protocol responses must be written.
type AckPolicy int

const (
	// AckAfterCommit: write Responses only after positions are durably
	// committed (default; device retransmits on missing ACK).
	AckAfterCommit AckPolicy = iota
	// AckImmediate: write Responses before persistence (login/heartbeat or
	// protocols with strict ACK deadlines; documented per adapter).
	AckImmediate
	// AckNone: no response expected.
	AckNone
)

// Network carries cell/Wi-Fi data for LBS geolocation (location module).
type Network struct {
	HomeMCC    int               `json:"homeMobileCountryCode,omitempty"`
	HomeMNC    int               `json:"homeMobileNetworkCode,omitempty"`
	RadioType  string            `json:"radioType,omitempty"`
	Carrier    string            `json:"carrier,omitempty"`
	ConsiderIP bool              `json:"considerIp,omitempty"`
	CellTowers []CellTower       `json:"cellTowers,omitempty"`
	WifiPoints []WifiAccessPoint `json:"wifiAccessPoints,omitempty"`
}

// CellTower is one serving/neighbour cell.
type CellTower struct {
	RadioType string `json:"radioType,omitempty"`
	MCC       int    `json:"mobileCountryCode"`
	MNC       int    `json:"mobileNetworkCode"`
	LAC       int64  `json:"locationAreaCode"`
	CellID    int64  `json:"cellId"`
	Signal    int    `json:"signalStrength,omitempty"`
}

// WifiAccessPoint is one observed AP.
type WifiAccessPoint struct {
	MAC     string `json:"macAddress"`
	Signal  int    `json:"signalStrength,omitempty"`
	Channel int    `json:"channel,omitempty"`
}

// Position is a decoded, normalized position. Units are SI: speed m/s,
// altitude metres, course degrees 0-360, accuracy metres, times UTC.
type Position struct {
	// UniqueID overrides the session identity (multi-device messages).
	UniqueID string `json:"uniqueId,omitempty"`
	// MessageKey is the protocol-specific message identity used for
	// deduplication (e.g. sequence number + timestamp). Empty = derived.
	MessageKey string         `json:"messageKey,omitempty"`
	DeviceTime time.Time      `json:"deviceTime"`
	FixTime    time.Time      `json:"fixTime"`
	Valid      bool           `json:"valid"`
	Latitude   float64        `json:"latitude"`
	Longitude  float64        `json:"longitude"`
	Altitude   float64        `json:"altitude"`
	Speed      float64        `json:"speed"`
	Course     float64        `json:"course"`
	Accuracy   float64        `json:"accuracy,omitempty"`
	Outdated   bool           `json:"outdated,omitempty"`
	Network    *Network       `json:"network,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// Set stores an attribute, allocating the map lazily.
func (p *Position) Set(key string, v any) {
	if p.Attributes == nil {
		p.Attributes = map[string]any{}
	}
	p.Attributes[key] = v
}

// CommandResult is a device response correlated to a dispatched command.
type CommandResult struct {
	UniqueID string `json:"uniqueId,omitempty"`
	// Correlation is a protocol-level id (sequence) when available.
	Correlation string    `json:"correlation,omitempty"`
	Result      string    `json:"result"`
	Time        time.Time `json:"time"`
}

// Media is a decoded binary attachment (photo, audio).
type Media struct {
	UniqueID    string    `json:"uniqueId,omitempty"`
	ContentType string    `json:"contentType"`
	Name        string    `json:"name"`
	Data        []byte    `json:"-"`
	Time        time.Time `json:"time"`
	// PositionIndex links to Result.Positions (-1 = none).
	PositionIndex int `json:"positionIndex"`
}

// Result is the outcome of decoding one frame.
type Result struct {
	// Identify carries the identifier learned from a login frame.
	Identify       string
	Positions      []Position
	CommandResults []CommandResult
	Media          []Media
	// Responses are protocol ACKs/replies, written per AckPolicy.
	Responses [][]byte
	AckPolicy AckPolicy
	// Close requests closing the connection after responses.
	Close bool
	// Reply is a server-to-device payload the gateway embeds in the
	// transport response (HTTP adapters: a queued command delivered in the
	// response body, upstream OsmAndProtocolDecoder readQueuedCommands).
	// Decoders leave it empty.
	Reply []byte
}

// Command is a device command to encode.
type Command struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Attributes map[string]any `json:"attributes,omitempty"`
	// TextChannel requests the SMS/text representation where supported.
	TextChannel bool `json:"textChannel,omitempty"`
}

// String returns a string attribute.
func (c Command) String(key string) string {
	if v, ok := c.Attributes[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// Adapter is a stream/datagram protocol adapter.
type Adapter interface {
	Manifest() Manifest
	// Frame inspects buf (which may hold partial or coalesced data) and returns
	// the length of the first complete frame, ErrNeedMore, ErrInvalidFrame or
	// ErrFrameTooLarge. Implementations must reject invalid lengths before
	// allocating. For UDP each datagram is passed whole.
	Frame(buf []byte, s *Session) (int, error)
	// Decode parses one frame.
	Decode(frame []byte, s *Session) (*Result, error)
	// Encode returns the bytes for a command or ErrUnsupportedCommand.
	Encode(cmd Command, s *Session) ([]byte, error)
}

// HTTPAdapter is implemented by protocols ingested over HTTP (e.g. OsmAnd).
type HTTPAdapter interface {
	Manifest() Manifest
	// DecodeHTTP parses a request body/query into a result. The returned
	// result's Identify (or Positions[i].UniqueID) names the device.
	DecodeHTTP(r *http.Request, s *Session) (*Result, error)
	// RespondHTTP writes the protocol response after processing (err != nil
	// means the batch was rejected).
	RespondHTTP(w http.ResponseWriter, res *Result, err error)
}
