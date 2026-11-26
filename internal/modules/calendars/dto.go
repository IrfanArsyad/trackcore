package calendars

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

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

// Input is used for create (name and data required) and update (present fields).
type Input struct {
	Name       Optional[string]         `json:"name"`
	Data       Optional[string]         `json:"data"`
	Attributes Optional[map[string]any] `json:"attributes"`
}

// MaxAttributesBytes bounds custom attribute payloads.
const MaxAttributesBytes = 64 << 10

func str(o Optional[string]) string {
	if o.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.Value)
}

// Validate checks field shapes and parses the iCalendar data. It returns
// the parsed schedule when data is present.
func (in *Input) Validate(create bool) (*Schedule, error) {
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
	var sched *Schedule
	if create || in.Data.Set {
		if in.Data.Value == nil || strings.TrimSpace(*in.Data.Value) == "" {
			v.Add("data", "required")
		} else {
			s, err := Parse(*in.Data.Value)
			if err != nil {
				addParseProblems(&v, err)
			}
			sched = s
		}
	}
	return sched, v.Err()
}

func addParseProblems(v *httpx.Validation, err error) {
	var pe *ParseError
	if errors.As(err, &pe) {
		for _, p := range pe.Problems {
			v.Add("data", p)
		}
		return
	}
	v.Add("data", err.Error())
}

// CheckInput is the POST /calendars/{id}/check body; Time defaults to now.
type CheckInput struct {
	Time *time.Time `json:"time"`
}
