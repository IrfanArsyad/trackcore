package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	// Embedded IANA database so timezone settings validate in minimal images.
	_ "time/tzdata"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// SettingType is the value type of a server setting.
type SettingType string

// Setting value types.
const (
	TypeString     SettingType = "string"
	TypeBool       SettingType = "bool"
	TypeInt        SettingType = "int"
	TypeNumber     SettingType = "number"
	TypeEnum       SettingType = "enum"
	TypeObject     SettingType = "object"
	TypeStringList SettingType = "stringList"
)

// Setting scopes: public values may be exposed unauthenticated (server info).
const (
	ScopePublic = "public"
	ScopeAdmin  = "admin"
)

// SettingDef is one entry of the typed settings schema.
type SettingDef struct {
	Key         string      `json:"key"`
	Type        SettingType `json:"type"`
	Group       string      `json:"group"`
	Description string      `json:"description"`
	Scope       string      `json:"scope"`
	Default     any         `json:"default"`
	Enum        []string    `json:"enum,omitempty"`
	Min         *float64    `json:"min,omitempty"`
	Max         *float64    `json:"max,omitempty"`
	MaxLength   int         `json:"maxLength,omitempty"`
	MaxItems    int         `json:"maxItems,omitempty"`
	MaxBytes    int         `json:"maxBytes,omitempty"`
	// Format refines strings: url, proxyUrl (credentials allowed), timezone,
	// language, uuid, multiline, json (string or JSON object accepted).
	Format string `json:"format,omitempty"`
	// Secret values are write-only: never returned by the admin API (GET
	// shows SecretSetMarker or ""), redacted in audit details, and a PUT of
	// SecretSetMarker keeps the stored value. contracts.Settings.Get/All
	// return the real value to server-side modules.
	Secret bool `json:"secret,omitempty"`
}

// SecretSetMarker is shown instead of a configured secret value.
const SecretSetMarker = "set"

// auditRedacted replaces secret values in audit details.
const auditRedacted = "[REDACTED]"

func fp(v float64) *float64 { return &v }

// Upstream unit and format vocabularies (traccar-web preferences / Server model).
var (
	speedUnits       = []string{"kn", "kmh", "mph"}
	distanceUnits    = []string{"km", "mi", "nmi"}
	volumeUnits      = []string{"ltr", "usGal", "impGal"}
	coordinateFormat = []string{"dd", "ddm", "dms"}
	themes           = []string{"system", "light", "dark"}
	dateFormats      = []string{"YYYY-MM-DD", "DD/MM/YYYY", "MM/DD/YYYY", "DD.MM.YYYY"}
	roles            = []string{"viewer", "operator", "manager"}
	geocoders        = []string{"nominatim", "google", "opencage", "locationiq", "custom"}
	firebaseModes    = []string{"", "data", "direct"}
)

