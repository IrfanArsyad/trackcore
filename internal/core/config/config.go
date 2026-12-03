// Package config provides the typed TrackCore configuration with defaults,
// validation, environment/file secret resolution and secret redaction.
//
// The YAML layout is a superset of trackcore/config/config.example.yaml.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Secret is a string that never prints its value. It is resolved from an
// inline value, an environment variable (`<field>Env`) or a file (`<field>File`).
type Secret string

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "[REDACTED]"
}

// MarshalJSON keeps secrets out of any JSON representation.
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + s.String() + `"`), nil }

// MarshalYAML keeps secrets out of any YAML representation.
func (s Secret) MarshalYAML() (any, error) { return s.String(), nil }

// Value returns the plain secret. Callers must never log it.
func (s Secret) Value() string { return string(s) }

// SecretRef points at a secret value.
type SecretRef struct {
	Value Secret `yaml:"value,omitempty" json:"value,omitempty"`
	Env   string `yaml:"env,omitempty" json:"env,omitempty"`
	File  string `yaml:"file,omitempty" json:"file,omitempty"`
}

// UnmarshalYAML replaces the whole reference: a block written in the
// configuration file never merges with the built-in default reference (so
// `file: /run/secrets/x` is not shadowed by the default `env:` variable and
// `{}` disables the default). Only value, env and file are accepted.
func (r *SecretRef) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a secret reference must be a mapping with value, env or file", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		switch k := n.Content[i].Value; k {
		case "value", "env", "file":
		default:
			return fmt.Errorf("line %d: field %s not found in type config.SecretRef", n.Content[i].Line, k)
		}
	}
	type plain SecretRef
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*r = SecretRef(p)
	return nil
}

// Resolve loads the secret from env or file when not set inline.
func (r *SecretRef) Resolve() error {
	if r.Value != "" {
		return nil
	}
	if r.Env != "" {
		r.Value = Secret(os.Getenv(r.Env))
		return nil
	}
	if r.File != "" {
		b, err := os.ReadFile(r.File)
		if err != nil {
			return fmt.Errorf("read secret file %s: %w", r.File, err)
		}
		r.Value = Secret(strings.TrimSpace(string(b)))
	}
	return nil
}

// Get returns the resolved secret value.
func (r SecretRef) Get() string { return r.Value.Value() }

type Duration struct{ time.Duration }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	if s == "" {
		return nil
	}
	if v, err := strconv.Atoi(s); err == nil { // bare integer = seconds
		d.Duration = time.Duration(v) * time.Second
		return nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	d.Duration = v
	return nil
}

func (d Duration) MarshalYAML() (any, error) { return d.Duration.String(), nil }
func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(d.Duration.String())), nil
}

type Config struct {
	Server        ServerConfig              `yaml:"server" json:"server"`
	Database      DatabaseConfig            `yaml:"database" json:"database"`
	Tracking      TrackingConfig            `yaml:"tracking" json:"tracking"`
	Protocols     map[string]ProtocolConfig `yaml:"protocols" json:"protocols"`
	Gateway       GatewayConfig             `yaml:"gateway" json:"gateway"`
	Filter        FilterConfig              `yaml:"filter" json:"filter"`
	Coordinates   CoordinatesConfig         `yaml:"coordinates" json:"coordinates"`
	Location      LocationConfig            `yaml:"location" json:"location"`
	Events        EventsConfig              `yaml:"events" json:"events"`
	Trips         TripsConfig               `yaml:"trips" json:"trips"`
	Logging       LoggingConfig             `yaml:"logging" json:"logging"`
	Security      SecurityConfig            `yaml:"security" json:"security"`
	OIDC          OIDCConfig                `yaml:"oidc" json:"oidc"`
	Outbox        OutboxConfig              `yaml:"outbox" json:"outbox"`
	Egress        EgressConfig              `yaml:"egress" json:"egress"`
	Geocoder      GeocoderConfig            `yaml:"geocoder" json:"geocoder"`
	Geolocation   GeolocationConfig         `yaml:"geolocation" json:"geolocation"`
	MapMatching   MapMatchingConfig         `yaml:"mapMatching" json:"mapMatching"`
	Notifications NotificationsConfig       `yaml:"notifications" json:"notifications"`
	Commands      CommandsConfig            `yaml:"commands" json:"commands"`
	Media         MediaConfig               `yaml:"media" json:"media"`
	Reports       ReportsConfig             `yaml:"reports" json:"reports"`
	Backup        BackupConfig              `yaml:"backup" json:"backup"`
	Sharing       SharingConfig             `yaml:"sharing" json:"sharing"`
	Modules       map[string]bool           `yaml:"modules" json:"modules"`
	Map           MapConfig                 `yaml:"map" json:"map"`
	Assistant     AssistantConfig           `yaml:"assistant" json:"assistant"`
	Metrics       MetricsConfig             `yaml:"metrics" json:"metrics"`
}

// MetricsConfig optionally protects the Prometheus endpoint GET /metrics.
// Both empty (default) keeps it open. With a token, scrapers must send
// "Authorization: Bearer <token>"; with allowedCidrs, the client address
// (server.trustedProxies aware) must match one entry. When both are set a
// request must satisfy both.
type MetricsConfig struct {
	Token        SecretRef `yaml:"token" json:"token"`
	AllowedCIDRs []string  `yaml:"allowedCidrs" json:"allowedCidrs"`
}

type ServerConfig struct {
	Host            string   `yaml:"host" json:"host"`
	Port            int      `yaml:"port" json:"port"`
	PublicURL       string   `yaml:"publicUrl" json:"publicUrl"`
	DataDir         string   `yaml:"dataDir" json:"dataDir"`
	ShutdownTimeout Duration `yaml:"shutdownTimeout" json:"shutdownTimeout"`
	ReadTimeout     Duration `yaml:"readTimeout" json:"readTimeout"`
	WriteTimeout    Duration `yaml:"writeTimeout" json:"writeTimeout"`
	MaxBodyBytes    int64    `yaml:"maxBodyBytes" json:"maxBodyBytes"`
	TLSCertFile     string   `yaml:"tlsCertFile" json:"tlsCertFile"`
	TLSKeyFile      string   `yaml:"tlsKeyFile" json:"tlsKeyFile"`
	TrustedProxies  []string `yaml:"trustedProxies" json:"trustedProxies"`
	// EnableTraccarAPI mounts the Traccar-compatible /api and /api/socket adapters.
	EnableTraccarAPI bool `yaml:"enableTraccarApi" json:"enableTraccarApi"`
}

