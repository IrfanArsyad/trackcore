package commands

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// Command lifecycle states (docs/04-HLD-LLD.md):
//
//	queued → (pending_approval) → authorized → dispatched → acknowledged | result | timeout
//	                                  │  ▲ retry (safe types)
//	any open state → expired | failed | cancelled
//
// authorized commands whose device is offline wait in the offline queue
// (queuedOffline=true) and are flushed when the device connects.
const (
	StateQueued          = "queued"
	StatePendingApproval = "pending_approval"
	StateAuthorized      = "authorized"
	StateDispatched      = "dispatched"
	StateAcknowledged    = "acknowledged"
	StateResult          = "result"
	StateTimeout         = "timeout"
	StateExpired         = "expired"
	StateFailed          = "failed"
	StateCancelled       = "cancelled"
)

// States lists all states.
var States = []string{StateQueued, StatePendingApproval, StateAuthorized, StateDispatched, StateAcknowledged,
	StateResult, StateTimeout, StateExpired, StateFailed, StateCancelled}

// Open reports states that may still be dispatched.
func Open(s string) bool {
	return s == StateQueued || s == StatePendingApproval || s == StateAuthorized
}

// Channels.
const (
	ChannelAuto = "auto"
	ChannelTCP  = "tcp"
	ChannelSMS  = "sms"
)

// Command is one command request and its delivery state.
type Command struct {
	ID             uuid.UUID      `json:"id"`
	LegacyID       int64          `json:"legacyId"`
	TenantID       uuid.UUID      `json:"-"`
	DeviceID       uuid.UUID      `json:"deviceId"`
	UserID         *uuid.UUID     `json:"userId"`
	ActorKey       string         `json:"-"`
	IdempotencyKey string         `json:"idempotencyKey"`
	RequestHash    string         `json:"-"`
	SavedCommandID *uuid.UUID     `json:"savedCommandId"`
	Type           string         `json:"type"`
	Attributes     map[string]any `json:"attributes"`
	Channel        string         `json:"channel"`
	DeliveredVia   *string        `json:"deliveredVia"`
	State          string         `json:"state"`
	Risky          bool           `json:"risky"`
	ApprovedBy     *uuid.UUID     `json:"approvedBy"`
	ApprovedAt     *time.Time     `json:"approvedAt"`
	QueuedOffline  bool           `json:"queuedOffline"`
	Attempts       int            `json:"attempts"`
	LeaseUntil     *time.Time     `json:"-"`
	NextAttemptAt  *time.Time     `json:"nextAttemptAt"`
	ExpiresAt      time.Time      `json:"expiresAt"`
	TimeoutAt      *time.Time     `json:"timeoutAt"`
	DispatchedAt   *time.Time     `json:"dispatchedAt"`
	CompletedAt    *time.Time     `json:"completedAt"`
	Result         *string        `json:"result"`
	Error          *string        `json:"error"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	Transitions    []Transition   `json:"transitions,omitempty"`
}

// Transition is one lifecycle history entry.
type Transition struct {
	ID         int64      `json:"id"`
	OccurredAt time.Time  `json:"occurredAt"`
	FromState  *string    `json:"fromState"`
	ToState    string     `json:"toState"`
	ActorType  string     `json:"actorType"`
	ActorID    *uuid.UUID `json:"actorId"`
	Detail     string     `json:"detail"`
}

// SavedCommand is a reusable command template (upstream tc_commands).
type SavedCommand struct {
	ID          uuid.UUID      `json:"id"`
	LegacyID    int64          `json:"legacyId"`
	TenantID    uuid.UUID      `json:"-"`
	Description string         `json:"description"`
	Type        string         `json:"type"`
	TextChannel bool           `json:"textChannel"`
	Attributes  map[string]any `json:"attributes"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// SendInput is the POST /commands/send body.
type SendInput struct {
	DeviceID       uuid.UUID      `json:"deviceId"`
	Type           string         `json:"type"`
	Attributes     map[string]any `json:"attributes"`
	SavedCommandID *uuid.UUID     `json:"savedCommandId"`
	Channel        string         `json:"channel"`
}

// Validate checks structural constraints (schema checks happen after the
// saved command is resolved).
func (in *SendInput) Validate() error {
	var v httpx.Validation
	v.Check(in.DeviceID != uuid.Nil, "deviceId", "required")
	v.Check(in.Type != "" || in.SavedCommandID != nil, "type", "type or savedCommandId required")
	switch in.Channel {
	case "", ChannelAuto, ChannelTCP, ChannelSMS:
	default:
		v.Add("channel", "must be auto, tcp or sms")
	}
	if in.Attributes != nil {
		b, _ := json.Marshal(in.Attributes)
		v.Check(len(b) <= 8<<10, "attributes", "too large")
	}
	return v.Err()
}

// ValidIdempotencyKey checks the Idempotency-Key header value.
func ValidIdempotencyKey(k string) bool {
	if k == "" || len(k) > 128 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

// Optional distinguishes "absent" from "null" in partial updates.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON marks the field present; JSON null yields Value == nil.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// Some returns a present Optional.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

// SavedInput is used to create/update saved commands.
type SavedInput struct {
	Description Optional[string]         `json:"description"`
	Type        Optional[string]         `json:"type"`
	TextChannel Optional[bool]           `json:"textChannel"`
	Attributes  Optional[map[string]any] `json:"attributes"`
}

func ostr(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

// Validate checks basic fields (schema validated on the merged entity).
func (in *SavedInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Description.Set {
		d := ostr(in.Description)
		v.Check(d != "" && utf8.RuneCountInString(d) <= 200 && !badText(d), "description", "required, at most 200 characters")
	}
	if create || in.Type.Set {
		v.Check(Known(ostr(in.Type)), "type", "unknown command type")
	}
	return v.Err()
}

// ListFilter filters command history.
type ListFilter struct {
	DeviceID *uuid.UUID
	State    string
	Page     httpx.Page
}
