package attributes

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// AttributeInput is the create/replace body of a computed attribute.
type AttributeInput struct {
	Description string `json:"description"`
	Attribute   string `json:"attribute"`
	Expression  string `json:"expression"`
	Type        string `json:"type"`
	Priority    int    `json:"priority"`
}

var attributeKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)

// Normalize trims fields.
func (in *AttributeInput) Normalize() {
	in.Description = strings.TrimSpace(in.Description)
	in.Attribute = strings.TrimSpace(in.Attribute)
	in.Type = strings.TrimSpace(in.Type)
}

// Validate checks structural constraints (the expression is compiled separately).
func (in *AttributeInput) Validate(maxExpr int) error {
	var v httpx.Validation
	v.Check(utf8.RuneCountInString(in.Description) <= 4000, "description", "at most 4000 characters")
	v.Check(attributeKey.MatchString(in.Attribute), "attribute", "must start with a letter and contain only letters, digits, '_', '.', '-' (max 128)")
	v.Check(strings.TrimSpace(in.Expression) != "", "expression", "required")
	v.Check(utf8.RuneCountInString(in.Expression) <= maxExpr, "expression", "too long")
	v.Check(validType(in.Type), "type", "must be number, boolean or string")
	v.Check(in.Priority >= -1000000 && in.Priority <= 1000000, "priority", "out of range")
	if want, ok := writableFields[in.Attribute]; ok && validType(in.Type) && want != in.Type {
		v.Add("type", "position field "+in.Attribute+" requires type "+want)
	}
	return v.Err()
}

// TestInput is the body of POST /attributes/computed/test.
type TestInput struct {
	DeviceID   uuid.UUID `json:"deviceId"`
	Expression string    `json:"expression"`
	Type       string    `json:"type"`
}

// TestResult is returned by the preview endpoint.
type TestResult struct {
	Result     any     `json:"result"`
	Type       string  `json:"type"`
	OutputType string  `json:"outputType"`
	CostUsed   uint64  `json:"costUsed"`
	DurationMs float64 `json:"durationMs"`
	PositionID int64   `json:"positionId"`
	Error      string  `json:"error,omitempty"`
}

// ConvertInput is the body of POST /attributes/computed/convert-jexl.
type ConvertInput struct {
	Expression string `json:"expression"`
	// Attribute is the optional target; results for "speed" are converted.
	Attribute string `json:"attribute"`
}

// ListFilter filters attribute listings.
type ListFilter struct {
	DeviceID *uuid.UUID
	GroupID  *uuid.UUID
	Page     httpx.Page
}
