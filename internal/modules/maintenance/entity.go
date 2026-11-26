package maintenance

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// Well-known maintenance types. Any other value names a numeric position
// attribute (e.g. "odometer", "obdOdometer", "fuelUsed").
const (
	TypeTotalDistance = "totalDistance" // metres (position totalDistance)
	TypeHours         = "hours"         // position attribute "hours" (upstream unit: milliseconds)
	TypeDate          = "date"          // calendar schedule: start = unix seconds, period = seconds
	TypeServerTime    = "serverTime"    // upstream parity: epoch milliseconds
	TypeDeviceTime    = "deviceTime"
	TypeFixTime       = "fixTime"
)

var typeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]{0,63}$`)

// Maintenance is a recurring maintenance schedule (upstream org.traccar.model.Maintenance).
type Maintenance struct {
	ID         uuid.UUID      `json:"id"`
	LegacyID   int64          `json:"legacyId"`
	TenantID   uuid.UUID      `json:"-"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Start      float64        `json:"start"`
	Period     float64        `json:"period"`
	Attributes map[string]any `json:"attributes"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

// Info converts to the shared read model.
func (m *Maintenance) Info() contracts.MaintenanceInfo {
	return contracts.MaintenanceInfo{ID: m.ID, Name: m.Name, Type: m.Type, Start: m.Start, Period: m.Period, Attributes: m.Attributes}
}

// Completion records performed maintenance.
type Completion struct {
	ID            uuid.UUID  `json:"id"`
	MaintenanceID uuid.UUID  `json:"maintenanceId"`
	DeviceID      uuid.UUID  `json:"deviceId"`
	CompletedAt   time.Time  `json:"completedAt"`
	CompletedBy   *uuid.UUID `json:"completedBy"`
	Value         *float64   `json:"value"`
	Odometer      *float64   `json:"odometer"`
	Hours         *float64   `json:"hours"`
	Notes         string     `json:"notes"`
}

// Status is the computed schedule state of one maintenance for one device.
type Status struct {
	MaintenanceID  uuid.UUID   `json:"maintenanceId"`
	Name           string      `json:"name"`
	Type           string      `json:"type"`
	Start          float64     `json:"start"`
	Period         float64     `json:"period"`
	CurrentValue   *float64    `json:"currentValue"`
	LastDue        *float64    `json:"lastDue"`
	NextDue        *float64    `json:"nextDue"`
	Remaining      *float64    `json:"remaining"`
	Overdue        bool        `json:"overdue"`
	LastCompletion *Completion `json:"lastCompletion"`
}

// crossing ports the threshold test of upstream MaintenanceEventHandler:
// with period p, thresholds are start + k·p (k ≥ 0); an event fires when the
// value moves from old to new across one of them. Both values must be
// non-zero (upstream treats 0 as "no data"). period == 0 is a TrackCore
// extension meaning a one-shot threshold at start. It returns the index k
// and threshold of the crossed (highest) threshold.
func crossing(old, new, start, period float64) (k int64, threshold float64, ok bool) {
	if old == 0 || new == 0 || new < start || math.IsNaN(old) || math.IsNaN(new) {
		return 0, 0, false
	}
	if period <= 0 {
		if old < start {
			return 0, start, true
		}
		return 0, 0, false
	}
	kn := math.Floor((new - start) / period)
	if old < start || math.Floor((old-start)/period) < kn {
		return int64(kn), start + kn*period, true
	}
	return 0, 0, false
}

// schedule computes lastDue (largest threshold ≤ cur) and next (smallest
// threshold > cur).
func schedule(cur, start, period float64) (lastDue, next *float64) {
	f := func(v float64) *float64 { return &v }
	if cur < start {
		return nil, f(start)
	}
	if period <= 0 {
		return f(start), nil
	}
	k := math.Floor((cur - start) / period)
	return f(start + k*period), f(start + (k+1)*period)
}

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

// Some returns a present Optional.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

// MaxAttributesBytes bounds custom attributes.
const MaxAttributesBytes = 64 << 10

// MaintenanceInput is used for create and update.
type MaintenanceInput struct {
	Name       Optional[string]         `json:"name"`
	Type       Optional[string]         `json:"type"`
	Start      Optional[float64]        `json:"start"`
	Period     Optional[float64]        `json:"period"`
	Attributes Optional[map[string]any] `json:"attributes"`
}

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// Validate checks the input.
func (in *MaintenanceInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "" && utf8.RuneCountInString(n) <= 200, "name", "required, at most 200 characters")
	}
	if create || in.Type.Set {
		v.Check(typeRe.MatchString(str(in.Type)), "type", "required: totalDistance, hours, date or a position attribute key")
	}
	if in.Start.Set {
		v.Check(in.Start.Value != nil && finite(*in.Start.Value), "start", "must be a number")
	}
	if in.Period.Set {
		v.Check(in.Period.Value != nil && finite(*in.Period.Value) && *in.Period.Value >= 0, "period", "must be a non-negative number")
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// CompleteInput records a completion.
type CompleteInput struct {
	DeviceID uuid.UUID `json:"deviceId"`
	Notes    string    `json:"notes"`
	Odometer *float64  `json:"odometer"`
	Hours    *float64  `json:"hours"`
}

// Validate checks the completion input.
func (in *CompleteInput) Validate() error {
	var v httpx.Validation
	v.Check(in.DeviceID != uuid.Nil, "deviceId", "required")
	v.Check(utf8.RuneCountInString(in.Notes) <= 4000, "notes", "at most 4000 characters")
	if in.Odometer != nil {
		v.Check(finite(*in.Odometer) && *in.Odometer >= 0, "odometer", "must be a non-negative number")
	}
	if in.Hours != nil {
		v.Check(finite(*in.Hours) && *in.Hours >= 0, "hours", "must be a non-negative number")
	}
	return v.Err()
}
