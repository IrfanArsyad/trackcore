package forwarding

import (
	"time"

	"github.com/google/uuid"
)

// Forwarder types.
const (
	TypeJSON = "json" // HTTP POST of a JSON document (upstream forward.type=json / event.forward.type=json)
	TypeURL  = "url"  // HTTP GET of a URL template with placeholders (upstream forward.type=url)
	TypeTCP  = "tcp"  // raw bytes over TCP (upstream server.forward)
	TypeUDP  = "udp"  // raw bytes over UDP (upstream server.forward)
)

// Data kinds a forwarder subscribes to.
const (
	DataPositions = "positions"
	DataEvents    = "events"
	DataRaw       = "raw"
)

// Authentication types.
const (
	AuthNone   = "none"
	AuthHeader = "header" // static header lines "Name: value" (upstream forward.header)
	AuthBasic  = "basic"
	AuthBearer = "bearer"
)

// Queue item kinds.
const (
	KindPosition = "position"
	KindEvent    = "event"
	KindRaw      = "raw"
)

// Delivery statuses.
const (
	StatusSuccess = "success"
	StatusFailure = "failure" // attempt failed, will be retried
	StatusDead    = "dead"    // attempts exhausted or permanent failure, item discarded
)

// Forwarder is the persisted forwarder configuration. Secrets are kept in
// AuthSecret / SigningSecret and are never serialised (json:"-").
type Forwarder struct {
	ID            uuid.UUID      `json:"id"`
	LegacyID      int64          `json:"legacyId"`
	TenantID      uuid.UUID      `json:"-"`
	Name          string         `json:"name"`
	Type          string         `json:"type"`
	Data          string         `json:"data"`
	URL           string         `json:"url"`
	Address       string         `json:"address"`
	Enabled       bool           `json:"enabled"`
	DeviceIDs     []uuid.UUID    `json:"deviceIds"`
	GroupIDs      []uuid.UUID    `json:"groupIds"`
	EventTypes    []string       `json:"eventTypes"`
	AuthType      string         `json:"authType"`
	AuthUsername  string         `json:"authUsername"`
	AuthSecret    string         `json:"-"`
	SigningSecret string         `json:"-"`
	TimeoutMs     int            `json:"timeoutMs"`
	MaxQueue      int            `json:"maxQueue"`
	QueueDepth    int            `json:"queueDepth"`
	Delivered     int64          `json:"deliveredCount"`
	Failed        int64          `json:"failedCount"`
	Dead          int64          `json:"deadCount"`
	Dropped       int64          `json:"droppedCount"`
	Skipped       int64          `json:"skippedCount"`
	LastSuccessAt *time.Time     `json:"lastSuccessAt"`
	LastError     *string        `json:"lastError"`
	LastErrorAt   *time.Time     `json:"lastErrorAt"`
	Attributes    map[string]any `json:"attributes"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// View is the API representation: secrets are reduced to "is set" flags.
type View struct {
	*Forwarder
	AuthSecretSet    bool `json:"authSecretSet"`
	SigningSecretSet bool `json:"signingSecretSet"`
}

// View masks secrets.
func (f *Forwarder) View() View {
	return View{Forwarder: f, AuthSecretSet: f.AuthSecret != "", SigningSecretSet: f.SigningSecret != ""}
}

// Delivery is one delivery-log row.
type Delivery struct {
	ID          int64      `json:"id"`
	ForwarderID uuid.UUID  `json:"forwarderId"`
	EventID     *uuid.UUID `json:"eventId,omitempty"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	Test        bool       `json:"test"`
	Attempt     int        `json:"attempt"`
	HTTPStatus  *int       `json:"httpStatus,omitempty"`
	LatencyMs   int        `json:"latencyMs"`
	Error       *string    `json:"error,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// TestResult is returned by POST /forwarders/{id}/test.
type TestResult struct {
	Success    bool   `json:"success"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	LatencyMs  int    `json:"latencyMs"`
	Error      string `json:"error,omitempty"`
}
