package orders

import (
	"time"

	"github.com/google/uuid"
)

// Order statuses (TC-19-002 lifecycle).
const (
	StatusPending    = "pending"
	StatusAssigned   = "assigned"
	StatusInProgress = "in_progress"
	StatusCompleted  = "completed"
	StatusCancelled  = "cancelled"
)

// Statuses lists every lifecycle status.
var Statuses = []string{StatusPending, StatusAssigned, StatusInProgress, StatusCompleted, StatusCancelled}

// transitions is the allowed lifecycle graph:
//
//	pending ──► assigned ──► in_progress ──► completed
//	   │  ▲         │              │
//	   │  └─────────┘ (unassign)   │
//	   └──────────────┴────────────┴──► cancelled
//
// completed and cancelled are terminal.
var transitions = map[string][]string{
	StatusPending:    {StatusAssigned, StatusCancelled},
	StatusAssigned:   {StatusInProgress, StatusPending, StatusCancelled},
	StatusInProgress: {StatusCompleted, StatusCancelled},
}

// CanTransition reports whether from → to is allowed.
func CanTransition(from, to string) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Terminal reports a final status.
func Terminal(s string) bool { return s == StatusCompleted || s == StatusCancelled }

// Order is a delivery/service order (upstream org.traccar.model.Order).
type Order struct {
	ID            uuid.UUID      `json:"id"`
	LegacyID      int64          `json:"legacyId"`
	TenantID      uuid.UUID      `json:"-"`
	UniqueID      string         `json:"uniqueId"`
	Description   string         `json:"description"`
	FromAddress   string         `json:"fromAddress"`
	ToAddress     string         `json:"toAddress"`
	FromLatitude  *float64       `json:"fromLatitude"`
	FromLongitude *float64       `json:"fromLongitude"`
	ToLatitude    *float64       `json:"toLatitude"`
	ToLongitude   *float64       `json:"toLongitude"`
	DeviceID      *uuid.UUID     `json:"deviceId"`
	Status        string         `json:"status"`
	Attributes    map[string]any `json:"attributes"`
	CreatedBy     *uuid.UUID     `json:"createdBy"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// HistoryEntry is one append-only order history record.
type HistoryEntry struct {
	ID         int64      `json:"id"`
	OrderID    uuid.UUID  `json:"orderId"`
	OccurredAt time.Time  `json:"occurredAt"`
	ActorID    *uuid.UUID `json:"actorId"`
	Action     string     `json:"action"`
	FromStatus *string    `json:"fromStatus"`
	ToStatus   *string    `json:"toStatus"`
	DeviceID   *uuid.UUID `json:"deviceId"`
	Note       string     `json:"note"`
}