type DatabaseConfig struct {
	Driver string `yaml:"driver" json:"driver"`
	// DSNEnv names the environment variable holding the runtime DSN.
	DSNEnv string `yaml:"dsnEnv" json:"dsnEnv"`
	DSN    Secret `yaml:"dsn" json:"dsn"`
	// MigrateDSNEnv optionally names a separate owner DSN for migrations.
	MigrateDSNEnv string `yaml:"migrateDsnEnv" json:"migrateDsnEnv"`
	MigrateDSN    Secret `yaml:"migrateDsn" json:"migrateDsn"`
	// DSNFile / MigrateDSNFile read DSNs from files (Docker secrets).
	DSNFile        string `yaml:"dsnFile" json:"dsnFile"`
	MigrateDSNFile string `yaml:"migrateDsnFile" json:"migrateDsnFile"`
	// RuntimeRole, when set, receives DML grants after migration (non-owner runtime role).
	RuntimeRole      string   `yaml:"runtimeRole" json:"runtimeRole"`
	MaxConns         int32    `yaml:"maxConns" json:"maxConns"`
	MinConns         int32    `yaml:"minConns" json:"minConns"`
	ConnMaxLifetime  Duration `yaml:"connMaxLifetime" json:"connMaxLifetime"`
	StatementTimeout Duration `yaml:"statementTimeout" json:"statementTimeout"`
	AutoMigrate      bool     `yaml:"autoMigrate" json:"autoMigrate"`
}

type TrackingConfig struct {
	RetentionDays     int      `yaml:"retentionDays" json:"retentionDays"`
	OfflineTimeout    Duration `yaml:"offlineTimeout" json:"offlineTimeout"`
	InactiveTimeout   Duration `yaml:"inactiveTimeout" json:"inactiveTimeout"`
	WSBatchInterval   Duration `yaml:"wsBatchInterval" json:"wsBatchInterval"`
	WSRevalidateEvery Duration `yaml:"wsRevalidateEvery" json:"wsRevalidateEvery"`
	MaxQueryRange     Duration `yaml:"maxQueryRange" json:"maxQueryRange"`
	MaxPageSize       int      `yaml:"maxPageSize" json:"maxPageSize"`
	// RegisterUnknown auto-creates devices for unknown identifiers in DefaultTenant.
	RegisterUnknown bool   `yaml:"registerUnknown" json:"registerUnknown"`
	DefaultTenant   string `yaml:"defaultTenant" json:"defaultTenant"`
	// RegisterUnknownRegex must match the whole identifier for auto-registration
	// (upstream database.registerUnknown.regex, default \w{3,15}; RE2 syntax).
	RegisterUnknownRegex string `yaml:"registerUnknownRegex" json:"registerUnknownRegex"`
	// RegisterUnknownCategory and RegisterUnknownGroup (group UUID or upstream
	// numeric id) are applied to auto-registered devices.
	RegisterUnknownCategory string `yaml:"registerUnknownCategory" json:"registerUnknownCategory"`
	RegisterUnknownGroup    string `yaml:"registerUnknownGroup" json:"registerUnknownGroup"`
	// InvalidFixPolicy is one of store|reject|useLast.
	InvalidFixPolicy  string `yaml:"invalidFixPolicy" json:"invalidFixPolicy"`
	UseDeviceOdometer bool   `yaml:"useDeviceOdometer" json:"useDeviceOdometer"`
	IgnitionHours     bool   `yaml:"ignitionHours" json:"ignitionHours"`
}

type ProtocolConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Port    int    `yaml:"port" json:"port"`
	Host    string `yaml:"host" json:"host"`
	// Transports restricts transports (tcp, udp, http); empty means adapter default.
	Transports []string          `yaml:"transports" json:"transports"`
	TLS        bool              `yaml:"tls" json:"tls"`
	Timeout    Duration          `yaml:"timeout" json:"timeout"`
	Options    map[string]string `yaml:"options" json:"options"`
}

type GatewayConfig struct {
	MaxConnections      int      `yaml:"maxConnections" json:"maxConnections"`
	MaxConnectionsPerIP int      `yaml:"maxConnectionsPerIp" json:"maxConnectionsPerIp"`
	MaxFrameBytes       int      `yaml:"maxFrameBytes" json:"maxFrameBytes"`
	ReadBufferBytes     int      `yaml:"readBufferBytes" json:"readBufferBytes"`
	IdleTimeout         Duration `yaml:"idleTimeout" json:"idleTimeout"`
	WriteTimeout        Duration `yaml:"writeTimeout" json:"writeTimeout"`
	IdentifyTimeout     Duration `yaml:"identifyTimeout" json:"identifyTimeout"`
	FrameTimeout        Duration `yaml:"frameTimeout" json:"frameTimeout"`
	UDPPeerTTL          Duration `yaml:"udpPeerTtl" json:"udpPeerTtl"`
	UDPMaxPeers         int      `yaml:"udpMaxPeers" json:"udpMaxPeers"`
	IngestWorkers       int      `yaml:"ingestWorkers" json:"ingestWorkers"`
	IngestQueue         int      `yaml:"ingestQueue" json:"ingestQueue"`
	UnknownRateLimit    float64  `yaml:"unknownRateLimit" json:"unknownRateLimit"`
	QuarantineAfter     int      `yaml:"quarantineAfter" json:"quarantineAfter"`
	QuarantineDuration  Duration `yaml:"quarantineDuration" json:"quarantineDuration"`
	CapturePackets      bool     `yaml:"capturePackets" json:"capturePackets"`
	CaptureRetention    Duration `yaml:"captureRetention" json:"captureRetention"`
	CaptureMaxBytes     int      `yaml:"captureMaxBytes" json:"captureMaxBytes"`
	DrainTimeout        Duration `yaml:"drainTimeout" json:"drainTimeout"`
	TLSCertFile         string   `yaml:"tlsCertFile" json:"tlsCertFile"`
	TLSKeyFile          string   `yaml:"tlsKeyFile" json:"tlsKeyFile"`
}

// FilterConfig mirrors the upstream filter.* family.
type FilterConfig struct {
	Enable         bool     `yaml:"enable" json:"enable"`
	Invalid        bool     `yaml:"invalid" json:"invalid"`
	Zero           bool     `yaml:"zero" json:"zero"`
	Duplicate      bool     `yaml:"duplicate" json:"duplicate"`
	Outdated       bool     `yaml:"outdated" json:"outdated"`
	Future         Duration `yaml:"future" json:"future"`
	Past           Duration `yaml:"past" json:"past"`
	Accuracy       float64  `yaml:"accuracy" json:"accuracy"`
	Approximate    bool     `yaml:"approximate" json:"approximate"`
	Static         bool     `yaml:"static" json:"static"`
	Distance       float64  `yaml:"distance" json:"distance"`
	MaxSpeed       float64  `yaml:"maxSpeed" json:"maxSpeed"` // m/s
	MinPeriod      Duration `yaml:"minPeriod" json:"minPeriod"`
	DailyLimit     int      `yaml:"dailyLimit" json:"dailyLimit"`
	SkipLimit      Duration `yaml:"skipLimit" json:"skipLimit"`
	SkipAttributes []string `yaml:"skipAttributes" json:"skipAttributes"`
	// GlobalDailyLimit caps positions per day across all devices (upstream filter.globalDailyLimit).
	GlobalDailyLimit int `yaml:"globalDailyLimit" json:"globalDailyLimit"`
	// Calendar drops positions outside the device calendar (upstream filter.calendar).
	Calendar bool `yaml:"calendar" json:"calendar"`
	// DailyLimitInterval is the minimum spacing once dailyLimit is hit (upstream filter.dailyLimitInterval).
	DailyLimitInterval Duration `yaml:"dailyLimitInterval" json:"dailyLimitInterval"`
}

