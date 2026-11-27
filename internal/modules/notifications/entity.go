package notifications

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// Channels (upstream "notificators").
const (
	ChannelWeb      = "web"
	ChannelPush     = "push"
	ChannelMail     = "mail"
	ChannelTelegram = "telegram"
	ChannelSMS      = "sms"
	ChannelWebhook  = "webhook"
	ChannelCommand  = "command"
	ChannelPushover = "pushover"
	ChannelFirebase = "firebase"
	ChannelTraccar  = "traccar"
	ChannelWhatsapp = "whatsapp"
)

// ImplementedChannels lists channels TrackCore can deliver.
var ImplementedChannels = []string{ChannelWeb, ChannelPush, ChannelMail, ChannelTelegram, ChannelSMS, ChannelWebhook, ChannelCommand,
	ChannelPushover, ChannelFirebase, ChannelTraccar, ChannelWhatsapp}

// Delivery statuses.
const (
	StatusQueued = "queued"
	StatusSent   = "sent"
	StatusFailed = "failed"
	StatusDead   = "dead"
)

// TypeTest is the synthetic event type of test notifications.
const TypeTest = "test"

// Notification is a notification rule (upstream org.traccar.model.Notification).
type Notification struct {
	ID          uuid.UUID      `json:"id"`
	LegacyID    int64          `json:"legacyId"`
	TenantID    uuid.UUID      `json:"-"`
	Type        string         `json:"type"`
	Always      bool           `json:"always"`
	Description string         `json:"description"`
	CalendarID  *uuid.UUID     `json:"calendarId"`
	Channels    []string       `json:"channels"`
	CommandID   *uuid.UUID     `json:"commandId"`
	Attributes  map[string]any `json:"attributes"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// Alarms returns the alarm subtype filter (attributes.alarms as a
// comma-separated string, upstream format, or a JSON array).
func (n *Notification) Alarms() ([]string, bool) { return stringList(n.Attributes["alarms"]) }

// GeofenceIDs returns the optional geofence filter (attributes.geofenceIds).
func (n *Notification) GeofenceIDs() ([]uuid.UUID, bool, error) {
	vals, ok := stringList(n.Attributes["geofenceIds"])
	if !ok {
		return nil, false, nil
	}
	out := make([]uuid.UUID, 0, len(vals))
	for _, v := range vals {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, true, err
		}
		out = append(out, id)
	}
	return out, true, nil
}

// WebhookURL returns attributes.webhookUrl.
func (n *Notification) WebhookURL() string {
	s, _ := n.Attributes["webhookUrl"].(string)
	return strings.TrimSpace(s)
}

// Priority reports attributes.priority (upstream high-priority push).
func (n *Notification) Priority() bool { b, _ := n.Attributes["priority"].(bool); return b }

func stringList(v any) ([]string, bool) {
	switch x := v.(type) {
	case string:
		var out []string
		for _, p := range strings.Split(x, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out, true
	case []string:
		return x, true
	}
	return nil, false
}

// Delivery is one delivery attempt record (history).
type Delivery struct {
	ID             uuid.UUID  `json:"id"`
	NotificationID *uuid.UUID `json:"notificationId"`
	EventID        *uuid.UUID `json:"eventId"`
	EventType      string     `json:"eventType"`
	DeviceID       *uuid.UUID `json:"deviceId"`
	UserID         *uuid.UUID `json:"userId"`
	// UserName / UserEmail describe the recipient user (resolved from the
	// tenant's user directory when listing; empty for unknown/deleted users).
	UserName       string     `json:"userName,omitempty"`
	UserEmail      string     `json:"userEmail,omitempty"`
	Channel        string     `json:"channel"`
	Recipient      string     `json:"recipient"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	MaxAttempts    int        `json:"maxAttempts"`
	NextAttemptAt  time.Time  `json:"nextAttemptAt"`
	LastError      *string    `json:"lastError"`
	ResponseStatus *int       `json:"responseStatus"`
	Subject        string     `json:"subject"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	SentAt         *time.Time `json:"sentAt"`

	tenant  uuid.UUID
	payload payload
}

// payload is what a delivery needs to be (re)sent without re-rendering.
type payload struct {
	Subject      string          `json:"subject"`
	Digest       string          `json:"digest"`
	Body         string          `json:"body,omitempty"`
	Priority     bool            `json:"priority,omitempty"`
	HasPosition  bool            `json:"hasPosition,omitempty"`
	Latitude     float64         `json:"latitude,omitempty"`
	Longitude    float64         `json:"longitude,omitempty"`
	Course       float64         `json:"course,omitempty"`
	Accuracy     float64         `json:"accuracy,omitempty"`
	SendLocation bool            `json:"sendLocation,omitempty"`
	Webhook      json.RawMessage `json:"webhook,omitempty"`
	CommandID    *uuid.UUID      `json:"commandId,omitempty"`
	URL          string          `json:"url,omitempty"`
	Devices      string          `json:"devices,omitempty"`      // pushover device names
	Tokens       []string        `json:"tokens,omitempty"`       // traccar push registration ids
	EventJSON    string          `json:"eventJson,omitempty"`    // firebase data
	PositionJSON string          `json:"positionJson,omitempty"` // firebase data
}

// PushSubscription is a browser Web Push subscription.
type PushSubscription struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"userId"`
	Endpoint  string    `json:"endpoint"`
	P256dh    string    `json:"-"`
	Auth      string    `json:"-"`
	UserAgent string    `json:"userAgent"`
	CreatedAt time.Time `json:"createdAt"`
}

