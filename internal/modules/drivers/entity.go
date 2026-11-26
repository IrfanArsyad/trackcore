package drivers

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// Driver is a vehicle driver identified by uniqueId and optional RFID /
// iButton aliases (upstream org.traccar.model.Driver plus aliases).
type Driver struct {
	ID          uuid.UUID      `json:"id"`
	LegacyID    int64          `json:"legacyId"`
	TenantID    uuid.UUID      `json:"-"`
	Name        string         `json:"name"`
	UniqueID    string         `json:"uniqueId"`
	Identifiers []string       `json:"identifiers"`
	Attributes  map[string]any `json:"attributes"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// Info converts to the shared read model.
func (d *Driver) Info() contracts.DriverInfo {
	return contracts.DriverInfo{ID: d.ID, Name: d.Name, UniqueID: d.UniqueID, Attributes: d.Attributes}
}

// Association is one historical device↔driver association.
type Association struct {
	ID             int64      `json:"id"`
	DeviceID       uuid.UUID  `json:"deviceId"`
	DriverID       *uuid.UUID `json:"driverId"`
	DriverUniqueID string     `json:"driverUniqueId"`
	From           time.Time  `json:"from"`
	To             *time.Time `json:"to"`
	FromPositionID *int64     `json:"fromPositionId"`
	ToPositionID   *int64     `json:"toPositionId"`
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

// Limits.
const (
	MaxAttributesBytes = 64 << 10
	MaxIdentifiers     = 20
)

// DriverInput is used for create (name, uniqueId required) and update.
type DriverInput struct {
	Name        Optional[string]         `json:"name"`
	UniqueID    Optional[string]         `json:"uniqueId"`
	Identifiers Optional[[]string]       `json:"identifiers"`
	Attributes  Optional[map[string]any] `json:"attributes"`
}

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func validIdentifier(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > 128 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// Validate checks the input.
func (in *DriverInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "" && utf8.RuneCountInString(n) <= 200, "name", "required, at most 200 characters")
	}
	if create || in.UniqueID.Set {
		v.Check(validIdentifier(str(in.UniqueID)), "uniqueId", "required, at most 128 characters, no whitespace")
	}
	if in.Identifiers.Set && in.Identifiers.Value != nil {
		ids := *in.Identifiers.Value
		v.Check(len(ids) <= MaxIdentifiers, "identifiers", "too many identifiers")
		seen := map[string]bool{}
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if !validIdentifier(id) {
				v.Add("identifiers", "identifiers must be 1-128 characters without whitespace")
				break
			}
			if seen[strings.ToLower(id)] {
				v.Add("identifiers", "duplicate identifier "+id)
				break
			}
			seen[strings.ToLower(id)] = true
		}
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// ListFilter filters driver listings.
type ListFilter struct {
	Query    string
	DeviceID *uuid.UUID
	Page     httpx.Page
}