// CoordinatesConfig mirrors upstream coordinates.* (stationary jitter suppression).
type CoordinatesConfig struct {
	Filter   bool `yaml:"filter" json:"filter"`
	MinError int  `yaml:"minError" json:"minError"` // metres
	MaxError int  `yaml:"maxError" json:"maxError"` // metres
}

type EventsConfig struct {
	OverspeedMinDuration  Duration `yaml:"overspeedMinDuration" json:"overspeedMinDuration"`
	OverspeedHysteresis   float64  `yaml:"overspeedHysteresis" json:"overspeedHysteresis"` // m/s
	DefaultSpeedLimit     float64  `yaml:"defaultSpeedLimit" json:"defaultSpeedLimit"`     // m/s, 0 = disabled
	MotionSpeedThreshold  float64  `yaml:"motionSpeedThreshold" json:"motionSpeedThreshold"`
	FuelDropThreshold     float64  `yaml:"fuelDropThreshold" json:"fuelDropThreshold"`
	FuelIncreaseThreshold float64  `yaml:"fuelIncreaseThreshold" json:"fuelIncreaseThreshold"`
	GeofenceHysteresis    float64  `yaml:"geofenceHysteresis" json:"geofenceHysteresis"` // metres
	DedupWindow           Duration `yaml:"dedupWindow" json:"dedupWindow"`
	// OverspeedThresholdMultiplier mirrors upstream event.overspeed.thresholdMultiplier.
	OverspeedThresholdMultiplier float64 `yaml:"overspeedThresholdMultiplier" json:"overspeedThresholdMultiplier"`
	// OverspeedPreferLowest mirrors upstream event.overspeed.preferLowest.
	OverspeedPreferLowest bool `yaml:"overspeedPreferLowest" json:"overspeedPreferLowest"`
	// GeofenceSegmentCrossing enables geofenceCrossed detection globally.
	GeofenceSegmentCrossing bool `yaml:"geofenceSegmentCrossing" json:"geofenceSegmentCrossing"`
	// StatusEnable emits deviceOnline/deviceOffline/deviceUnknown events (upstream event.status.enable, default off).
	StatusEnable          bool `yaml:"statusEnable" json:"statusEnable"`
	IgnoreDuplicateAlerts bool `yaml:"ignoreDuplicateAlerts" json:"ignoreDuplicateAlerts"`
}

type TripsConfig struct {
	MinimalTripDuration    Duration `yaml:"minimalTripDuration" json:"minimalTripDuration"`
	MinimalTripDistance    float64  `yaml:"minimalTripDistance" json:"minimalTripDistance"`
	MinimalParkingDuration Duration `yaml:"minimalParkingDuration" json:"minimalParkingDuration"`
	MinimalNoDataDuration  Duration `yaml:"minimalNoDataDuration" json:"minimalNoDataDuration"`
	SpeedThreshold         float64  `yaml:"speedThreshold" json:"speedThreshold"` // m/s
	UseIgnition            bool     `yaml:"useIgnition" json:"useIgnition"`
	ProcessInvalid         bool     `yaml:"processInvalidPositions" json:"processInvalidPositions"`
	// NewLogic selects upstream's new motion/trip logic (report.trip.newLogic, default true).
	NewLogic bool `yaml:"newLogic" json:"newLogic"`
	// MinDistance, MinDuration and StopGap mirror report.trip.minDistance /
	// minDuration / stopGap used by the new logic.
	MinDistance float64  `yaml:"minDistance" json:"minDistance"` // metres
	MinDuration Duration `yaml:"minDuration" json:"minDuration"`
	StopGap     Duration `yaml:"stopGap" json:"stopGap"`
}

type LoggingConfig struct {
	Level  string `yaml:"level" json:"level"`
	Format string `yaml:"format" json:"format"` // json|text
}

type SecurityConfig struct {
	SessionTTL        Duration `yaml:"sessionTtl" json:"sessionTtl"`
	SessionIdle       Duration `yaml:"sessionIdle" json:"sessionIdle"`
	SecureCookies     bool     `yaml:"secureCookies" json:"secureCookies"`
	CookieDomain      string   `yaml:"cookieDomain" json:"cookieDomain"`
	Argon2Memory      uint32   `yaml:"argon2MemoryKiB" json:"argon2MemoryKiB"`
	Argon2Time        uint32   `yaml:"argon2Iterations" json:"argon2Iterations"`
	Argon2Threads     uint8    `yaml:"argon2Threads" json:"argon2Threads"`
	LoginMaxAttempts  int      `yaml:"loginMaxAttempts" json:"loginMaxAttempts"`
	LoginLockout      Duration `yaml:"loginLockout" json:"loginLockout"`
	TokenMaxTTL       Duration `yaml:"tokenMaxTtl" json:"tokenMaxTtl"`
	PasswordMinLength int      `yaml:"passwordMinLength" json:"passwordMinLength"`
	ResetTokenTTL     Duration `yaml:"resetTokenTtl" json:"resetTokenTtl"`
	Registration      bool     `yaml:"registration" json:"registration"`
	// RegistrationTenant is the tenant (id or name) receiving self-registered users.
	RegistrationTenant string    `yaml:"registrationTenant" json:"registrationTenant"`
	SetupToken         SecretRef `yaml:"setupToken" json:"setupToken"`
	AllowedOrigins     []string  `yaml:"allowedOrigins" json:"allowedOrigins"`
	TOTPEnforce        bool      `yaml:"totpEnforce" json:"totpEnforce"`
}

type OIDCConfig struct {
	Enabled      bool      `yaml:"enabled" json:"enabled"`
	Issuer       string    `yaml:"issuer" json:"issuer"`
	ClientID     string    `yaml:"clientId" json:"clientId"`
	ClientSecret SecretRef `yaml:"clientSecret" json:"clientSecret"`
	RedirectURL  string    `yaml:"redirectUrl" json:"redirectUrl"`
	Scopes       []string  `yaml:"scopes" json:"scopes"`
	Force        bool      `yaml:"force" json:"force"`
	AutoRegister bool      `yaml:"autoRegister" json:"autoRegister"`
	LinkByEmail  bool      `yaml:"linkByEmail" json:"linkByEmail"`
	AdminGroup   string    `yaml:"adminGroup" json:"adminGroup"`
	// GroupsClaim names the ID-token claim holding group names (upstream openid.groupsClaimName).
	GroupsClaim   string `yaml:"groupsClaim" json:"groupsClaim"`
	AllowGroup    string `yaml:"allowGroup" json:"allowGroup"`
	DefaultTenant string `yaml:"defaultTenant" json:"defaultTenant"`
}

