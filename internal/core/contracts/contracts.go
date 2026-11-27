// Package contracts holds the typed cross-module service interfaces, DTOs
// and event topics. Modules depend on these interfaces (never on another
// module's package or private tables); cmd/trackcore wires implementations
// by constructor injection. Changing a contract requires an ADR.
package contracts

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/protocol"
)

// ---------------------------------------------------------------- topics

// Durable (outbox) and live (eventbus) topics. Data payload types below.
const (
	TopicPositionCreated    = "position.created"    // durable, PositionCreated, partition = device id
	TopicPositionLive       = "position.live"       // eventbus only, PositionCreated (latest only)
	TopicDeviceStatus       = "device.status"       // durable+live, DeviceStatusChanged
	TopicDeviceChanged      = "device.changed"      // live, DeviceChanged
	TopicEventCreated       = "event.created"       // durable+live, Event
	TopicCommandUpdated     = "command.updated"     // live, CommandUpdated
	TopicPermissionsChanged = "permissions.changed" // live, PermissionsChanged
	TopicSessionRevoked     = "session.revoked"     // live, SessionRevoked
	TopicUserChanged        = "user.changed"        // live, UserChanged
	TopicNotificationWeb    = "notification.web"    // live, WebNotification
	TopicMediaCreated       = "media.created"       // durable, MediaInfo
	TopicTripsUpdated       = "trips.updated"       // live, TripsUpdated
	TopicCalendarDeleted    = "calendar.deleted"    // durable, CalendarDeleted
)

// ---------------------------------------------------------------- devices

// Device statuses (connection, not motion).
const (
	StatusOnline  = "online"
	StatusOffline = "offline"
	StatusUnknown = "unknown"
)

// DeviceRef is the minimal identity used on hot paths.
type DeviceRef struct {
	TenantID uuid.UUID  `json:"tenantId"`
	DeviceID uuid.UUID  `json:"deviceId"`
	UniqueID string     `json:"uniqueId"`
	Name     string     `json:"name"`
	GroupID  *uuid.UUID `json:"groupId,omitempty"`
	Disabled bool       `json:"disabled"`
	Expired  bool       `json:"expired"`
}

