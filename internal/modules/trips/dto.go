package trips

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// RecalculateInput is the POST /trips/recalculate body.
type RecalculateInput struct {
	DeviceID uuid.UUID `json:"deviceId"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// Validate checks the request; the range is bounded like every query.
func (in RecalculateInput) Validate(max time.Duration) error {
	var v httpx.Validation
	v.Check(in.DeviceID != uuid.Nil, "deviceId", "required")
	v.Check(!in.From.IsZero(), "from", "required")
	v.Check(!in.To.IsZero(), "to", "required")
	if !in.From.IsZero() && !in.To.IsZero() {
		v.Check(in.To.After(in.From), "to", "must be after from")
		v.Check(max <= 0 || in.To.Sub(in.From) <= max, "to", fmt.Sprintf("range exceeds maximum of %s", max))
	}
	return v.Err()
}