type OutboxConfig struct {
	Workers        int      `yaml:"workers" json:"workers"`
	BatchSize      int      `yaml:"batchSize" json:"batchSize"`
	LeaseTTL       Duration `yaml:"leaseTtl" json:"leaseTtl"`
	PollInterval   Duration `yaml:"pollInterval" json:"pollInterval"`
	MaxAttempts    int      `yaml:"maxAttempts" json:"maxAttempts"`
	MaxBackoff     Duration `yaml:"maxBackoff" json:"maxBackoff"`
	Retention      Duration `yaml:"retention" json:"retention"`
	EventBusBuffer int      `yaml:"eventBusBuffer" json:"eventBusBuffer"`
}

// EgressConfig restricts outbound HTTP (SSRF / DNS-rebinding guard).
type EgressConfig struct {
	AllowPrivate     bool     `yaml:"allowPrivate" json:"allowPrivate"`
	AllowHosts       []string `yaml:"allowHosts" json:"allowHosts"`
	DenyHosts        []string `yaml:"denyHosts" json:"denyHosts"`
	Timeout          Duration `yaml:"timeout" json:"timeout"`
	MaxResponseBytes int64    `yaml:"maxResponseBytes" json:"maxResponseBytes"`
}

type GeocoderConfig struct {
	Enabled         bool      `yaml:"enabled" json:"enabled"`
	Provider        string    `yaml:"provider" json:"provider"` // nominatim|google|opencage|locationiq|custom
	URL             string    `yaml:"url" json:"url"`
	Key             SecretRef `yaml:"key" json:"key"`
	Language        string    `yaml:"language" json:"language"`
	Format          string    `yaml:"format" json:"format"`
	RateLimit       float64   `yaml:"rateLimit" json:"rateLimit"` // requests per second
	CacheSize       int       `yaml:"cacheSize" json:"cacheSize"`
	CacheTTL        Duration  `yaml:"cacheTtl" json:"cacheTtl"`
	Timeout         Duration  `yaml:"timeout" json:"timeout"`
	OnRequest       bool      `yaml:"onRequest" json:"onRequest"`
	IgnorePositions bool      `yaml:"ignorePositions" json:"ignorePositions"`
	ProcessInvalid  bool      `yaml:"processInvalidPositions" json:"processInvalidPositions"`
	ReuseDistance   float64   `yaml:"reuseDistance" json:"reuseDistance"`
	// CachePrecision is the number of decimal places coordinates are rounded to for caching.
	CachePrecision int `yaml:"cachePrecision" json:"cachePrecision"`
}

type GeolocationConfig struct {
	Enabled        bool      `yaml:"enabled" json:"enabled"`
	Provider       string    `yaml:"provider" json:"provider"` // google|unwired|opencellid|mls
	URL            string    `yaml:"url" json:"url"`
	Key            SecretRef `yaml:"key" json:"key"`
	ProcessInvalid bool      `yaml:"processInvalidPositions" json:"processInvalidPositions"`
	Reuse          bool      `yaml:"reuse" json:"reuse"`
	Timeout        Duration  `yaml:"timeout" json:"timeout"`
	RequireWifi    bool      `yaml:"requireWifi" json:"requireWifi"`
	RateLimit      float64   `yaml:"rateLimit" json:"rateLimit"` // requests per second, 0 = unlimited
}

type MapMatchingConfig struct {
	Enabled  bool      `yaml:"enabled" json:"enabled"`
	Provider string    `yaml:"provider" json:"provider"` // osrm
	URL      string    `yaml:"url" json:"url"`
	Key      SecretRef `yaml:"key" json:"key"`
	Timeout  Duration  `yaml:"timeout" json:"timeout"`
}

type NotificationsConfig struct {
	Channels        []string       `yaml:"channels" json:"channels"`
	MaxAttempts     int            `yaml:"maxAttempts" json:"maxAttempts"`
	SMTP            SMTPConfig     `yaml:"smtp" json:"smtp"`
	Telegram        TelegramConfig `yaml:"telegram" json:"telegram"`
	SMS             SMSConfig      `yaml:"sms" json:"sms"`
	WebPush         WebPushConfig  `yaml:"webPush" json:"webPush"`
	Webhook         WebhookConfig  `yaml:"webhook" json:"webhook"`
	DefaultLanguage string         `yaml:"defaultLanguage" json:"defaultLanguage"`
}

type SMTPConfig struct {
	Host     string    `yaml:"host" json:"host"`
	Port     int       `yaml:"port" json:"port"`
	Username string    `yaml:"username" json:"username"`
	Password SecretRef `yaml:"password" json:"password"`
	From     string    `yaml:"from" json:"from"`
	FromName string    `yaml:"fromName" json:"fromName"`
	StartTLS bool      `yaml:"startTls" json:"startTls"`
	TLS      bool      `yaml:"tls" json:"tls"`
}

type TelegramConfig struct {
	Token        SecretRef `yaml:"token" json:"token"`
	ChatID       string    `yaml:"chatId" json:"chatId"`
	APIURL       string    `yaml:"apiUrl" json:"apiUrl"`
	SendLocation bool      `yaml:"sendLocation" json:"sendLocation"`
}

// SMSConfig drives a generic HTTP SMS gateway (upstream sms.http.* family).
type SMSConfig struct {
	URL           string    `yaml:"url" json:"url"`
	Method        string    `yaml:"method" json:"method"`
	Authorization SecretRef `yaml:"authorization" json:"authorization"`
	Template      string    `yaml:"template" json:"template"`
	ContentType   string    `yaml:"contentType" json:"contentType"`
}

type WebPushConfig struct {
	VAPIDPublicKey  string    `yaml:"vapidPublicKey" json:"vapidPublicKey"`
	VAPIDPrivateKey SecretRef `yaml:"vapidPrivateKey" json:"vapidPrivateKey"`
	Subject         string    `yaml:"subject" json:"subject"`
}

type WebhookConfig struct {
	SigningSecret SecretRef `yaml:"signingSecret" json:"signingSecret"`
}

type CommandsConfig struct {
	DefaultTimeout       Duration `yaml:"defaultTimeout" json:"defaultTimeout"`
	QueueExpiry          Duration `yaml:"queueExpiry" json:"queueExpiry"`
	MaxRetries           int      `yaml:"maxRetries" json:"maxRetries"`
	RiskyRequireApproval bool     `yaml:"riskyRequireApproval" json:"riskyRequireApproval"`
	SafeMaxSpeed         float64  `yaml:"safeMaxSpeed" json:"safeMaxSpeed"` // m/s
	SafeMaxPositionAge   Duration `yaml:"safeMaxPositionAge" json:"safeMaxPositionAge"`
}