// notifierSchema lists the notifier settings read at send time by the
// notifications module (internal/modules/notifications: SettingKeys and
// WIRING.md). Key names mirror upstream Traccar v6.17.0 (Apache-2.0)
// src/main/java/org/traccar/config/Keys.java@45ae7321 (notificator.*,
// sms.aws.*); *.url / *.endpoint overrides are TrackCore extensions.
// notificator.types is a comma-separated string because the notifications
// module splits the string value.
func notifierSchema() []SettingDef {
	g := "notifications"
	str := func(key, desc string, max int, format string, secret bool) SettingDef {
		return SettingDef{Key: key, Type: TypeString, Group: g, Scope: ScopeAdmin, Default: "", MaxLength: max,
			Format: format, Secret: secret, Description: desc}
	}
	return []SettingDef{
		str("notificator.types", "Additional enabled notification channels, comma separated (e.g. pushover,firebase,whatsapp,traccar,sms)", 512, "", false),
		str("notificator.pushover.token", "Pushover application token", 256, "", true),
		str("notificator.pushover.user", "Default Pushover user key (user attribute pushoverUserKey wins)", 256, "", false),
		str("notificator.pushover.url", "Pushover API URL (default https://api.pushover.net/1/messages.json)", 2048, "url", false),
		str("notificator.firebase.serviceAccount", "Firebase service-account JSON (string or object)", 64<<10, "json", true),
		{Key: "notificator.firebase.mode", Type: TypeEnum, Group: g, Scope: ScopeAdmin, Default: "", Enum: firebaseModes,
			Description: "Firebase message mode: empty (notification+data), data or direct"},
		str("notificator.firebase.url", "FCM base URL (default https://fcm.googleapis.com)", 2048, "url", false),
		str("notificator.traccar.key", "Traccar push relay key", 512, "", true),
		str("notificator.traccar.url", "Traccar push relay URL (default https://www.traccar.org/push/)", 2048, "url", false),
		str("notificator.whatsapp.token", "WhatsApp Cloud API access token", 1024, "", true),
		str("notificator.whatsapp.phoneNumberId", "WhatsApp sender phone number id", 64, "", false),
		str("notificator.whatsapp.templateName", "Approved WhatsApp message template name", 256, "", false),
		str("notificator.whatsapp.templateLanguage", "WhatsApp template language code (default en)", 35, "language", false),
		str("notificator.whatsapp.url", "Graph API base URL (default https://graph.facebook.com/v22.0)", 2048, "url", false),
		str("notificator.telegram.proxy.url", "Explicit HTTP(S)/SOCKS5 proxy for Telegram (may embed credentials)", 2048, "proxyUrl", true),
		str("sms.aws.access", "AWS access key id for SNS SMS", 128, "", false),
		str("sms.aws.secret", "AWS secret access key for SNS SMS", 256, "", true),
		str("sms.aws.region", "AWS region for SNS SMS (e.g. ap-southeast-3)", 32, "", false),
		str("sms.aws.endpoint", "SNS endpoint override (default regional AWS endpoint)", 2048, "url", false),
	}
}