// ------------------------------------------------------------ inputs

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

// MaxAttributesBytes bounds rule attributes.
const MaxAttributesBytes = 16 << 10

// NotificationInput is used for create and update.
type NotificationInput struct {
	Type        Optional[string]         `json:"type"`
	Always      Optional[bool]           `json:"always"`
	Description Optional[string]         `json:"description"`
	CalendarID  Optional[uuid.UUID]      `json:"calendarId"`
	Channels    Optional[[]string]       `json:"channels"`
	CommandID   Optional[uuid.UUID]      `json:"commandId"`
	Attributes  Optional[map[string]any] `json:"attributes"`
}

func ostr(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func knownEventType(t string) bool {
	for _, x := range contracts.EventTypes {
		if x == t {
			return true
		}
	}
	return false
}

func knownAlarm(a string) bool {
	for _, x := range contracts.AlarmTypes {
		if x == a {
			return true
		}
	}
	return false
}

// validateRule checks a merged rule; enabled reports usable channels.
func validateRule(n *Notification, enabled func(string) bool, validateURL func(string) error) error {
	var v httpx.Validation
	v.Check(knownEventType(n.Type), "type", "unknown event type")
	v.Check(utf8.RuneCountInString(n.Description) <= 500 && !hasControl(n.Description), "description", "at most 500 characters")
	v.Check(len(n.Channels) > 0, "channels", "at least one channel required")
	seen := map[string]bool{}
	for _, c := range n.Channels {
		if seen[c] {
			v.Add("channels", "duplicate channel "+c)
			continue
		}
		seen[c] = true
		if !enabled(c) {
			v.Add("channels", "channel "+c+" is not available")
		}
	}
	if b, _ := json.Marshal(n.Attributes); len(b) > MaxAttributesBytes {
		v.Add("attributes", "too large")
	}
	if n.Type == contracts.EventAlarm {
		alarms, ok := n.Alarms()
		v.Check(ok && len(alarms) > 0, "attributes.alarms", "alarm notifications require at least one alarm subtype")
		for _, a := range alarms {
			if !knownAlarm(a) {
				v.Add("attributes.alarms", "unknown alarm "+a)
			}
		}
	}
	if _, set, err := n.GeofenceIDs(); set && err != nil {
		v.Add("attributes.geofenceIds", "must be geofence ids")
	}
	if seen[ChannelWebhook] {
		if u := n.WebhookURL(); u == "" {
			v.Add("attributes.webhookUrl", "required for the webhook channel")
		} else if err := validateURL(u); err != nil {
			v.Add("attributes.webhookUrl", err.Error())
		}
	}
	if seen[ChannelCommand] {
		v.Check(n.CommandID != nil, "commandId", "required for the command channel")
	}
	return v.Err()
}

// TemplateInput is the PUT /notifications/templates/{type}/{lang} body.
type TemplateInput struct {
	Subject string `json:"subject"`
	Digest  string `json:"digest"`
	Body    string `json:"body"`
}

// SubscribeInput is the POST /notifications/push/subscribe body (the
// browser PushSubscription.toJSON()).
type SubscribeInput struct {
	Endpoint       string     `json:"endpoint"`
	ExpirationTime *time.Time `json:"expirationTime"`
	Keys           struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// TestInput is the POST /notifications/test body.
type TestInput struct {
	Channel    string `json:"channel"`
	WebhookURL string `json:"webhookUrl"`
}

// TestResult reports one channel of a test notification.
type TestResult struct {
	Channel   string `json:"channel"`
	Status    string `json:"status"` // sent|failed|skipped
	Recipient string `json:"recipient,omitempty"`
	Error     string `json:"error,omitempty"`
}

// DeliveryFilter filters delivery history.
type DeliveryFilter struct {
	NotificationID *uuid.UUID
	EventID        *uuid.UUID
	Status         string
	Channel        string
	Page           httpx.Page
}