// DeviceInfo is the full read model shared with other modules.
type DeviceInfo struct {
	ID             uuid.UUID      `json:"id"`
	LegacyID       int64          `json:"legacyId"`
	TenantID       uuid.UUID      `json:"tenantId"`
	UniqueID       string         `json:"uniqueId"`
	Name           string         `json:"name"`
	GroupID        *uuid.UUID     `json:"groupId,omitempty"`
	CalendarID     *uuid.UUID     `json:"calendarId,omitempty"`
	Protocol       string         `json:"protocol,omitempty"`
	Phone          string         `json:"phone,omitempty"`
	Model          string         `json:"model,omitempty"`
	Contact        string         `json:"contact,omitempty"`
	Category       string         `json:"category,omitempty"`
	Disabled       bool           `json:"disabled"`
	ExpirationTime *time.Time     `json:"expirationTime,omitempty"`
	Status         string         `json:"status"`
	LastUpdate     *time.Time     `json:"lastUpdate,omitempty"`
	Attributes     map[string]any `json:"attributes"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

// ErrUnknownDevice is returned for identifiers that are not registered.
var ErrUnknownDevice = errors.New("unknown device")

// ErrDeviceDisabled is returned for disabled or expired devices.
var ErrDeviceDisabled = errors.New("device disabled or expired")

// DeviceDirectory is implemented by the devices module.
type DeviceDirectory interface {
	// ResolveUniqueID looks up an identifier across tenants (system scope).
	ResolveUniqueID(ctx context.Context, uniqueID string) (DeviceRef, error)
	Get(ctx context.Context, tenant, id uuid.UUID) (DeviceInfo, error)
	GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]DeviceInfo, error)
	// ListAll returns all devices of a tenant (bounded by tenant size).
	ListAll(ctx context.Context, tenant uuid.UUID) ([]DeviceInfo, error)
	// EffectiveAttributes merges server defaults, group chain (root→leaf) and
	// device attributes; device values take precedence.
	EffectiveAttributes(ctx context.Context, tenant, deviceID uuid.UUID) (map[string]any, error)
	// GroupAncestors returns groupID and its ancestors, nearest first.
	GroupAncestors(ctx context.Context, tenant, groupID uuid.UUID) ([]uuid.UUID, error)
	// DevicesInGroups returns devices in the groups or any nested subgroup.
	DevicesInGroups(ctx context.Context, tenant uuid.UUID, groupIDs []uuid.UUID) ([]uuid.UUID, error)
	// SetStatus records connection status and emits device.status on change.
	SetStatus(ctx context.Context, tenant, deviceID uuid.UUID, status string, at time.Time) error
	// MarkUpdate records protocol and last communication time.
	MarkUpdate(ctx context.Context, tx pgx.Tx, tenant, deviceID uuid.UUID, protocol string, at time.Time) error
	// RegisterUnknown creates a device for an unknown identifier when allowed.
	RegisterUnknown(ctx context.Context, tenant uuid.UUID, uniqueID, protocol, name string) (DeviceRef, error)
}

// DeviceStatusChanged is the device.status payload.
type DeviceStatusChanged struct {
	DeviceID uuid.UUID `json:"deviceId"`
	Status   string    `json:"status"`
	Previous string    `json:"previous"`
	At       time.Time `json:"at"`
}

// DeviceChanged is the device.changed payload.
type DeviceChanged struct {
	DeviceID uuid.UUID `json:"deviceId"`
	Op       string    `json:"op"` // create|update|delete
}

// ---------------------------------------------------------------- positions

// Position is the stored position read model (SI units, UTC).
type Position struct {
	ID            int64             `json:"id"`
	TenantID      uuid.UUID         `json:"tenantId"`
	DeviceID      uuid.UUID         `json:"deviceId"`
	Protocol      string            `json:"protocol"`
	ServerTime    time.Time         `json:"serverTime"`
	DeviceTime    time.Time         `json:"deviceTime"`
	FixTime       time.Time         `json:"fixTime"`
	Valid         bool              `json:"valid"`
	Outdated      bool              `json:"outdated"`
	Latitude      float64           `json:"latitude"`
	Longitude     float64           `json:"longitude"`
	Altitude      float64           `json:"altitude"`
	Speed         float64           `json:"speed"` // m/s
	Course        float64           `json:"course"`
	Accuracy      float64           `json:"accuracy"`
	Address       *string           `json:"address,omitempty"`
	Network       *protocol.Network `json:"network,omitempty"`
	Attributes    map[string]any    `json:"attributes"`
	Distance      float64           `json:"distance"`      // metres from previous
	TotalDistance float64           `json:"totalDistance"` // odometer metres
	GeofenceIDs   []uuid.UUID       `json:"geofenceIds,omitempty"`
}

// PositionCreated is the position.created / position.live payload.
type PositionCreated struct {
	Position Position  `json:"position"`
	Device   DeviceRef `json:"device"`
	// Latest is true when this position became the device's live state
	// (late positions are stored but never rewind live state).
	Latest bool `json:"latest"`
}

// IngestBatch is what the gateway hands to the position pipeline.
type IngestBatch struct {
	Protocol   string
	UniqueID   string // session identity
	Remote     string
	ReceivedAt time.Time
	Result     *protocol.Result
}

// IngestResult reports pipeline outcome; the gateway ACKs only on success.
type IngestResult struct {
	Device      DeviceRef
	Accepted    int
	Duplicates  int
	Filtered    int
	PositionIDs []int64
}

// Ingestor is implemented by the positions module.
type Ingestor interface {
	Ingest(ctx context.Context, b IngestBatch) (IngestResult, error)
}

// PositionReader is implemented by the positions module. All methods are
// tenant scoped; callers must authorize device access first.
type PositionReader interface {
	Get(ctx context.Context, tenant uuid.UUID, id int64) (Position, error)
	Latest(ctx context.Context, tenant uuid.UUID, deviceIDs []uuid.UUID) ([]Position, error)
	LatestAll(ctx context.Context, tenant uuid.UUID) ([]Position, error)
	// Range returns positions with fixTime in [from,to) ordered by fixTime,
	// at most limit rows after (afterFix, afterID) keyset cursor.
	Range(ctx context.Context, tenant, deviceID uuid.UUID, from, to time.Time, limit int, after *Cursor) ([]Position, error)
	// Previous returns the last position strictly before t (or nil).
	Previous(ctx context.Context, tenant, deviceID uuid.UUID, t time.Time) (*Position, error)
	// UpdateAddress stores a reverse-geocoded address.
	UpdateAddress(ctx context.Context, tenant uuid.UUID, id int64, fix time.Time, address string) error
}

// Cursor is a keyset pagination cursor for positions.
type Cursor struct {
	FixTime time.Time `json:"t"`
	ID      int64     `json:"i"`
}

// PositionEnricher runs inside the ingest pipeline before persistence
// (computed attributes, calibration, driver assignment, geolocation).
// Enrichers must be fast and must not block on remote providers without a
// bounded timeout; they may mutate pos.
type PositionEnricher interface {
	Name() string
	// Order sorts enrichers ascending: 100 telemetry calibration, 200 computed
	// attributes, 300 driver assignment, 400 geolocation (LBS/Wi-Fi), 500 geocoding.
	Order() int
	Enrich(ctx context.Context, dev DeviceRef, prev *Position, pos *Position) error
}

// ---------------------------------------------------------------- events

// Event types (upstream-compatible names) plus TrackCore extensions.
const (
	EventCommandResult       = "commandResult"
	EventDeviceOnline        = "deviceOnline"
	EventDeviceUnknown       = "deviceUnknown"
	EventDeviceOffline       = "deviceOffline"
	EventDeviceInactive      = "deviceInactive"
	EventQueuedCommandSent   = "queuedCommandSent"
	EventDeviceMoving        = "deviceMoving"
	EventDeviceStopped       = "deviceStopped"
	EventDeviceOverspeed     = "deviceOverspeed"
	EventDeviceFuelDrop      = "deviceFuelDrop"
	EventDeviceFuelIncrease  = "deviceFuelIncrease"
	EventGeofenceEnter       = "geofenceEnter"
	EventGeofenceExit        = "geofenceExit"
	EventGeofenceDwell       = "geofenceDwell"
	EventAlarm               = "alarm"
	EventIgnitionOn          = "ignitionOn"
	EventIgnitionOff         = "ignitionOff"
	EventMaintenance         = "maintenance"
	EventTextMessage         = "textMessage"
	EventDriverChanged       = "driverChanged"
	EventMedia               = "media"
	EventGeofenceCrossed     = "geofenceCrossed"
	EventProximityEnter      = "proximityEnter"
	EventProximityExit       = "proximityExit"
	EventUnaccompaniedMotion = "unaccompaniedMotion"
	// EventProximity is deprecated: emit EventProximityEnter/Exit (upstream names).
	EventProximity = "proximity"
	EventCustom    = "custom"
)

// EventTypes lists all event types for notification configuration.
var EventTypes = []string{EventCommandResult, EventDeviceOnline, EventDeviceUnknown, EventDeviceOffline,
	EventDeviceInactive, EventQueuedCommandSent, EventDeviceMoving, EventDeviceStopped, EventDeviceOverspeed,
	EventDeviceFuelDrop, EventDeviceFuelIncrease, EventGeofenceEnter, EventGeofenceExit, EventGeofenceDwell,
	EventGeofenceCrossed, EventProximityEnter, EventProximityExit, EventUnaccompaniedMotion,
	EventAlarm, EventIgnitionOn, EventIgnitionOff, EventMaintenance, EventTextMessage, EventDriverChanged,
	EventMedia, EventCustom}

// Alarm subtypes carried in attributes["alarm"] (upstream Position.ALARM_*).
var AlarmTypes = []string{"general", "sos", "vibration", "movement", "lowspeed", "overspeed", "fallDown",
	"lowPower", "lowBattery", "fault", "powerOff", "powerOn", "door", "lock", "unlock", "geofence",
	"geofenceEnter", "geofenceExit", "gpsAntennaCut", "accident", "tow", "idle", "highRpm",
	"hardAcceleration", "hardBraking", "hardCornering", "laneChange", "fatigueDriving", "powerCut",
	"powerRestored", "jamming", "temperature", "parking", "bonnet", "footBrake", "fuelLeak", "tampering", "removing"}

// Event is a persisted domain event.
type Event struct {
	ID            uuid.UUID      `json:"id"`
	LegacyID      int64          `json:"legacyId"`
	TenantID      uuid.UUID      `json:"tenantId"`
	DeviceID      uuid.UUID      `json:"deviceId"`
	Type          string         `json:"type"`
	EventTime     time.Time      `json:"eventTime"`
	PositionID    *int64         `json:"positionId,omitempty"`
	GeofenceID    *uuid.UUID     `json:"geofenceId,omitempty"`
	MaintenanceID *uuid.UUID     `json:"maintenanceId,omitempty"`
	Attributes    map[string]any `json:"attributes"`
}

// NewEvent is an event to emit. Key must be stable for the logical
// occurrence (e.g. "overspeed:<device>:<positionId>") so replays dedupe.
type NewEvent struct {
	TenantID      uuid.UUID
	DeviceID      uuid.UUID
	Type          string
	Key           string
	EventTime     time.Time
	PositionID    *int64
	GeofenceID    *uuid.UUID
	MaintenanceID *uuid.UUID
	Attributes    map[string]any
}

// EventEmitter is implemented by the events module. Emit persists inside the
// caller's transaction (atomic with the caller's state change) and enqueues
// event.created; duplicates by Key return created=false.
type EventEmitter interface {
	Emit(ctx context.Context, tx pgx.Tx, ev NewEvent) (created bool, err error)
}

// EventReader is implemented by the events module.
type EventReader interface {
	Get(ctx context.Context, tenant, id uuid.UUID) (Event, error)
	Range(ctx context.Context, tenant uuid.UUID, deviceIDs []uuid.UUID, types []string, from, to time.Time, limit, offset int) ([]Event, error)
}

// ---------------------------------------------------------------- trips

// Trip is a computed movement segment.
type Trip struct {
	ID              uuid.UUID `json:"id"`
	DeviceID        uuid.UUID `json:"deviceId"`
	StartTime       time.Time `json:"startTime"`
	EndTime         time.Time `json:"endTime"`
	StartPositionID int64     `json:"startPositionId"`
	EndPositionID   int64     `json:"endPositionId"`
	StartLat        float64   `json:"startLat"`
	StartLon        float64   `json:"startLon"`
	EndLat          float64   `json:"endLat"`
	EndLon          float64   `json:"endLon"`
	StartAddress    *string   `json:"startAddress,omitempty"`
	EndAddress      *string   `json:"endAddress,omitempty"`
	Distance        float64   `json:"distance"`     // metres
	AverageSpeed    float64   `json:"averageSpeed"` // m/s
	MaxSpeed        float64   `json:"maxSpeed"`     // m/s
	Duration        int64     `json:"duration"`     // seconds
	SpentFuel       float64   `json:"spentFuel"`
	StartOdometer   float64   `json:"startOdometer"`
	EndOdometer     float64   `json:"endOdometer"`
	EngineHours     int64     `json:"engineHours"` // seconds
	DriverUniqueID  string    `json:"driverUniqueId,omitempty"`
	DriverName      string    `json:"driverName,omitempty"`
	Version         int       `json:"version"`
	// Open marks the ongoing (not yet closed) segment.
	Open bool `json:"open,omitempty"`
}

// Stop is a computed parking/idle segment.
type Stop struct {
	ID            uuid.UUID `json:"id"`
	DeviceID      uuid.UUID `json:"deviceId"`
	StartTime     time.Time `json:"startTime"`
	EndTime       time.Time `json:"endTime"`
	PositionID    int64     `json:"positionId"`
	Latitude      float64   `json:"latitude"`
	Longitude     float64   `json:"longitude"`
	Address       *string   `json:"address,omitempty"`
	Duration      int64     `json:"duration"`    // seconds
	EngineHours   int64     `json:"engineHours"` // seconds of ignition-on idle
	Idle          bool      `json:"idle"`
	SpentFuel     float64   `json:"spentFuel"`
	StartOdometer float64   `json:"startOdometer"`
	EndOdometer   float64   `json:"endOdometer"`
	Version       int       `json:"version"`
	Open          bool      `json:"open,omitempty"`
}

// TripReader is implemented by the trips module.
type TripReader interface {
	Trips(ctx context.Context, tenant, deviceID uuid.UUID, from, to time.Time) ([]Trip, error)
	Stops(ctx context.Context, tenant, deviceID uuid.UUID, from, to time.Time) ([]Stop, error)
}

// ---------------------------------------------------------------- calendars

// CalendarEvaluator is implemented by the calendars module. A nil/zero
// calendarID is always active.
type CalendarEvaluator interface {
	Active(ctx context.Context, tenant uuid.UUID, calendarID *uuid.UUID, at time.Time) (bool, error)
}

// CalendarDeleted is the calendar.deleted payload. Modules that store a
// calendar_id (devices, geofences, notifications, report schedules) clear
// it so the object no longer points at a calendar that is gone (upstream
// ON DELETE SET NULL). The envelope carries the tenant.
type CalendarDeleted struct {
	CalendarID uuid.UUID `json:"calendarId"`
}

// ---------------------------------------------------------------- geofences

// GeofenceInfo is the geofence read model shared with reports/events.
type GeofenceInfo struct {
	ID          uuid.UUID      `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	CalendarID  *uuid.UUID     `json:"calendarId,omitempty"`
	Attributes  map[string]any `json:"attributes"`
}

