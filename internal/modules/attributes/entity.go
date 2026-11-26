package attributes

import (
	"time"

	"github.com/google/uuid"
)

// Attribute is a computed attribute definition (upstream tc_attributes).
type Attribute struct {
	ID          uuid.UUID `json:"id"`
	LegacyID    int64     `json:"legacyId"`
	TenantID    uuid.UUID `json:"-"`
	Description string    `json:"description"`
	// Attribute is the target key: a position attribute key or one of the
	// writable position fields (valid, latitude, longitude, altitude, speed,
	// course, address, accuracy).
	Attribute  string    `json:"attribute"`
	Expression string    `json:"expression"`
	Type       string    `json:"type"`
	Priority   int       `json:"priority"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// assignment is an attribute assigned to a device with the level it was
// resolved from: 0 = device link, 1 = the device's group, 2 = its parent ….
type assignment struct {
	Attr  *Attribute
	Level int
}
