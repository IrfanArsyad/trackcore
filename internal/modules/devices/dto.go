package devices

import (
	"encoding/json"
	"strings"
	"time"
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

// DeviceInput is used for create (all fields) and update (present fields only).
type DeviceInput struct {
	UniqueID       Optional[string]         `json:"uniqueId"`
	Name           Optional[string]         `json:"name"`
	GroupID        Optional[uuid.UUID]      `json:"groupId"`
	CalendarID     Optional[uuid.UUID]      `json:"calendarId"`
	Phone          Optional[string]         `json:"phone"`
	Model          Optional[string]         `json:"model"`
	Contact        Optional[string]         `json:"contact"`
	Category       Optional[string]         `json:"category"`
	Disabled       Optional[bool]           `json:"disabled"`
	ExpirationTime Optional[time.Time]      `json:"expirationTime"`
	Attributes     Optional[map[string]any] `json:"attributes"`
}

// MaxAttributesBytes bounds custom attribute payloads.
const MaxAttributesBytes = 64 << 10

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

// Validate checks the input; create requires uniqueId and name.
func (in *DeviceInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.UniqueID.Set {
		u := str(in.UniqueID)
		v.Check(u != "", "uniqueId", "required")
		v.Check(utf8.RuneCountInString(u) <= 128, "uniqueId", "at most 128 characters")
		v.Check(!strings.ContainsAny(u, " \t\r\n"), "uniqueId", "must not contain whitespace")
	}
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "", "name", "required")
		v.Check(utf8.RuneCountInString(n) <= 200, "name", "at most 200 characters")
	}
	for f, o := range map[string]Optional[string]{"phone": in.Phone, "model": in.Model, "contact": in.Contact} {
		v.Check(utf8.RuneCountInString(str(o)) <= 200, f, "at most 200 characters")
	}
	if in.Category.Set {
		v.Check(validCategory(str(in.Category)), "category", "unknown category")
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// GroupInput is used for group create/update.
type GroupInput struct {
	Name       Optional[string]         `json:"name"`
	ParentID   Optional[uuid.UUID]      `json:"parentId"`
	Attributes Optional[map[string]any] `json:"attributes"`
}

// Validate checks group input.
func (in *GroupInput) Validate(create bool) error {
	var v httpx.Validation
	if create || in.Name.Set {
		n := str(in.Name)
		v.Check(n != "", "name", "required")
		v.Check(utf8.RuneCountInString(n) <= 200, "name", "at most 200 characters")
	}
	if in.Attributes.Set && in.Attributes.Value != nil {
		b, _ := json.Marshal(*in.Attributes.Value)
		v.Check(len(b) <= MaxAttributesBytes, "attributes", "too large")
	}
	return v.Err()
}

// ListFilter filters device listings.
type ListFilter struct {
	Query    string
	GroupID  *uuid.UUID
	Status   string
	UniqueID string
	IDs      []uuid.UUID
	Page     httpx.Page
}

// ImportRow is one bulk import diagnostic. Failed rows carry the English
// message plus the stable error code, field errors (validation) or details
// (e.g. quota) of the underlying API error so clients can localise them.
type ImportRow struct {
	Row      int                `json:"row"`
	UniqueID string             `json:"uniqueId"`
	Status   string             `json:"status"` // created|updated|unchanged|error
	Message  string             `json:"message,omitempty"`
	Code     string             `json:"code,omitempty"`
	Fields   []httpx.FieldError `json:"fields,omitempty"`
	Details  any                `json:"details,omitempty"`
	DeviceID *uuid.UUID         `json:"deviceId,omitempty"`
}

// ImportReport summarises a bulk import.
type ImportReport struct {
	DryRun  bool `json:"dryRun"`
	Created int  `json:"created"`
	Updated int  `json:"updated"`
	// Unchanged counts rows matching an existing device exactly (not written).
	Unchanged int         `json:"unchanged"`
	Errors    int         `json:"errors"`
	Rows      []ImportRow `json:"rows"`
}