// GeofenceReader is implemented by the geofences module.
type GeofenceReader interface {
	GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]GeofenceInfo, error)
	// Containing returns geofences assigned to the device (directly or via
	// group ancestry) that contain the point.
	Containing(ctx context.Context, tenant, deviceID uuid.UUID, lat, lon float64, at time.Time) ([]uuid.UUID, error)
}

// ---------------------------------------------------------------- drivers / maintenance

// DriverInfo is shared with reports and notifications.
type DriverInfo struct {
	ID         uuid.UUID      `json:"id"`
	Name       string         `json:"name"`
	UniqueID   string         `json:"uniqueId"`
	Attributes map[string]any `json:"attributes"`
}

// DriverReader is implemented by the drivers module.
type DriverReader interface {
	ByUniqueID(ctx context.Context, tenant uuid.UUID, uniqueID string) (*DriverInfo, error)
	GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]DriverInfo, error)
}

// MaintenanceInfo is shared with reports and events.
type MaintenanceInfo struct {
	ID         uuid.UUID      `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"` // totalDistance|hours|date or a position attribute key
	Start      float64        `json:"start"`
	Period     float64        `json:"period"`
	Attributes map[string]any `json:"attributes"`
}

// MaintenanceReader is implemented by the maintenance module.
type MaintenanceReader interface {
	// ForDevice returns maintenance items assigned to the device directly or via groups.
	ForDevice(ctx context.Context, tenant, deviceID uuid.UUID) ([]MaintenanceInfo, error)
	GetMany(ctx context.Context, tenant uuid.UUID, ids []uuid.UUID) ([]MaintenanceInfo, error)
}

