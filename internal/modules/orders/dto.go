package orders

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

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

// Some returns a present Optional.
func Some[T any](v T) Optional[T] { return Optional[T]{Set: true, Value: &v} }

// MaxAttributesBytes bounds custom attribute payloads.
const MaxAttributesBytes = 64 << 10

// OrderInput is used for create (uniqueId required) and update (present fields only).
type OrderInput struct {
	UniqueID      Optional[string]         `json:"uniqueId"`
	Description   Optional[string]         `json:"description"`
	FromAddress   Optional[string]         `json:"fromAddress"`
	ToAddress     Optional[string]         `json:"toAddress"`
	FromLatitude  Optional[float64]        `json:"fromLatitude"`
	FromLongitude Optional[float64]        `json:"fromLongitude"`
	ToLatitude    Optional[float64]        `json:"toLatitude"`
	ToLongitude   Optional[float64]        `json:"toLongitude"`
	DeviceID      Optional[uuid.UUID]      `json:"deviceId"`
	Attributes    Optional[map[string]any] `json:"attributes"`
}

// TransitionInput requests a lifecycle transition.
type TransitionInput struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	return false
}

func checkText(v *httpx.Validation, field string, o Optional[string], max int) {
	s := str(o)
	v.Check(utf8.RuneCountInString(s) <= max, field, "too long")
	v.Check(!hasControl(s), field, "must not contain control characters")
}

func checkCoord(v *httpx.Validation, field string, o Optional[float64], limit float64) {
	if o.Value != nil {
		v.Check(*o.Value >= -limit && *o.Value <= limit, field, "out of range")
	}
}

// Validate checks the input; create requires uniqueId.
func (in *OrderInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.UniqueID.Set {
		u := str(in.UniqueID)
		v.Check(u != "", "uniqueId", "required")
		v.Check(utf8.RuneCountInString(u) <= 128, "uniqueId", "at most 128 characters")
		v.Check(!hasControl(u) && !strings.ContainsAny(u, "\r\n\t"), "uniqueId", "must not contain control characters")
	}
	checkText(&v, "description", in.Description, 4000)
	checkText(&v, "fromAddress", in.FromAddress, 1000)
	checkText(&v, "toAddress", in.ToAddress, 1000)
	checkCoord(&v, "fromLatitude", in.FromLatitude, 90)
	checkCoord(&v, "toLatitude", in.ToLatitude, 90)
	checkCoord(&v, "fromLongitude", in.FromLongitude, 180)
	checkCoord(&v, "toLongitude", in.ToLongitude, 180)
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// pairComplete verifies that coordinates come in lat/lon pairs.
func pairComplete(lat, lon *float64) bool { return (lat == nil) == (lon == nil) }

// Validate checks a transition request.
func (in *TransitionInput) Validate() error {
	var v httpx.Validation
	valid := false
	for _, s := range Statuses {
		if s == in.Status {
			valid = true
		}
	}
	v.Check(valid, "status", "unknown status")
	v.Check(utf8.RuneCountInString(in.Note) <= 2000, "note", "at most 2000 characters")
	v.Check(!hasControl(in.Note), "note", "must not contain control characters")
	return v.Err()
}

// ListFilter filters order listings.
type ListFilter struct {
	Status   string
	DeviceID *uuid.UUID
	Query    string
	Page     httpx.Page
}