// DefaultSchema returns the settings schema with defaults derived from cfg.
// Server-level flags (readonly, deviceReadonly, limitCommands, forceSettings,
// disableReports, poiLayer, overlayUrl, announcement) are ported from
// Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/model/Server.java@45ae7321.
func DefaultSchema(cfg config.Config) []SettingDef {
	geocoderProvider := cfg.Geocoder.Provider
	if geocoderProvider == "" {
		geocoderProvider = "nominatim"
	}
	geocoderLang := cfg.Geocoder.Language
	if geocoderLang == "" {
		geocoderLang = "en"
	}
	defs := []SettingDef{
		// server
		{Key: "server.name", Type: TypeString, Group: "server", Scope: ScopePublic, Default: "TrackCore", MaxLength: 100,
			Description: "Display name of this server shown on the login page and in mails"},
		{Key: "server.announcement", Type: TypeString, Group: "server", Scope: ScopePublic, Default: "", MaxLength: 2000, Format: "multiline",
			Description: "Announcement banner shown to every user (empty = none)"},
		{Key: "server.readonly", Type: TypeBool, Group: "server", Scope: ScopePublic, Default: false,
			Description: "Users other than administrators cannot modify anything"},
		{Key: "server.deviceReadonly", Type: TypeBool, Group: "server", Scope: ScopePublic, Default: false,
			Description: "Users other than administrators cannot modify devices and groups"},
		{Key: "server.limitCommands", Type: TypeBool, Group: "server", Scope: ScopePublic, Default: false,
			Description: "Users other than administrators can only send saved commands"},
		{Key: "server.disableReports", Type: TypeBool, Group: "server", Scope: ScopePublic, Default: false,
			Description: "Hide reports for users other than administrators"},
		// registration
		{Key: "registration", Type: TypeBool, Group: "registration", Scope: ScopePublic, Default: cfg.Security.Registration,
			Description: "Allow self-registration of new users"},
		{Key: "registration.defaultRole", Type: TypeEnum, Group: "registration", Scope: ScopeAdmin, Default: "operator", Enum: roles,
			Description: "Role assigned to self-registered users"},
		{Key: "registration.tenantId", Type: TypeString, Group: "registration", Scope: ScopeAdmin, Default: firstNonEmpty(cfg.Security.RegistrationTenant, cfg.OIDC.DefaultTenant), MaxLength: 36, Format: "uuid",
			Description: "Tenant receiving self-registered users (empty = first tenant)"},
		// limits
		{Key: "limits.deviceLimit", Type: TypeInt, Group: "limits", Scope: ScopeAdmin, Default: -1, Min: fp(-1), Max: fp(1_000_000),
			Description: "Default device quota for new users (-1 = unlimited)"},
		{Key: "limits.userLimit", Type: TypeInt, Group: "limits", Scope: ScopeAdmin, Default: -1, Min: fp(-1), Max: fp(1_000_000),
			Description: "Default number of users a new manager may create (-1 = unlimited)"},
		// device defaults
		{Key: "device.defaultAttributes", Type: TypeObject, Group: "devices", Scope: ScopeAdmin, Default: map[string]any{}, MaxBytes: 16 << 10,
			Description: "Server-wide default attributes inherited by every device (group and device values override)"},
		// map
		{Key: "map.defaultLatitude", Type: TypeNumber, Group: "map", Scope: ScopePublic, Default: cfg.Map.DefaultLatitude, Min: fp(-90), Max: fp(90),
			Description: "Initial map latitude"},
		{Key: "map.defaultLongitude", Type: TypeNumber, Group: "map", Scope: ScopePublic, Default: cfg.Map.DefaultLongitude, Min: fp(-180), Max: fp(180),
			Description: "Initial map longitude"},
		{Key: "map.defaultZoom", Type: TypeNumber, Group: "map", Scope: ScopePublic, Default: cfg.Map.DefaultZoom, Min: fp(0), Max: fp(22),
			Description: "Initial map zoom level"},
		{Key: "map.styleUrl", Type: TypeString, Group: "map", Scope: ScopePublic, Default: cfg.Map.StyleURL, MaxLength: 2048, Format: "url",
			Description: "MapLibre style URL (overrides tileUrl when set)"},
		{Key: "map.tileUrl", Type: TypeString, Group: "map", Scope: ScopePublic, Default: cfg.Map.TileURL, MaxLength: 2048, Format: "url",
			Description: "Raster tile URL template ({z}/{x}/{y})"},
		{Key: "map.attribution", Type: TypeString, Group: "map", Scope: ScopePublic, Default: cfg.Map.Attribution, MaxLength: 500,
			Description: "Attribution text for the base layer"},
		{Key: "map.layers", Type: TypeStringList, Group: "map", Scope: ScopePublic, Default: []string{}, MaxItems: 32, MaxLength: 64,
			Description: "Basemap ids offered in the layer switcher, in this order (ids from map.basemaps, plus \"style\"/\"tiles\" for map.styleUrl/map.tileUrl); the first is the default for users without a preference; empty = every enabled basemap"},
		{Key: "map.clustering", Type: TypeBool, Group: "map", Scope: ScopePublic, Default: cfg.Map.Clustering,
			Description: "Group nearby vehicle markers on the live map"},
		{Key: "map.overlayUrl", Type: TypeString, Group: "map", Scope: ScopePublic, Default: "", MaxLength: 2048, Format: "url",
			Description: "Optional raster overlay tile URL template"},
		{Key: "map.poiLayer", Type: TypeString, Group: "map", Scope: ScopePublic, Default: "", MaxLength: 2048, Format: "url",
			Description: "Optional KML/GeoJSON POI layer URL"},
		// geocoder overrides
		{Key: "geocoder.enabled", Type: TypeBool, Group: "geocoder", Scope: ScopeAdmin, Default: cfg.Geocoder.Enabled,
			Description: "Enable reverse geocoding (overrides geocoder.enabled in config)"},
		{Key: "geocoder.provider", Type: TypeEnum, Group: "geocoder", Scope: ScopeAdmin, Default: geocoderProvider, Enum: geocoders,
			Description: "Reverse geocoding provider"},
		{Key: "geocoder.url", Type: TypeString, Group: "geocoder", Scope: ScopeAdmin, Default: cfg.Geocoder.URL, MaxLength: 2048, Format: "url",
			Description: "Provider endpoint (subject to the egress SSRF policy)"},
		{Key: "geocoder.language", Type: TypeString, Group: "geocoder", Scope: ScopeAdmin, Default: geocoderLang, MaxLength: 35, Format: "language",
			Description: "Preferred address language"},
		{Key: "geocoder.onRequest", Type: TypeBool, Group: "geocoder", Scope: ScopeAdmin, Default: cfg.Geocoder.OnRequest,
			Description: "Geocode only when the UI requests an address"},
		// UI defaults (user preferences fall back to these)
		{Key: "ui.language", Type: TypeString, Group: "ui", Scope: ScopePublic, Default: "en", MaxLength: 35, Format: "language",
			Description: "Default UI language"},
		{Key: "ui.timezone", Type: TypeString, Group: "ui", Scope: ScopePublic, Default: "UTC", MaxLength: 64, Format: "timezone",
			Description: "Default IANA timezone for display and reports"},
		{Key: "ui.speedUnit", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "kmh", Enum: speedUnits, Description: "Default speed unit"},
		{Key: "ui.distanceUnit", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "km", Enum: distanceUnits, Description: "Default distance unit"},
		{Key: "ui.volumeUnit", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "ltr", Enum: volumeUnits, Description: "Default volume unit"},
		{Key: "ui.coordinateFormat", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "dd", Enum: coordinateFormat, Description: "Default coordinate format"},
		{Key: "ui.theme", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "system", Enum: themes, Description: "Default colour theme"},
		{Key: "ui.dateFormat", Type: TypeEnum, Group: "ui", Scope: ScopePublic, Default: "YYYY-MM-DD", Enum: dateFormats, Description: "Default date format"},
		{Key: "ui.hour12", Type: TypeBool, Group: "ui", Scope: ScopePublic, Default: false, Description: "Use a 12-hour clock"},
		{Key: "ui.forceSettings", Type: TypeBool, Group: "ui", Scope: ScopePublic, Default: false,
			Description: "Server UI defaults override individual user preferences"},
	}
	defs = append(defs, notifierSchema()...)
	sort.SliceStable(defs, func(i, j int) bool {
		if defs[i].Group != defs[j].Group {
			return defs[i].Group < defs[j].Group
		}
		return defs[i].Key < defs[j].Key
	})
	return defs
}