type MediaConfig struct {
	Storage          string    `yaml:"storage" json:"storage"` // local|s3
	Path             string    `yaml:"path" json:"path"`
	MaxFileBytes     int64     `yaml:"maxFileBytes" json:"maxFileBytes"`
	TenantQuotaBytes int64     `yaml:"tenantQuotaBytes" json:"tenantQuotaBytes"`
	RetentionDays    int       `yaml:"retentionDays" json:"retentionDays"`
	S3Endpoint       string    `yaml:"s3Endpoint" json:"s3Endpoint"`
	S3Bucket         string    `yaml:"s3Bucket" json:"s3Bucket"`
	S3Region         string    `yaml:"s3Region" json:"s3Region"`
	S3AccessKey      SecretRef `yaml:"s3AccessKey" json:"s3AccessKey"`
	S3SecretKey      SecretRef `yaml:"s3SecretKey" json:"s3SecretKey"`
	S3UseSSL         bool      `yaml:"s3UseSsl" json:"s3UseSsl"`
}

type ReportsConfig struct {
	MaxRange      Duration `yaml:"maxRange" json:"maxRange"`
	MaxRows       int      `yaml:"maxRows" json:"maxRows"`
	SyncRowLimit  int      `yaml:"syncRowLimit" json:"syncRowLimit"`
	FileRetention Duration `yaml:"fileRetention" json:"fileRetention"`
}

type BackupConfig struct {
	Path          string    `yaml:"path" json:"path"`
	Passphrase    SecretRef `yaml:"passphrase" json:"passphrase"`
	Schedule      Duration  `yaml:"schedule" json:"schedule"`
	Keep          int       `yaml:"keep" json:"keep"`
	PgDumpPath    string    `yaml:"pgDumpPath" json:"pgDumpPath"`
	PgRestorePath string    `yaml:"pgRestorePath" json:"pgRestorePath"`
	PsqlPath      string    `yaml:"psqlPath" json:"psqlPath"`
}

// LocationConfig mirrors upstream location.* (HemisphereHandler).
type LocationConfig struct {
	LatitudeHemisphere  string `yaml:"latitudeHemisphere" json:"latitudeHemisphere"`   // N|S
	LongitudeHemisphere string `yaml:"longitudeHemisphere" json:"longitudeHemisphere"` // E|W
}

type SharingConfig struct {
	Enabled    bool     `yaml:"enabled" json:"enabled"`
	DefaultTTL Duration `yaml:"defaultTtl" json:"defaultTtl"`
	MaxTTL     Duration `yaml:"maxTtl" json:"maxTtl"`
	RateLimit  float64  `yaml:"rateLimit" json:"rateLimit"`
}

type MapConfig struct {
	DefaultLatitude  float64 `yaml:"defaultLatitude" json:"defaultLatitude"`
	DefaultLongitude float64 `yaml:"defaultLongitude" json:"defaultLongitude"`
	DefaultZoom      float64 `yaml:"defaultZoom" json:"defaultZoom"`
	StyleURL         string  `yaml:"styleUrl" json:"styleUrl"`
	TileURL          string  `yaml:"tileUrl" json:"tileUrl"`
	Attribution      string  `yaml:"attribution" json:"attribution"`
	// DefaultBasemap is the basemap id selected for users without a preference.
	DefaultBasemap string `yaml:"defaultBasemap" json:"defaultBasemap"`
	// Basemaps is the catalogue of selectable base maps (key-less providers by
	// default). Each entry's origins are added to the UI Content-Security-Policy.
	// An explicit empty list (or disabled entries) removes them: with tileUrl
	// pointing at a local tile server nothing is loaded from the internet.
	Basemaps []Basemap `yaml:"basemaps" json:"basemaps"`
	// Clustering groups nearby vehicle markers on the live map (admin setting
	// map.clustering overrides it).
	Clustering bool `yaml:"clustering" json:"clustering"`
}

// AssistantConfig configures the optional in-app AI assistant (ADR-015).
// Disabled by default: enabling it sends the question and the fleet data the
// assistant's read-only tools return to the configured provider.
type AssistantConfig struct {
	Enabled         bool                `yaml:"enabled" json:"enabled"`
	DefaultProvider string              `yaml:"defaultProvider" json:"defaultProvider"`
	Providers       []AssistantProvider `yaml:"providers" json:"providers"`
	// MaxToolCalls bounds tool-use iterations per user message.
	MaxToolCalls int `yaml:"maxToolCalls" json:"maxToolCalls"`
	// RequestsPerMinute is the per-user rate limit.
	RequestsPerMinute float64 `yaml:"requestsPerMinute" json:"requestsPerMinute"`
	// RetentionDays deletes stored conversations after this many days (0 = keep).
	RetentionDays int `yaml:"retentionDays" json:"retentionDays"`
	// Timeout bounds one provider request.
	Timeout Duration `yaml:"timeout" json:"timeout"`
	// Instructions are appended to the built-in system prompt (operator policy).
	Instructions string `yaml:"instructions" json:"instructions"`
}

// AssistantProvider is one model endpoint the assistant can use.
type AssistantProvider struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Type is anthropic (official Anthropic SDK) or openai (OpenAI-compatible
	// Chat Completions: OpenAI incl. Codex models, OpenRouter, Gemini's
	// OpenAI endpoint, Ollama, vLLM, LM Studio...).
	Type    string    `yaml:"type" json:"type"`
	Model   string    `yaml:"model" json:"model"`
	BaseURL string    `yaml:"baseUrl" json:"baseUrl"`
	APIKey  SecretRef `yaml:"apiKey" json:"apiKey"`
	// MaxTokens caps one response; Effort (anthropic: low|medium|high|xhigh|max).
	MaxTokens int    `yaml:"maxTokens" json:"maxTokens"`
	Effort    string `yaml:"effort" json:"effort"`
}

// Basemap is one selectable base map.
type Basemap struct {
	ID          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Type        string `yaml:"type" json:"type"` // raster (XYZ template) | vector (MapLibre style URL)
	URL         string `yaml:"url" json:"url"`
	Attribution string `yaml:"attribution" json:"attribution"`
	MaxZoom     int    `yaml:"maxZoom" json:"maxZoom"`
	// Dark marks dark styles (the UI pairs them with dark marker outlines).
	Dark bool `yaml:"dark" json:"dark"`
	// Preview is a CSS colour used for the picker swatch.
	Preview string `yaml:"preview" json:"preview"`
	// Origins lists extra origins the style loads from (vector sources,
	// glyphs, sprites) for the CSP; the URL's own origin is always included.
	Origins  []string `yaml:"origins" json:"origins"`
	Disabled bool     `yaml:"disabled" json:"disabled"`
}

