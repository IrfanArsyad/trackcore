package identity

import (
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
)

// User is the persisted account. Credential material never leaves the
// package through JSON.
type User struct {
	ID             uuid.UUID      `json:"id"`
	LegacyID       int64          `json:"legacyId"`
	TenantID       uuid.UUID      `json:"tenantId"`
	Email          string         `json:"email"`
	Name           string         `json:"name"`
	Phone          string         `json:"phone"`
	Role           auth.Role      `json:"role"`
	ServerAdmin    bool           `json:"serverAdmin"`
	Readonly       bool           `json:"readonly"`
	DeviceReadonly bool           `json:"deviceReadonly"`
	LimitCommands  bool           `json:"limitCommands"`
	Disabled       bool           `json:"disabled"`
	ExpirationTime *time.Time     `json:"expirationTime"`
	DeviceLimit    int            `json:"deviceLimit"`
	UserLimit      int            `json:"userLimit"`
	Attributes     map[string]any `json:"attributes"`
	Preferences    Preferences    `json:"preferences"`
	TOTPEnabled    bool           `json:"totpEnabled"`
	HasPassword    bool           `json:"hasPassword"`
	LastLoginAt    *time.Time     `json:"lastLoginAt"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`

	passwordHash string
	passwordSalt string
	totpSecret   string
	totpPending  string
	totpLastStep int64
	createdBy    *uuid.UUID
}

// Expired reports whether the account expiration time has passed.
func (u *User) Expired(now time.Time) bool {
	return u.ExpirationTime != nil && !u.ExpirationTime.After(now)
}

// Active reports whether the account may authenticate.
func (u *User) Active(now time.Time) bool { return !u.Disabled && !u.Expired(now) }

// Principal converts the user into an authenticated principal.
func (u *User) Principal(m auth.Method) *auth.Principal {
	return &auth.Principal{
		UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name, Role: u.Role,
		ServerAdmin: u.ServerAdmin, Readonly: u.Readonly, DeviceReadonly: u.DeviceReadonly,
		LimitCommands: u.LimitCommands, DeviceLimit: u.DeviceLimit, UserLimit: u.UserLimit,
		Language: u.Preferences.Language, Timezone: u.Preferences.Timezone, Method: m,
	}
}

// Info converts to the shared read model.
func (u *User) Info() contracts.UserInfo {
	attrs := u.Attributes
	if attrs == nil {
		attrs = map[string]any{}
	}
	return contracts.UserInfo{ID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name, Phone: u.Phone,
		Role: string(u.Role), Disabled: u.Disabled, Attributes: attrs, Preferences: u.Preferences.Map()}
}

// Tenant is the platform tenant (table owned by platform; identity manages
// its lifecycle for server administrators through the /tenants API).
type Tenant struct {
	ID         uuid.UUID      `json:"id"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Attributes map[string]any `json:"attributes"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

// Tenant statuses.
const (
	TenantActive    = "active"
	TenantSuspended = "suspended"
)

// Session is a browser session (the secret token is never exposed).
type Session struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"-"`
	TenantID   uuid.UUID `json:"-"`
	Method     string    `json:"method"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"userAgent"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Current    bool      `json:"current"`

	csrf       string
	restricted bool
}

// Session methods.
const (
	sessPassword = "password"
	sessOIDC     = "oidc"
	sessToken    = "token"
	sessSetup    = "setup"
)

// APIToken is a long-lived bearer token (secret shown once on creation).
type APIToken struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"-"`
	TenantID   uuid.UUID  `json:"-"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// Link is one owner→property permission link.
type Link struct {
	OwnerType    auth.ObjectType `json:"ownerType"`
	OwnerID      uuid.UUID       `json:"ownerId"`
	PropertyType auth.ObjectType `json:"propertyType"`
	PropertyID   uuid.UUID       `json:"propertyId"`
}

func (l Link) key() auth.LinkKey { return auth.LinkKey{Owner: l.OwnerType, Property: l.PropertyType} }
