package identity

import (
	"bytes"
	"encoding/json"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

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

// Some returns a present optional holding v.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

// MaxAttributesBytes bounds custom attribute payloads.
const MaxAttributesBytes = 64 << 10

// Supported UI languages (server/info).
var Languages = []string{"en", "id"}

// Preferences are per-user UI preferences (validated whitelist).
type Preferences struct {
	Language         string `json:"language,omitempty"`
	Timezone         string `json:"timezone,omitempty"`
	SpeedUnit        string `json:"speedUnit,omitempty"`
	DistanceUnit     string `json:"distanceUnit,omitempty"`
	VolumeUnit       string `json:"volumeUnit,omitempty"`
	CoordinateFormat string `json:"coordinateFormat,omitempty"`
	MapLayer         string `json:"mapLayer,omitempty"`
	Theme            string `json:"theme,omitempty"`
	// MarkerStyle selects map markers: arrow (directional arrow) or icon
	// (vehicle icon from the device category, rotated by course).
	MarkerStyle string `json:"markerStyle,omitempty"`
	// MapGrayscale desaturates raster basemaps (design default: grayscale map).
	MapGrayscale *bool `json:"mapGrayscale,omitempty"`
}

// UnmarshalJSON rejects unknown preference keys (API input is a whitelist).
func (p *Preferences) UnmarshalJSON(b []byte) error {
	type plain Preferences
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var v plain
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*p = Preferences(v)
	return nil
}

var mapLayerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

func oneOf(v string, allowed ...string) bool {
	if v == "" {
		return true
	}
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// Validate checks every preference against its whitelist.
func (p Preferences) Validate(v *httpx.Validation, prefix string) {
	v.Check(oneOf(p.Language, Languages...), prefix+"language", "must be one of en, id")
	if p.Timezone != "" {
		_, err := time.LoadLocation(p.Timezone)
		v.Check(err == nil && p.Timezone != "Local" && len(p.Timezone) <= 64, prefix+"timezone", "must be an IANA time zone")
	}
	v.Check(oneOf(p.SpeedUnit, "kmh", "mph", "kn"), prefix+"speedUnit", "must be one of kmh, mph, kn")
	v.Check(oneOf(p.DistanceUnit, "km", "mi", "nmi"), prefix+"distanceUnit", "must be one of km, mi, nmi")
	v.Check(oneOf(p.VolumeUnit, "ltr", "usGal", "impGal"), prefix+"volumeUnit", "must be one of ltr, usGal, impGal")
	v.Check(oneOf(p.CoordinateFormat, "dd", "ddm", "dms"), prefix+"coordinateFormat", "must be one of dd, ddm, dms")
	v.Check(p.MapLayer == "" || mapLayerRe.MatchString(p.MapLayer), prefix+"mapLayer", "invalid map layer identifier")
	v.Check(oneOf(p.Theme, "light", "dark", "system"), prefix+"theme", "must be one of light, dark, system")
	v.Check(oneOf(p.MarkerStyle, "arrow", "icon"), prefix+"markerStyle", "must be one of arrow, icon")
}

// Map returns the preferences as a generic map (contracts.UserInfo).
func (p Preferences) Map() map[string]any {
	b, _ := json.Marshal(p)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return out
}

// normalizeEmail lower-cases and trims an email address.
func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func validEmail(s string) bool {
	if len(s) < 3 || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>\"") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && strings.EqualFold(a.Address, s) && strings.Contains(s[strings.LastIndex(s, "@")+1:], ".")
}

func checkName(v *httpx.Validation, field, name string) {
	v.Check(name != "", field, "required")
	v.Check(utf8.RuneCountInString(name) <= 200, field, "at most 200 characters")
}

func checkAttributes(v *httpx.Validation, a Optional[map[string]any]) {
	if a.Set && a.Value != nil {
		b, _ := json.Marshal(*a.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
}

// UserInput is used for create (all required fields) and partial update.
type UserInput struct {
	Email          Optional[string]         `json:"email"`
	Name           Optional[string]         `json:"name"`
	Phone          Optional[string]         `json:"phone"`
	Password       Optional[string]         `json:"password"`
	Role           Optional[auth.Role]      `json:"role"`
	ServerAdmin    Optional[bool]           `json:"serverAdmin"`
	Readonly       Optional[bool]           `json:"readonly"`
	DeviceReadonly Optional[bool]           `json:"deviceReadonly"`
	LimitCommands  Optional[bool]           `json:"limitCommands"`
	Disabled       Optional[bool]           `json:"disabled"`
	ExpirationTime Optional[time.Time]      `json:"expirationTime"`
	DeviceLimit    Optional[int]            `json:"deviceLimit"`
	UserLimit      Optional[int]            `json:"userLimit"`
	Attributes     Optional[map[string]any] `json:"attributes"`
	Preferences    Optional[Preferences]    `json:"preferences"`
}

// Validate checks shape; authorization rules live in the service.
func (in *UserInput) Validate(create bool, minPassword int) error {
	var v httpx.Validation
	if create || in.Email.Set {
		v.Check(validEmail(normalizeEmail(str(in.Email))), "email", "must be a valid email address")
	}
	if create || in.Name.Set {
		checkName(&v, "name", str(in.Name))
	}
	v.Check(utf8.RuneCountInString(str(in.Phone)) <= 64, "phone", "at most 64 characters")
	if in.Password.Set {
		checkPassword(&v, "password", in.Password.Value, minPassword)
	}
	if in.Role.Set {
		v.Check(in.Role.Value != nil && in.Role.Value.Valid(), "role", "must be one of admin, manager, operator, viewer")
	}
	for f, o := range map[string]Optional[bool]{"serverAdmin": in.ServerAdmin, "readonly": in.Readonly,
		"deviceReadonly": in.DeviceReadonly, "limitCommands": in.LimitCommands, "disabled": in.Disabled} {
		v.Check(!o.Set || o.Value != nil, f, "must be a boolean")
	}
	if in.DeviceLimit.Set {
		v.Check(in.DeviceLimit.Value != nil && *in.DeviceLimit.Value >= -1 && *in.DeviceLimit.Value <= 1_000_000, "deviceLimit", "must be -1 (unlimited) or a non-negative integer")
	}
	if in.UserLimit.Set {
		v.Check(in.UserLimit.Value != nil && *in.UserLimit.Value >= -1 && *in.UserLimit.Value <= 1_000_000, "userLimit", "must be -1 (unlimited) or a non-negative integer")
	}
	checkAttributes(&v, in.Attributes)
	if in.Preferences.Set && in.Preferences.Value != nil {
		in.Preferences.Value.Validate(&v, "preferences.")
	}
	return v.Err()
}

func checkPassword(v *httpx.Validation, field string, p *string, min int) {
	if p == nil {
		v.Add(field, "required")
		return
	}
	n := utf8.RuneCountInString(*p)
	v.Check(n >= min, field, "must be at least "+strconv.Itoa(min)+" characters")
	v.Check(len(*p) <= 1024, field, "too long")
}

// AccountInput updates the caller's own profile.
type AccountInput struct {
	Name        Optional[string]      `json:"name"`
	Phone       Optional[string]      `json:"phone"`
	Preferences Optional[Preferences] `json:"preferences"`
}

// Validate checks the account update.
func (in *AccountInput) Validate() error {
	var v httpx.Validation
	if in.Name.Set {
		checkName(&v, "name", str(in.Name))
	}
	v.Check(utf8.RuneCountInString(str(in.Phone)) <= 64, "phone", "at most 64 characters")
	if in.Preferences.Set && in.Preferences.Value != nil {
		in.Preferences.Value.Validate(&v, "preferences.")
	}
	return v.Err()
}

// LoginInput is the password login request.
type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTP     string `json:"totp,omitempty"`
}

// PasswordChange changes the caller's password.
type PasswordChange struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// SetupInput creates the first tenant and server administrator.
type SetupInput struct {
	SetupToken string `json:"setupToken"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	Password   string `json:"password"`
	TenantName string `json:"tenantName"`
}

// RegisterInput is self-registration.
type RegisterInput struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// ResetRequest asks for a password reset email.
type ResetRequest struct {
	Email string `json:"email"`
}

// ResetUpdate completes a password reset.
type ResetUpdate struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// TokenInput creates an API token.
type TokenInput struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// TOTPCode carries a one-time code.
type TOTPCode struct {
	Code string `json:"code"`
}

// TenantInput creates or updates a tenant.
type TenantInput struct {
	Name       Optional[string]         `json:"name"`
	Status     Optional[string]         `json:"status"`
	Attributes Optional[map[string]any] `json:"attributes"`
	// Admin optionally creates the first administrator of a new tenant.
	Admin *TenantAdminInput `json:"admin,omitempty"`
}

// TenantAdminInput is the initial administrator of a new tenant.
type TenantAdminInput struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// Validate checks tenant input.
func (in *TenantInput) Validate(create bool, minPassword int) error {
	var v httpx.Validation
	if create || in.Name.Set {
		checkName(&v, "name", str(in.Name))
	}
	if in.Status.Set {
		s := str(in.Status)
		v.Check(s == TenantActive || s == TenantSuspended, "status", "must be active or suspended")
	}
	checkAttributes(&v, in.Attributes)
	if in.Admin != nil {
		if !create {
			v.Add("admin", "only allowed on create")
		}
		v.Check(validEmail(normalizeEmail(in.Admin.Email)), "admin.email", "must be a valid email address")
		checkName(&v, "admin.name", strings.TrimSpace(in.Admin.Name))
		checkPassword(&v, "admin.password", &in.Admin.Password, minPassword)
	}
	return v.Err()
}

// ServerInfo is the public GET /server/info document.
type ServerInfo struct {
	Version           string         `json:"version"`
	SetupRequired     bool           `json:"setupRequired"`
	Registration      bool           `json:"registration"`
	OIDCEnabled       bool           `json:"oidcEnabled"`
	OIDCForce         bool           `json:"oidcForce"`
	TOTPEnforce       bool           `json:"totpEnforce"`
	PasswordMinLength int            `json:"passwordMinLength"`
	Map               map[string]any `json:"map"`
	Languages         []string       `json:"languages"`
}

// SessionInfo is returned by login and GET /session.
type SessionInfo struct {
	User      *User      `json:"user"`
	CSRFToken string     `json:"csrfToken,omitempty"`
	Method    string     `json:"method"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// TOTPSetupRequired is set for restricted sessions (security.totpEnforce).
	TOTPSetupRequired bool `json:"totpSetupRequired,omitempty"`
}

// TOTPSetup is returned when generating a TOTP secret.
type TOTPSetup struct {
	Secret string `json:"secret"`
	URL    string `json:"url"`
	// QRCode is the otpauth URI rendered as a PNG data URI
	// (data:image/png;base64,...) for authenticator apps; Secret and URL
	// remain the manual fallback. Empty when rendering failed.
	QRCode string `json:"qrCode,omitempty"`
}

// CreatedToken is returned once when an API token is created.
type CreatedToken struct {
	APIToken
	Token string `json:"token"`
}