var (
	languageRe    = regexp.MustCompile(`^[a-z]{2,3}([_-][A-Za-z0-9]{2,8}){0,3}$`)
	placeholderRe = regexp.MustCompile(`\{[a-zA-Z0-9_-]{1,16}\}`)
)

// normalize validates raw against def and returns the canonical JSON value.
func (def SettingDef) normalize(raw json.RawMessage) (any, string) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, "invalid JSON value"
	}
	switch def.Type {
	case TypeBool:
		b, ok := v.(bool)
		if !ok {
			return nil, "must be a boolean"
		}
		return b, ""
	case TypeInt, TypeNumber:
		n, ok := v.(json.Number)
		if !ok {
			return nil, "must be a number"
		}
		var f float64
		if def.Type == TypeInt {
			i, err := n.Int64()
			if err != nil {
				return nil, "must be an integer"
			}
			f = float64(i)
		} else {
			var err error
			if f, err = n.Float64(); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return nil, "must be a finite number"
			}
		}
		if def.Min != nil && f < *def.Min {
			return nil, fmt.Sprintf("must be >= %v", *def.Min)
		}
		if def.Max != nil && f > *def.Max {
			return nil, fmt.Sprintf("must be <= %v", *def.Max)
		}
		if def.Type == TypeInt {
			return int64(f), ""
		}
		return f, ""
	case TypeEnum:
		s, ok := v.(string)
		if !ok {
			return nil, "must be a string"
		}
		for _, e := range def.Enum {
			if e == s {
				return s, ""
			}
		}
		return nil, "must be one of " + strings.Join(def.Enum, ", ")
	case TypeString:
		if obj, isObj := v.(map[string]any); isObj && def.Format == "json" {
			max := def.MaxLength
			if max <= 0 {
				max = 64 << 10
			}
			if len(raw) > max {
				return nil, fmt.Sprintf("must be at most %d bytes", max)
			}
			return obj, ""
		}
		s, ok := v.(string)
		if !ok {
			if def.Format == "json" {
				return nil, "must be a string or a JSON object"
			}
			return nil, "must be a string"
		}
		s = strings.TrimSpace(s)
		if msg := def.checkString(s); msg != "" {
			return nil, msg
		}
		return s, ""
	case TypeStringList:
		arr, ok := v.([]any)
		if !ok {
			return nil, "must be an array of strings"
		}
		max := def.MaxItems
		if max <= 0 {
			max = 100
		}
		if len(arr) > max {
			return nil, fmt.Sprintf("at most %d items", max)
		}
		out := make([]string, 0, len(arr))
		for i, it := range arr {
			s, ok := it.(string)
			if !ok {
				return nil, fmt.Sprintf("item %d must be a string", i)
			}
			s = strings.TrimSpace(s)
			if s == "" {
				return nil, fmt.Sprintf("item %d must not be empty", i)
			}
			if msg := def.checkString(s); msg != "" {
				return nil, fmt.Sprintf("item %d %s", i, msg)
			}
			out = append(out, s)
		}
		return out, ""
	case TypeObject:
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, "must be a JSON object"
		}
		max := def.MaxBytes
		if max <= 0 {
			max = 16 << 10
		}
		if len(raw) > max {
			return nil, fmt.Sprintf("must be at most %d bytes", max)
		}
		for k := range obj {
			if k == "" || utf8.RuneCountInString(k) > 128 {
				return nil, "attribute keys must be 1-128 characters"
			}
		}
		return obj, ""
	}
	return nil, "unsupported setting type"
}

