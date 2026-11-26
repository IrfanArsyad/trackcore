// Package httpx contains HTTP helpers shared by all modules: the native
// error envelope {"error":{"code","message","requestId","details"}}, bounded
// JSON decoding, pagination, time parsing and middleware.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Error is a typed API error.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.Message + ": " + e.cause.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

// WithCause attaches an internal cause (never sent to clients).
func (e *Error) WithCause(err error) *Error { c := *e; c.cause = err; return &c }

// WithDetails attaches client-visible details.
func (e *Error) WithDetails(d any) *Error { c := *e; c.Details = d; return &c }

// Is matches by code so errors.Is(err, httpx.ErrNotFound) works for copies.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinel errors.
var (
	ErrUnauthenticated = &Error{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	ErrForbidden       = &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "permission denied"}
	ErrNotFound        = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "resource not found"}
	ErrConflict        = &Error{Status: http.StatusConflict, Code: "conflict", Message: "resource conflict"}
	ErrValidation      = &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "validation failed"}
	ErrBadRequest      = &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "malformed request"}
	ErrTooLarge        = &Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "request body too large"}
	ErrRateLimited     = &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests"}
	ErrQuotaExceeded   = &Error{Status: http.StatusForbidden, Code: "quota_exceeded", Message: "quota exceeded"}
	ErrCSRF            = &Error{Status: http.StatusForbidden, Code: "csrf_failed", Message: "missing or invalid CSRF token"}
	ErrUnavailable     = &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "service unavailable"}
	ErrInternal        = &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error"}
	ErrPrecondition    = &Error{Status: http.StatusPreconditionFailed, Code: "precondition_failed", Message: "precondition failed"}
	ErrNotImplemented  = &Error{Status: http.StatusNotImplemented, Code: "not_implemented", Message: "not implemented"}
)

// FieldError describes one invalid field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Validation collects field errors.
type Validation struct{ Fields []FieldError }

// Add records a problem.
func (v *Validation) Add(field, msg string) { v.Fields = append(v.Fields, FieldError{field, msg}) }

// Addf records a formatted problem.
func (v *Validation) Addf(field, format string, args ...any) {
	v.Add(field, fmt.Sprintf(format, args...))
}

// Check records msg when cond is false.
func (v *Validation) Check(cond bool, field, msg string) {
	if !cond {
		v.Add(field, msg)
	}
}

// Err returns an ErrValidation with details, or nil.
func (v *Validation) Err() error {
	if len(v.Fields) == 0 {
		return nil
	}
	return ErrValidation.WithDetails(v.Fields)
}

// Invalid is a shortcut for a single-field validation error.
func Invalid(field, msg string) error {
	return ErrValidation.WithDetails([]FieldError{{field, msg}})
}

// Forbidden returns ErrForbidden with a specific message.
func Forbidden(msg string) error { e := *ErrForbidden; e.Message = msg; return &e }

// Conflict returns ErrConflict with a specific message.
func Conflict(msg string) error { e := *ErrConflict; e.Message = msg; return &e }

// BadRequest returns ErrBadRequest with a specific message.
func BadRequest(msg string) error { e := *ErrBadRequest; e.Message = msg; return &e }

// NotFound returns ErrNotFound naming the resource.
func NotFound(what string) error { e := *ErrNotFound; e.Message = what + " not found"; return &e }

// Unavailable returns ErrUnavailable with a message.
func Unavailable(msg string) error { e := *ErrUnavailable; e.Message = msg; return &e }

type envelope struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"requestId"`
		Details   any    `json:"details,omitempty"`
	} `json:"error"`
}

// AsError maps any error to an *Error. pgx.ErrNoRows maps to not found;
// context cancellation maps to 499-like unavailable; everything else is internal.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Status: http.StatusGatewayTimeout, Code: "timeout", Message: "request timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Status: 499, Code: "canceled", Message: "request canceled"}
	}
	return ErrInternal
}

// WriteError writes the error envelope. Internal causes are logged, never
// returned to the client.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := AsError(err)
	rid := RequestID(r.Context())
	if e.Status >= 500 && e.Status != http.StatusServiceUnavailable {
		slog.ErrorContext(r.Context(), "request failed", "requestId", rid, "method", r.Method, "path", r.URL.Path, "err", err)
	}
	var env envelope
	env.Error.Code, env.Error.Message, env.Error.RequestID, env.Error.Details = e.Code, e.Message, rid, e.Details
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	status := e.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}