// ---------------------------------------------------------------- gateway / commands

// SessionInfo describes an active device connection.
type SessionInfo struct {
	DeviceID    uuid.UUID `json:"deviceId"`
	UniqueID    string    `json:"uniqueId"`
	Protocol    string    `json:"protocol"`
	Transport   string    `json:"transport"`
	Remote      string    `json:"remote"`
	ConnectedAt time.Time `json:"connectedAt"`
	LastSeen    time.Time `json:"lastSeen"`
}

// ErrDeviceOffline is returned when no live session exists.
var ErrDeviceOffline = errors.New("device has no active session")

// SessionRouter is implemented by the gateway: routes encoded commands to
// the live device session (serialized writes per connection).
type SessionRouter interface {
	Session(deviceID uuid.UUID) (SessionInfo, bool)
	// SendCommand encodes cmd with the session's protocol adapter and writes it.
	SendCommand(ctx context.Context, deviceID uuid.UUID, cmd protocol.Command) error
	// OnConnect registers a callback invoked when a device session identifies
	// (used to flush offline command queues).
	OnConnect(func(ctx context.Context, ref DeviceRef))
}

// CommandResultSink is implemented by the commands module; the positions
// pipeline forwards decoded command results here.
type CommandResultSink interface {
	DeviceResult(ctx context.Context, ref DeviceRef, res protocol.CommandResult) error
}