func (def SettingDef) checkString(s string) string {
	max := def.MaxLength
	if max <= 0 {
		max = 1024
	}
	if !utf8.ValidString(s) {
		return "must be valid UTF-8"
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Sprintf("at most %d characters", max)
	}
	for _, r := range s {
		if unicode.IsControl(r) && !((def.Format == "multiline" || def.Format == "json") && (r == '\n' || r == '\t' || r == '\r')) {
			return "must not contain control characters"
		}
	}
	if s == "" {
		return ""
	}
	switch def.Format {
	case "url":
		u, err := url.Parse(placeholderRe.ReplaceAllString(s, "x"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "must be an absolute http(s) URL"
		}
		if u.User != nil {
			return "must not contain credentials"
		}
	case "proxyUrl":
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
			return "must be an absolute http(s) or socks5 URL"
		}
	case "json":
		if !json.Valid([]byte(s)) {
			return "must contain valid JSON"
		}
	case "timezone":
		if _, err := time.LoadLocation(s); err != nil || s == "Local" {
			return "must be an IANA timezone name"
		}
	case "language":
		if !languageRe.MatchString(s) {
			return "must be a language tag such as en or pt-BR"
		}
	case "uuid":
		if _, err := uuid.Parse(s); err != nil {
			return "must be a UUID"
		}
	}
	return ""
}

// SettingMeta describes a stored override.
type SettingMeta struct {
	UpdatedAt time.Time  `json:"updatedAt"`
	UpdatedBy *uuid.UUID `json:"updatedBy,omitempty"`
}

// SettingsView is the GET/PUT /admin/settings response.
type SettingsView struct {
	Values    map[string]any         `json:"values"`
	Overrides map[string]SettingMeta `json:"overrides"`
}

