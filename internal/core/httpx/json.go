package httpx

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// DefaultMaxBody bounds JSON request bodies.
const DefaultMaxBody = 1 << 20

// Decode reads a JSON body into v, rejecting unknown fields, trailing data
// and bodies larger than maxBytes (<=0 uses DefaultMaxBody).
func Decode(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	return decode(w, r, v, maxBytes, true)
}

// DecodeLenient is Decode but tolerates unknown fields (compatibility adapters).
func DecodeLenient(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	return decode(w, r, v, maxBytes, false)
}

func decode(w http.ResponseWriter, r *http.Request, v any, maxBytes int64, strict bool) error {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBody
	}
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return &Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "expected application/json"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		var se *json.SyntaxError
		var ute *json.UnmarshalTypeError
		switch {
		case errors.As(err, &mbe):
			return ErrTooLarge
		case errors.Is(err, io.EOF):
			return BadRequest("request body is empty")
		case errors.As(err, &se):
			return BadRequest(fmt.Sprintf("malformed JSON at offset %d", se.Offset))
		case errors.As(err, &ute):
			return Invalid(ute.Field, "must be "+ute.Type.String())
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return Invalid(strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`), "unknown field")
		default:
			return BadRequest("malformed JSON")
		}
	}
	if dec.More() {
		return BadRequest("request body must contain a single JSON value")
	}
	return nil
}

// JSON writes v with status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// OK writes 200 JSON.
func OK(w http.ResponseWriter, v any) { JSON(w, http.StatusOK, v) }

// Created writes 201 JSON.
func Created(w http.ResponseWriter, v any) { JSON(w, http.StatusCreated, v) }

// NoContent writes 204.
func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// List is the standard paginated list response.
type List[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
	Total      *int64 `json:"total,omitempty"`
}

// NewList ensures Items is never null.
func NewList[T any](items []T, next string) List[T] {
	if items == nil {
		items = []T{}
	}
	return List[T]{Items: items, NextCursor: next}
}

// Page is a bounded pagination request using opaque offset cursors.
type Page struct {
	Limit  int
	Offset int
}

// ParsePage parses ?limit=&cursor= with defaults and bounds.
func ParsePage(r *http.Request, def, max int) (Page, error) {
	p := Page{Limit: def}
	q := r.URL.Query()
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return p, Invalid("limit", "must be a positive integer")
		}
		p.Limit = n
	}
	if p.Limit > max {
		p.Limit = max
	}
	if c := q.Get("cursor"); c != "" {
		b, err := base64.RawURLEncoding.DecodeString(c)
		if err != nil {
			return p, Invalid("cursor", "invalid cursor")
		}
		n, err := strconv.Atoi(string(b))
		if err != nil || n < 0 {
			return p, Invalid("cursor", "invalid cursor")
		}
		p.Offset = n
	}
	return p, nil
}

// Next returns the cursor for the following page when the page was full.
// Callers should query Limit+1 rows and pass the fetched count.
func (p Page) Next(fetched int) string {
	if fetched <= p.Limit {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(p.Offset + p.Limit)))
}

// Trim cuts the extra probe row.
func Trim[T any](items []T, p Page) []T {
	if len(items) > p.Limit {
		return items[:p.Limit]
	}
	return items
}

// PathUUID parses a chi URL parameter as UUID.
func PathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, NotFound(name)
	}
	return id, nil
}

// QueryUUIDs parses repeated or comma-separated UUID query values.
func QueryUUIDs(r *http.Request, name string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, v := range r.URL.Query()[name] {
		for _, s := range strings.Split(v, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			id, err := uuid.Parse(s)
			if err != nil {
				return nil, Invalid(name, "invalid id "+s)
			}
			out = append(out, id)
		}
	}
	return out, nil
}

// QueryTime parses an ISO-8601 / RFC3339 timestamp query parameter.
func QueryTime(r *http.Request, name string, required bool) (time.Time, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		if required {
			return time.Time{}, Invalid(name, "required")
		}
		return time.Time{}, nil
	}
	t, err := ParseTime(s)
	if err != nil {
		return time.Time{}, Invalid(name, "must be ISO-8601 date-time")
	}
	return t, nil
}

// ParseTime accepts RFC3339 with or without fractional seconds, UTC normalised.
func ParseTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05Z0700", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid time %q", s)
}

// TimeRange parses from/to and enforces from < to and the max span.
func TimeRange(r *http.Request, max time.Duration) (from, to time.Time, err error) {
	if from, err = QueryTime(r, "from", true); err != nil {
		return
	}
	if to, err = QueryTime(r, "to", true); err != nil {
		return
	}
	if !to.After(from) {
		return from, to, Invalid("to", "must be after from")
	}
	if max > 0 && to.Sub(from) > max {
		return from, to, Invalid("to", fmt.Sprintf("range exceeds maximum of %s", max))
	}
	return from, to, nil
}

// QueryBool parses a boolean query parameter.
func QueryBool(r *http.Request, name string) bool {
	v := strings.ToLower(r.URL.Query().Get(name))
	return v == "true" || v == "1" || v == "yes"
}