// CommandUpdated is the command.updated live payload.
type CommandUpdated struct {
	CommandID uuid.UUID `json:"commandId"`
	DeviceID  uuid.UUID `json:"deviceId"`
	State     string    `json:"state"`
	Result    string    `json:"result,omitempty"`
}

// ---------------------------------------------------------------- notifications / channels

// Mail is an outbound e-mail.
type Mail struct {
	To          []string
	Subject     string
	Text        string
	HTML        string
	Attachments []Attachment
}

// Attachment is a mail attachment.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// Mailer is implemented by the notifications module (SMTP).
type Mailer interface {
	SendMail(ctx context.Context, m Mail) error
}

// SMSSender is implemented by the notifications module (HTTP SMS gateway);
// commands use it for SMS delivery.
type SMSSender interface {
	SendSMS(ctx context.Context, phone, text string) error
}

// WebNotification is the notification.web live payload for one user.
type WebNotification struct {
	UserID   uuid.UUID `json:"userId"`
	EventID  uuid.UUID `json:"eventId"`
	Type     string    `json:"type"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	DeviceID uuid.UUID `json:"deviceId"`
}

// ---------------------------------------------------------------- location

// Geocoder is implemented by the location module.
type Geocoder interface {
	Reverse(ctx context.Context, lat, lon float64, language string) (string, error)
}

// ---------------------------------------------------------------- media

// MediaInfo describes stored media.
type MediaInfo struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenantId"`
	DeviceID    uuid.UUID `json:"deviceId"`
	ContentType string    `json:"contentType"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	PositionID  *int64    `json:"positionId,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// MediaStore is implemented by the media module.
type MediaStore interface {
	Ingest(ctx context.Context, ref DeviceRef, contentType, name string, r io.Reader, positionID *int64, at time.Time) (MediaInfo, error)
}

// ---------------------------------------------------------------- settings / users

// Settings is the server settings store (admin module).
type Settings interface {
	// Get decodes the value of key into dst; returns false when unset.
	Get(ctx context.Context, key string, dst any) (bool, error)
	All(ctx context.Context) (map[string]any, error)
}

// UserInfo is shared with notifications/reports.
type UserInfo struct {
	ID          uuid.UUID      `json:"id"`
	TenantID    uuid.UUID      `json:"tenantId"`
	Email       string         `json:"email"`
	Name        string         `json:"name"`
	Phone       string         `json:"phone,omitempty"`
	Role        string         `json:"role"`
	Disabled    bool           `json:"disabled"`
	Attributes  map[string]any `json:"attributes"`
	Preferences map[string]any `json:"preferences"`
}

// UserDirectory is implemented by the identity module.
type UserDirectory interface {
	GetUser(ctx context.Context, tenant, id uuid.UUID) (UserInfo, error)
	// UsersForDevice returns enabled users who can see the device
	// (tenant admins + users linked to the device or an ancestor group).
	UsersForDevice(ctx context.Context, tenant, deviceID uuid.UUID) ([]UserInfo, error)
	// LinkedUsers returns users linked to an object (e.g. notification).
	LinkedUsers(ctx context.Context, tenant uuid.UUID, objectType string, id uuid.UUID) ([]UserInfo, error)
}

// PermissionsChanged is the permissions.changed payload.
type PermissionsChanged struct {
	UserIDs []uuid.UUID `json:"userIds"`
	All     bool        `json:"all"`
}

// SessionRevoked is the session.revoked payload.
type SessionRevoked struct {
	UserID    uuid.UUID `json:"userId"`
	SessionID string    `json:"sessionId,omitempty"` // empty = all sessions
	// TokenID identifies a revoked API token (WebSocket connections
	// authenticated with that token must close).
	TokenID *uuid.UUID `json:"tokenId,omitempty"`
}

// UserChanged is the user.changed payload.
type UserChanged struct {
	UserID uuid.UUID `json:"userId"`
	Op     string    `json:"op"`
}

// TripsUpdated is emitted when trips were (re)computed for a window.
type TripsUpdated struct {
	DeviceID uuid.UUID `json:"deviceId"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Version  int       `json:"version"`
}