// DefaultBasemaps is the built-in, API-key-free catalogue.
func DefaultBasemaps() []Basemap {
	// ids are stable identifiers stored in user preferences; providers behind
	// them may change (CARTO raster tiles started requiring an API key).
	const ofm = "© OpenStreetMap contributors · OpenFreeMap · OpenMapTiles"
	return []Basemap{
		{ID: "osm", Name: "Standard", Type: "raster", URL: "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
			Attribution: "© OpenStreetMap contributors", MaxZoom: 19, Preview: "#e8e4d8"},
		{ID: "voyager", Name: "Classic", Type: "raster",
			URL:         "https://server.arcgisonline.com/ArcGIS/rest/services/World_Street_Map/MapServer/tile/{z}/{y}/{x}",
			Attribution: "Tiles © Esri — Esri, HERE, Garmin, USGS, NGA, OpenStreetMap contributors", MaxZoom: 19, Preview: "#f4f1e6"},
		{ID: "positron", Name: "Light", Type: "vector", URL: "https://tiles.openfreemap.org/styles/positron",
			Attribution: ofm, MaxZoom: 20, Preview: "#fafaf8"},
		{ID: "dark", Name: "Dark", Type: "vector", URL: "https://tiles.openfreemap.org/styles/dark",
			Attribution: ofm, MaxZoom: 20, Dark: true, Preview: "#262626"},
		{ID: "liberty", Name: "Liberty 3D", Type: "vector", URL: "https://tiles.openfreemap.org/styles/liberty",
			Attribution: ofm, MaxZoom: 20, Preview: "#f8f4f0"},
		{ID: "bright", Name: "Bright", Type: "vector", URL: "https://tiles.openfreemap.org/styles/bright",
			Attribution: ofm, MaxZoom: 20, Preview: "#f0e9d9"},
		{ID: "vivid", Name: "Vivid navigation", Type: "vector", URL: "/map-styles/vivid.json",
			Attribution: ofm, MaxZoom: 20, Preview: "#5ec8f2", Origins: []string{"https://tiles.openfreemap.org"}},
		{ID: "satellite", Name: "Satellite", Type: "raster",
			URL:         "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
			Attribution: "Imagery © Esri, Maxar, Earthstar Geographics", MaxZoom: 19, Dark: true, Preview: "#3d4b2f"},
		{ID: "topo", Name: "Topographic", Type: "raster", URL: "https://tile.opentopomap.org/{z}/{x}/{y}.png",
			Attribution: "© OpenStreetMap contributors, SRTM · © OpenTopoMap (CC-BY-SA)", MaxZoom: 17, Preview: "#d9e4c4"},
	}
}

// Standard secret variables. Every built-in secret defaults to its
// TRACKCORE_* environment variable (the same references as
// config/config.example.yaml), so setting the variable in .env is enough
// even when config.yaml has no block for it. An unset or empty variable
// means "not configured". Assistant provider keys are per provider entry
// (assistant.providers[].apiKey) and have no default.
const (
	EnvSetupToken       = "TRACKCORE_SETUP_TOKEN"
	EnvOIDCClientSecret = "TRACKCORE_OIDC_CLIENT_SECRET"
	EnvGeocoderKey      = "TRACKCORE_GEOCODER_KEY"
	EnvGeolocationKey   = "TRACKCORE_GEOLOCATION_KEY"
	EnvMapMatchingKey   = "TRACKCORE_MAPMATCHING_KEY"
	EnvSMTPPassword     = "TRACKCORE_SMTP_PASSWORD"
	EnvTelegramToken    = "TRACKCORE_TELEGRAM_TOKEN"
	EnvSMSAuthorization = "TRACKCORE_SMS_AUTHORIZATION"
	EnvVAPIDPrivateKey  = "TRACKCORE_VAPID_PRIVATE_KEY"
	EnvWebhookSigning   = "TRACKCORE_WEBHOOK_SIGNING_SECRET"
	EnvS3AccessKey      = "TRACKCORE_S3_ACCESS_KEY"
	EnvS3SecretKey      = "TRACKCORE_S3_SECRET_KEY"
	EnvBackupPassphrase = "TRACKCORE_BACKUP_PASSPHRASE"
	EnvMetricsToken     = "TRACKCORE_METRICS_TOKEN"
)

func envRef(name string) SecretRef { return SecretRef{Env: name} }

// Default returns a configuration with safe defaults applied.
func Default() Config {
	c := defaults()
	c.Security.SetupToken = envRef(EnvSetupToken)
	c.OIDC.ClientSecret = envRef(EnvOIDCClientSecret)
	c.Geocoder.Key = envRef(EnvGeocoderKey)
	c.Geolocation.Key = envRef(EnvGeolocationKey)
	c.MapMatching.Key = envRef(EnvMapMatchingKey)
	c.Notifications.SMTP.Password = envRef(EnvSMTPPassword)
	c.Notifications.Telegram.Token = envRef(EnvTelegramToken)
	c.Notifications.SMS.Authorization = envRef(EnvSMSAuthorization)
	c.Notifications.WebPush.VAPIDPrivateKey = envRef(EnvVAPIDPrivateKey)
	c.Notifications.Webhook.SigningSecret = envRef(EnvWebhookSigning)
	c.Media.S3AccessKey = envRef(EnvS3AccessKey)
	c.Media.S3SecretKey = envRef(EnvS3SecretKey)
	c.Backup.Passphrase = envRef(EnvBackupPassphrase)
	c.Metrics.Token = envRef(EnvMetricsToken)
	return c
}

