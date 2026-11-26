package auth

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ObjectType names permission-graph object kinds. Values match the upstream
// permission property names without the "Id" suffix.
type ObjectType string

const (
	ObjUser         ObjectType = "user"
	ObjDevice       ObjectType = "device"
	ObjGroup        ObjectType = "group"
	ObjGeofence     ObjectType = "geofence"
	ObjNotification ObjectType = "notification"
	ObjCalendar     ObjectType = "calendar"
	ObjAttribute    ObjectType = "attribute" // computed attribute
	ObjDriver       ObjectType = "driver"
	ObjCommand      ObjectType = "command" // saved command
	ObjMaintenance  ObjectType = "maintenance"
	ObjOrder        ObjectType = "order"
	ObjPOI          ObjectType = "poi"
	ObjReport       ObjectType = "report" // scheduled report
	ObjForwarder    ObjectType = "forwarder"
)

// AllObjectTypes lists linkable object types.
var AllObjectTypes = []ObjectType{ObjUser, ObjDevice, ObjGroup, ObjGeofence, ObjNotification, ObjCalendar,
	ObjAttribute, ObjDriver, ObjCommand, ObjMaintenance, ObjOrder, ObjPOI, ObjReport, ObjForwarder}

// Valid reports a known object type.
func (o ObjectType) Valid() bool {
	for _, t := range AllObjectTypes {
		if t == o {
			return true
		}
	}
	return false
}

// Access is the object-level permission graph (implemented by identity).
//
// Semantics: tenant admins see every object of their tenant. Other users
// see objects linked to them (user→object links), objects linked to users
// they manage (managers), and — for devices — devices inside linked groups
// (resolved by DeviceAccess). A missing link returns httpx.ErrNotFound.
type Access interface {
	// CanRead verifies visibility of one object.
	CanRead(ctx context.Context, p *Principal, t ObjectType, id uuid.UUID) error
	// CanWrite verifies visibility and write permission on one object.
	CanWrite(ctx context.Context, p *Principal, t ObjectType, id uuid.UUID) error
	// Visible returns the visible IDs, or all=true for tenant admins.
	Visible(ctx context.Context, p *Principal, t ObjectType) (ids []uuid.UUID, all bool, err error)
	// GrantOwner links a newly created object to its creator inside tx.
	GrantOwner(ctx context.Context, tx pgx.Tx, p *Principal, t ObjectType, id uuid.UUID) error
	// RevokeObject removes every user link to a deleted object inside tx.
	RevokeObject(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t ObjectType, id uuid.UUID) error
}

// DeviceAccess resolves device visibility including nested group links
// (implemented by the devices module on top of Access).
type DeviceAccess interface {
	CanReadDevice(ctx context.Context, p *Principal, id uuid.UUID) error
	CanWriteDevice(ctx context.Context, p *Principal, id uuid.UUID) error
	VisibleDevices(ctx context.Context, p *Principal) (ids []uuid.UUID, all bool, err error)
}

// LinkKey identifies an owner→property link kind, e.g. device→geofence.
type LinkKey struct {
	Owner    ObjectType
	Property ObjectType
}

func (k LinkKey) String() string { return string(k.Owner) + "->" + string(k.Property) }

// LinkHandler is provided by the module that owns the link table.
type LinkHandler struct {
	Link   func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error
	Unlink func(ctx context.Context, tx pgx.Tx, tenant, owner, property uuid.UUID) error
	// List returns property IDs linked to owner (optional).
	List func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error)
	// ListOwners returns owner IDs linked to property (optional; enables
	// GET /permissions?propertyType=&propertyId=).
	ListOwners func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error)
}

// Links is the registry of link handlers used by the generic permissions
// API (native /api/v1/permissions and the upstream-compatible /api/permissions).
type Links struct {
	mu sync.RWMutex
	h  map[LinkKey]LinkHandler
}

// NewLinks creates an empty registry.
func NewLinks() *Links { return &Links{h: map[LinkKey]LinkHandler{}} }

// Register adds a handler; duplicates panic (static wiring error).
func (l *Links) Register(k LinkKey, h LinkHandler) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, dup := l.h[k]; dup {
		panic(fmt.Sprintf("auth: duplicate link handler %s", k))
	}
	if h.Link == nil || h.Unlink == nil {
		panic(fmt.Sprintf("auth: link handler %s requires Link and Unlink", k))
	}
	l.h[k] = h
}

// Get returns the handler for k.
func (l *Links) Get(k LinkKey) (LinkHandler, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	h, ok := l.h[k]
	return h, ok
}

// Keys lists registered link kinds (sorted).
func (l *Links) Keys() []LinkKey {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]LinkKey, 0, len(l.h))
	for k := range l.h {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}
