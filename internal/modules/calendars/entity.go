package calendars

import (
	"time"

	"github.com/google/uuid"
)

// Calendar is the persisted calendar entity; Data holds RFC 5545 text.
type Calendar struct {
	ID         uuid.UUID      `json:"id"`
	LegacyID   int64          `json:"legacyId"`
	TenantID   uuid.UUID      `json:"-"`
	Name       string         `json:"name"`
	Data       string         `json:"data"`
	Attributes map[string]any `json:"attributes"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

// CheckResult answers POST /calendars/{id}/check.
type CheckResult struct {
	CalendarID uuid.UUID `json:"calendarId"`
	Time       time.Time `json:"time"`
	Active     bool      `json:"active"`
	Periods    []Period  `json:"periods"`
}