func defaults() Config {
	return Config{
		Server: ServerConfig{Host: "0.0.0.0", Port: 8082, DataDir: "./data",
			ShutdownTimeout: Duration{20 * time.Second}, ReadTimeout: Duration{30 * time.Second},
			WriteTimeout: Duration{60 * time.Second}, MaxBodyBytes: 2 << 20, EnableTraccarAPI: true},
		Database: DatabaseConfig{Driver: "postgres", DSNEnv: "TRACKCORE_DATABASE_URL", MaxConns: 30, MinConns: 2,
			ConnMaxLifetime: Duration{time.Hour}, StatementTimeout: Duration{60 * time.Second}, AutoMigrate: true},
		Tracking: TrackingConfig{RetentionDays: 30, RegisterUnknownRegex: `\w{3,15}`, OfflineTimeout: Duration{10 * time.Minute},
			InactiveTimeout: Duration{7 * 24 * time.Hour}, WSBatchInterval: Duration{250 * time.Millisecond},
			WSRevalidateEvery: Duration{60 * time.Second}, MaxQueryRange: Duration{31 * 24 * time.Hour},
			MaxPageSize: 5000, InvalidFixPolicy: "store", IgnitionHours: true},
		Protocols: map[string]ProtocolConfig{},
		Gateway: GatewayConfig{MaxConnections: 20000, MaxConnectionsPerIP: 200, MaxFrameBytes: 64 << 10,
			ReadBufferBytes: 128 << 10, IdleTimeout: Duration{10 * time.Minute}, WriteTimeout: Duration{10 * time.Second},
			IdentifyTimeout: Duration{2 * time.Minute}, FrameTimeout: Duration{2 * time.Minute}, UDPPeerTTL: Duration{5 * time.Minute}, UDPMaxPeers: 50000,
			IngestWorkers: 8, IngestQueue: 10000, UnknownRateLimit: 1, QuarantineAfter: 20,
			QuarantineDuration: Duration{15 * time.Minute}, CapturePackets: true, CaptureRetention: Duration{24 * time.Hour},
			CaptureMaxBytes: 1024, DrainTimeout: Duration{10 * time.Second}},
		Filter: FilterConfig{Enable: true, Invalid: false, Zero: true, Duplicate: true, Future: Duration{24 * time.Hour}},
		Events: EventsConfig{OverspeedMinDuration: Duration{0}, OverspeedHysteresis: 0, OverspeedThresholdMultiplier: 1,
			MotionSpeedThreshold: 0.5, FuelDropThreshold: 5, FuelIncreaseThreshold: 5, GeofenceHysteresis: 20,
			DedupWindow: Duration{5 * time.Minute}},
		Trips: TripsConfig{MinimalTripDuration: Duration{5 * time.Minute}, MinimalTripDistance: 500,
			MinimalParkingDuration: Duration{5 * time.Minute}, MinimalNoDataDuration: Duration{60 * time.Minute},
			SpeedThreshold: 0.5, NewLogic: true, MinDistance: 200, MinDuration: Duration{180 * time.Second}, StopGap: Duration{time.Hour}},
		Logging: LoggingConfig{Level: "info", Format: "json"},
		Security: SecurityConfig{SessionTTL: Duration{30 * 24 * time.Hour}, SessionIdle: Duration{7 * 24 * time.Hour},
			SecureCookies: true, Argon2Memory: 64 * 1024, Argon2Time: 3, Argon2Threads: 2, LoginMaxAttempts: 10,
			LoginLockout: Duration{15 * time.Minute}, TokenMaxTTL: Duration{365 * 24 * time.Hour}, PasswordMinLength: 10,
			ResetTokenTTL: Duration{time.Hour}},
		OIDC: OIDCConfig{Scopes: []string{"openid", "profile", "email"}, GroupsClaim: "groups"},
		Outbox: OutboxConfig{Workers: 8, BatchSize: 500, LeaseTTL: Duration{60 * time.Second}, PollInterval: Duration{500 * time.Millisecond},
			MaxAttempts: 12, MaxBackoff: Duration{10 * time.Minute}, Retention: Duration{72 * time.Hour}, EventBusBuffer: 1024},
		Egress: EgressConfig{Timeout: Duration{10 * time.Second}, MaxResponseBytes: 4 << 20},
		Geocoder: GeocoderConfig{Provider: "nominatim", URL: "https://nominatim.openstreetmap.org/reverse", RateLimit: 1,
			CacheSize: 10000, CacheTTL: Duration{30 * 24 * time.Hour}, Timeout: Duration{5 * time.Second}, Language: "en", CachePrecision: 4},
		Geolocation: GeolocationConfig{Provider: "mls", Timeout: Duration{5 * time.Second}},
		MapMatching: MapMatchingConfig{Provider: "osrm", Timeout: Duration{10 * time.Second}},
		Notifications: NotificationsConfig{Channels: []string{"web", "mail", "sms", "telegram", "webhook", "push"},
			MaxAttempts: 8, DefaultLanguage: "en", SMTP: SMTPConfig{Port: 587, StartTLS: true},
			Telegram: TelegramConfig{APIURL: "https://api.telegram.org"}, SMS: SMSConfig{Method: "POST", ContentType: "application/json"}},
		Commands: CommandsConfig{DefaultTimeout: Duration{60 * time.Second}, QueueExpiry: Duration{24 * time.Hour}, MaxRetries: 2,
			RiskyRequireApproval: true, SafeMaxSpeed: 1.5, SafeMaxPositionAge: Duration{2 * time.Minute}},
		Media:     MediaConfig{Storage: "local", Path: "./data/media", MaxFileBytes: 20 << 20, TenantQuotaBytes: 5 << 30, RetentionDays: 90},
		Reports:   ReportsConfig{MaxRange: Duration{93 * 24 * time.Hour}, MaxRows: 1_000_000, SyncRowLimit: 20000, FileRetention: Duration{7 * 24 * time.Hour}},
		Backup:    BackupConfig{Path: "./data/backups", Keep: 7, PgDumpPath: "pg_dump", PgRestorePath: "pg_restore", PsqlPath: "psql"},
		Sharing:   SharingConfig{Enabled: true, DefaultTTL: Duration{24 * time.Hour}, MaxTTL: Duration{30 * 24 * time.Hour}, RateLimit: 2},
		Modules:   map[string]bool{},
		Assistant: AssistantConfig{MaxToolCalls: 8, RequestsPerMinute: 6, RetentionDays: 90, Timeout: Duration{120 * time.Second}},
		Map: MapConfig{DefaultLatitude: -6.2, DefaultLongitude: 106.8167, DefaultZoom: 11,
			TileURL: "https://tile.openstreetmap.org/{z}/{x}/{y}.png", Attribution: "© OpenStreetMap contributors",
			DefaultBasemap: "osm", Basemaps: DefaultBasemaps(), Clustering: true},
	}
}

// Load reads YAML from path (optional; empty path = defaults only), resolves
// secrets and environment overrides and validates the result.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read config: %w", err)
		}
		if err := Parse(b, &cfg); err != nil {
			return cfg, err
		}
	}
	applyEnv(&cfg)
	if err := cfg.resolveSecrets(); err != nil {
		return cfg, err
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Parse decodes YAML strictly (unknown keys rejected) on top of cfg.
func Parse(b []byte, cfg *Config) error {
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && err.Error() != "EOF" {
		return fmt.Errorf("parse config: %w", err)
	}
	return nil
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("TRACKCORE_SERVER_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.Server.Port = p
		}
	}
	if v := os.Getenv("TRACKCORE_SERVER_HOST"); v != "" {
		cfg.Server.Host = v
	}
	if v := os.Getenv("TRACKCORE_DATA_DIR"); v != "" {
		cfg.Server.DataDir = v
	}
	if v := os.Getenv("TRACKCORE_PUBLIC_URL"); v != "" {
		cfg.Server.PublicURL = v
	}
	if v := os.Getenv("TRACKCORE_LOG_LEVEL"); v != "" {
		cfg.Logging.Level = v
	}
	if v := os.Getenv("TRACKCORE_SECURE_COOKIES"); v != "" {
		cfg.Security.SecureCookies = v == "true" || v == "1"
	}
	if cfg.Database.DSN == "" && cfg.Database.DSNFile != "" {
		if b, err := os.ReadFile(cfg.Database.DSNFile); err == nil {
			cfg.Database.DSN = Secret(strings.TrimSpace(string(b)))
		}
	}
	if cfg.Database.MigrateDSN == "" && cfg.Database.MigrateDSNFile != "" {
		if b, err := os.ReadFile(cfg.Database.MigrateDSNFile); err == nil {
			cfg.Database.MigrateDSN = Secret(strings.TrimSpace(string(b)))
		}
	}
	if cfg.Database.DSN == "" && cfg.Database.DSNEnv != "" {
		cfg.Database.DSN = Secret(os.Getenv(cfg.Database.DSNEnv))
	}
	if cfg.Database.MigrateDSN == "" && cfg.Database.MigrateDSNEnv != "" {
		cfg.Database.MigrateDSN = Secret(os.Getenv(cfg.Database.MigrateDSNEnv))
	}
	if cfg.Database.MigrateDSN == "" {
		cfg.Database.MigrateDSN = cfg.Database.DSN
	}
}