type storedSetting struct {
	value json.RawMessage
	meta  SettingMeta
}

// SettingsStore implements contracts.Settings on server_settings (TC-26-001)
// with an in-memory cache invalidated on every write (and after a TTL so a
// change made through another instance is eventually observed).
type SettingsStore struct {
	db   *database.DB
	defs map[string]SettingDef
	list []SettingDef
	now  func() time.Time
	ttl  time.Duration

	mu       sync.RWMutex
	cache    map[string]storedSetting
	loadedAt time.Time
}

var _ contracts.Settings = (*SettingsStore)(nil)

// NewSettings creates the store with DefaultSchema(cfg).
func NewSettings(db *database.DB, cfg config.Config, now func() time.Time) *SettingsStore {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	list := DefaultSchema(cfg)
	defs := make(map[string]SettingDef, len(list))
	for _, d := range list {
		defs[d.Key] = d
	}
	return &SettingsStore{db: db, defs: defs, list: list, now: now, ttl: 30 * time.Second}
}

// Schema returns the typed schema (sorted by group, key).
func (s *SettingsStore) Schema(ctx context.Context) ([]SettingDef, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	return append([]SettingDef(nil), s.list...), nil
}

// Invalidate drops the cache (after restore or external changes).
func (s *SettingsStore) Invalidate() {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

func (s *SettingsStore) load(ctx context.Context) (map[string]storedSetting, error) {
	s.mu.RLock()
	c, at := s.cache, s.loadedAt
	s.mu.RUnlock()
	if c != nil && s.now().Sub(at) < s.ttl {
		return c, nil
	}
	fresh := map[string]storedSetting{}
	err := s.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT key, value, updated_at, updated_by FROM server_settings`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var st storedSetting
			if err := rows.Scan(&k, &st.value, &st.meta.UpdatedAt, &st.meta.UpdatedBy); err != nil {
				return err
			}
			fresh[k] = st
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("settings: load: %w", err)
	}
	s.mu.Lock()
	s.cache, s.loadedAt = fresh, s.now()
	s.mu.Unlock()
	return fresh, nil
}

// Get implements contracts.Settings. It decodes the stored override or, when
// none is stored, the schema default; it returns false only for keys that
// are neither stored nor defined with a default.
func (s *SettingsStore) Get(ctx context.Context, key string, dst any) (bool, error) {
	c, err := s.load(ctx)
	if err != nil {
		return false, err
	}
	if st, ok := c[key]; ok {
		if err := json.Unmarshal(st.value, dst); err != nil {
			return false, fmt.Errorf("settings: decode %s: %w", key, err)
		}
		return true, nil
	}
	def, ok := s.defs[key]
	if !ok || def.Default == nil {
		return false, nil
	}
	b, err := json.Marshal(def.Default)
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return false, fmt.Errorf("settings: decode default %s: %w", key, err)
	}
	return true, nil
}

// All implements contracts.Settings: effective values of every schema key
// (stored override or default) plus stored keys outside the schema.
func (s *SettingsStore) All(ctx context.Context) (map[string]any, error) {
	c, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return s.effective(c, func(SettingDef) bool { return true }), nil
}

func (s *SettingsStore) effective(c map[string]storedSetting, include func(SettingDef) bool) map[string]any {
	out := map[string]any{}
	for _, d := range s.list {
		if !include(d) {
			continue
		}
		out[d.Key] = d.Default
	}
	for k, st := range c {
		d, known := s.defs[k]
		if known && !include(d) {
			continue
		}
		if !known && !include(SettingDef{Scope: ScopeAdmin}) {
			continue
		}
		var v any
		if json.Unmarshal(st.value, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// PublicSettings returns effective values of public-scope keys only; safe for
// the unauthenticated GET /server/info (identity wiring).
func (s *SettingsStore) PublicSettings(ctx context.Context) (map[string]any, error) {
	c, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return s.effective(c, func(d SettingDef) bool { return d.Scope == ScopePublic }), nil
}

// View returns the admin view (server admin only).
func (s *SettingsStore) View(ctx context.Context) (SettingsView, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx)
}

func (s *SettingsStore) view(ctx context.Context) (SettingsView, error) {
	c, err := s.load(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	v := SettingsView{Values: s.effective(c, func(SettingDef) bool { return true }), Overrides: map[string]SettingMeta{}}
	for k, val := range v.Values {
		if d, ok := s.defs[k]; ok && d.Secret {
			v.Values[k] = maskSecret(val)
		}
	}
	for k, st := range c {
		v.Overrides[k] = st.meta
	}
	return v, nil
}

// maskSecret returns SecretSetMarker for a configured value, "" otherwise.
func maskSecret(v any) any {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if x == "" {
			return ""
		}
	case map[string]any:
		if len(x) == 0 {
			return ""
		}
	}
	return SecretSetMarker
}

// auditValue redacts configured secret values for audit details.
func auditValue(def SettingDef, v any) any {
	if def.Secret && maskSecret(v) != "" {
		return auditRedacted
	}
	return v
}

// MaxSettingsBody bounds PUT /admin/settings.
const MaxSettingsBody = 256 << 10

// Update applies a partial map atomically: every key is validated first
// (unknown keys and invalid values reject the whole request); JSON null
// resets a key to its default. Each effective change is audited with its
// old and new value.
func (s *SettingsStore) Update(ctx context.Context, changes map[string]json.RawMessage) (SettingsView, error) {
	p, err := auth.RequireServerAdmin(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	var v httpx.Validation
	if len(changes) == 0 {
		v.Add("body", "at least one setting is required")
	}
	type change struct {
		key   string
		reset bool
		value json.RawMessage
	}
	var list []change
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw := changes[k]
		def, ok := s.defs[k]
		if !ok {
			v.Add(k, "unknown setting")
			continue
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			list = append(list, change{key: k, reset: true})
			continue
		}
		if def.Secret && bytes.Equal(bytes.TrimSpace(raw), []byte(`"`+SecretSetMarker+`"`)) {
			continue // round trip of the masked GET value: keep the stored secret
		}
		norm, msg := def.normalize(raw)
		if msg != "" {
			v.Add(k, msg)
			continue
		}
		b, err := json.Marshal(norm)
		if err != nil {
			v.Add(k, "cannot encode value")
			continue
		}
		list = append(list, change{key: k, value: b})
	}
	if err := v.Err(); err != nil {
		return SettingsView{}, err
	}
	var actor any
	if p.UserID != uuid.Nil {
		actor = p.UserID
	}
	err = s.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		for _, c := range list {
			var old json.RawMessage
			err := tx.QueryRow(ctx, `SELECT value FROM server_settings WHERE key=$1 FOR UPDATE`, c.key).Scan(&old)
			if err != nil && !database.IsNoRows(err) {
				return err
			}
			if c.reset {
				if old == nil {
					continue
				}
				if _, err := tx.Exec(ctx, `DELETE FROM server_settings WHERE key=$1`, c.key); err != nil {
					return err
				}
			} else {
				if old != nil && jsonEqual(old, c.value) {
					continue
				}
				if _, err := tx.Exec(ctx, `INSERT INTO server_settings (key, value, updated_at, updated_by) VALUES ($1,$2,now(),$3)
					ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now(), updated_by=EXCLUDED.updated_by`,
					c.key, c.value, actor); err != nil {
					return err
				}
			}
			def := s.defs[c.key]
			details := map[string]any{"old": auditValue(def, rawOrNil(old)), "new": auditValue(def, rawOrNil(c.value)), "reset": c.reset}
			if def.Secret {
				details["secret"] = true
			}
			if err := recordServerAudit(ctx, tx, "settings.update", "setting", c.key, "success", details); err != nil {
				return err
			}
		}
		return nil
	})
	s.Invalidate()
	if err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx)
}

func rawOrNil(b json.RawMessage) any {
	if b == nil {
		return nil
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}