func (c *Config) resolveSecrets() error {
	refs := []*SecretRef{&c.Security.SetupToken, &c.OIDC.ClientSecret, &c.Geocoder.Key, &c.Geolocation.Key, &c.MapMatching.Key,
		&c.Notifications.SMTP.Password, &c.Notifications.Telegram.Token, &c.Notifications.SMS.Authorization,
		&c.Notifications.WebPush.VAPIDPrivateKey, &c.Notifications.Webhook.SigningSecret,
		&c.Media.S3AccessKey, &c.Media.S3SecretKey, &c.Backup.Passphrase, &c.Metrics.Token}
	for i := range c.Assistant.Providers {
		refs = append(refs, &c.Assistant.Providers[i].APIKey)
	}
	for _, r := range refs {
		if err := r.Resolve(); err != nil {
			return err
		}
	}
	return nil
}

// ValidationError aggregates configuration problems.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "invalid configuration: " + strings.Join(e.Problems, "; ")
}

// Validate checks ranges, enums and port conflicts.
func (c *Config) Validate() error {
	var p []string
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		p = append(p, "server.port must be 1-65535")
	}
	if c.Database.Driver != "postgres" {
		p = append(p, "database.driver must be postgres (sqlite deferred by ADR-007)")
	}
	if c.Tracking.RetentionDays < 0 {
		p = append(p, "tracking.retentionDays must be >= 0 (0 = keep forever)")
	}
	if _, err := regexp.Compile(c.Tracking.RegisterUnknownRegex); err != nil {
		p = append(p, "tracking.registerUnknownRegex is not a valid RE2 expression: "+err.Error())
	}
	switch c.Tracking.InvalidFixPolicy {
	case "store", "reject", "useLast":
	default:
		p = append(p, "tracking.invalidFixPolicy must be store|reject|useLast")
	}
	switch strings.ToLower(c.Logging.Level) {
	case "debug", "info", "warn", "error":
	default:
		p = append(p, "logging.level must be debug|info|warn|error")
	}
	if c.Security.PasswordMinLength < 8 {
		p = append(p, "security.passwordMinLength must be >= 8")
	}
	if c.Security.Argon2Memory < 19*1024 || c.Security.Argon2Time < 1 || c.Security.Argon2Threads < 1 {
		p = append(p, "security.argon2 parameters below OWASP minimum (19 MiB, t=1, p=1)")
	}
	if c.Gateway.MaxFrameBytes <= 0 || c.Gateway.MaxFrameBytes > 16<<20 {
		p = append(p, "gateway.maxFrameBytes must be 1..16MiB")
	}
	if c.Gateway.ReadBufferBytes < c.Gateway.MaxFrameBytes {
		p = append(p, "gateway.readBufferBytes must be >= gateway.maxFrameBytes")
	}
	if c.OIDC.Enabled && (c.OIDC.Issuer == "" || c.OIDC.ClientID == "" || c.OIDC.RedirectURL == "") {
		p = append(p, "oidc.issuer, oidc.clientId and oidc.redirectUrl are required when oidc.enabled")
	}
	switch c.Media.Storage {
	case "local", "s3":
	default:
		p = append(p, "media.storage must be local|s3")
	}
	if c.Media.Storage == "s3" && (c.Media.S3Endpoint == "" || c.Media.S3Bucket == "") {
		p = append(p, "media.s3Endpoint and media.s3Bucket required for s3 storage")
	}
	for _, s := range c.Metrics.AllowedCIDRs {
		if _, err := netip.ParsePrefix(s); err != nil {
			if _, err := netip.ParseAddr(s); err != nil {
				p = append(p, fmt.Sprintf("metrics.allowedCidrs: %q is not a CIDR or IP address", s))
			}
		}
	}
	ports := map[int]string{c.Server.Port: "server"}
	names := make([]string, 0, len(c.Protocols))
	for n := range c.Protocols {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		pc := c.Protocols[name]
		if !pc.Enabled {
			continue
		}
		if pc.Port <= 0 || pc.Port > 65535 {
			p = append(p, fmt.Sprintf("protocols.%s.port must be 1-65535", name))
			continue
		}
		if other, ok := ports[pc.Port]; ok {
			p = append(p, fmt.Sprintf("port conflict: protocols.%s.port %d already used by %s", name, pc.Port, other))
		}
		ports[pc.Port] = "protocols." + name
	}
	if c.Assistant.Enabled {
		ids := map[string]bool{}
		for i, ap := range c.Assistant.Providers {
			f := fmt.Sprintf("assistant.providers[%d]", i)
			if ap.ID == "" || ids[ap.ID] {
				p = append(p, f+".id must be set and unique")
			}
			ids[ap.ID] = true
			if ap.Type != "anthropic" && ap.Type != "openai" {
				p = append(p, f+".type must be anthropic|openai")
			}
			if ap.Model == "" {
				p = append(p, f+".model is required")
			}
			if ap.Type == "openai" && ap.BaseURL == "" {
				p = append(p, f+".baseUrl is required for openai-compatible providers")
			}
		}
		if len(c.Assistant.Providers) == 0 {
			p = append(p, "assistant.providers must not be empty when assistant.enabled")
		} else if c.Assistant.DefaultProvider != "" && !ids[c.Assistant.DefaultProvider] {
			p = append(p, "assistant.defaultProvider must name a configured provider")
		}
	}
	if len(p) > 0 {
		return &ValidationError{Problems: p}
	}
	return nil
}

// Redacted returns a deep copy whose secrets are guaranteed masked when
// serialised. Secret types already mask themselves; this also masks DSNs.
func (c Config) Redacted() Config {
	cp := c
	if cp.Database.DSN != "" {
		cp.Database.DSN = "[REDACTED]"
	}
	if cp.Database.MigrateDSN != "" {
		cp.Database.MigrateDSN = "[REDACTED]"
	}
	maskRefs(reflect.ValueOf(&cp).Elem())
	return cp
}

func maskRefs(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(SecretRef{}) {
			ref := v.Addr().Interface().(*SecretRef)
			if ref.Value != "" {
				ref.Value = "[REDACTED]"
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				maskRefs(v.Field(i))
			}
		}
	case reflect.Slice:
		// copy the backing array first so masking never mutates the original config
		if v.Len() > 0 && v.CanSet() {
			cp := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(cp, v)
			v.Set(cp)
			for i := 0; i < v.Len(); i++ {
				maskRefs(v.Index(i))
			}
		}
	}
}

// ErrNoDSN is returned when the database DSN cannot be resolved.
var ErrNoDSN = errors.New("database DSN not configured: set " + "TRACKCORE_DATABASE_URL or database.dsn")
