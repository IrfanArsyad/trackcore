package compatibility

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"trackcore/internal/core/httpx"
)

// Upstream error semantics (ResourceErrorHandler, SecurityRequestFilter):
//
//   - unauthenticated → 401 (WWW-Authenticate: Basic realm="api" when the
//     client accepts text/html);
//   - SecurityException (permission / restriction) and every other
//     non-WebApplicationException (validation, storage) → 400 with the
//     exception message as text/plain;
//   - missing object visible to an administrator → 404;
//   - unsupported operation → TrackCore answers 501 text/plain (upstream has
//     no equivalent because it implements every route).
//
// TrackCore never leaks object existence: for non-administrators a missing
// or invisible object is "<Type> access denied" (400) exactly like upstream
// checkPermission, for administrators 404.

func writeText(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if msg != "" {
		_, _ = w.Write([]byte(msg))
	}
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("WWW-Authenticate", `Basic realm="api"`)
	}
	writeText(w, http.StatusUnauthorized, "HTTP 401 Unauthorized")
}

func writeUpstreamError(w http.ResponseWriter, _ *http.Request, status int, msg string) {
	writeText(w, status, msg)
}

// writeUnsupported answers routes TrackCore does not implement (COVERAGE.csv).
func writeUnsupported(reason string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeText(w, http.StatusNotImplemented, "Unsupported by TrackCore: "+reason)
	}
}

// writeJSON writes an upstream JSON body.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func okJSON(w http.ResponseWriter, v any) { writeJSON(w, http.StatusOK, v) }

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// fail maps an adapter or native error to the upstream representation.
func (m *Module) fail(w http.ResponseWriter, r *http.Request, k Kind, err error) {
	var ne *nativeError
	if errors.As(err, &ne) {
		m.failStatus(w, r, k, ne.Status, ne.Code, ne.Message, ne.Details)
		return
	}
	e := httpx.AsError(err)
	if e.Status >= 500 && e.Status != 503 {
		m.log.ErrorContext(r.Context(), "compatibility: request failed", "path", r.URL.Path, "err", err)
	}
	m.failStatus(w, r, k, e.Status, e.Code, e.Message, nil)
}

func (m *Module) failStatus(w http.ResponseWriter, r *http.Request, k Kind, status int, code, msg string, details json.RawMessage) {
	switch {
	case status == http.StatusUnauthorized:
		writeUnauthorized(w, r)
	case status == http.StatusNotFound:
		if c := rc(r.Context()); c != nil && c.p.IsAdmin() {
			writeText(w, http.StatusNotFound, "")
			return
		}
		writeText(w, http.StatusBadRequest, accessDenied(k))
	case status == http.StatusForbidden:
		switch code {
		case "quota_exceeded":
			writeText(w, http.StatusBadRequest, "Manager access required")
		default:
			if msg == "" || msg == "permission denied" {
				msg = "Write access denied"
			}
			writeText(w, http.StatusBadRequest, msg)
		}
	case status == http.StatusUnprocessableEntity || status == http.StatusConflict || status == http.StatusBadRequest ||
		status == http.StatusUnsupportedMediaType || status == http.StatusPreconditionFailed:
		writeText(w, http.StatusBadRequest, validationMessage(msg, details))
	case status == http.StatusTooManyRequests, status == http.StatusRequestEntityTooLarge:
		writeText(w, status, msg)
	case status >= 500:
		writeText(w, status, msg)
	default:
		writeText(w, http.StatusBadRequest, msg)
	}
}

func accessDenied(k Kind) string {
	name := map[Kind]string{KindUser: "User", KindDevice: "Device", KindGroup: "Group", KindGeofence: "Geofence",
		KindCalendar: "Calendar", KindAttribute: "Attribute", KindDriver: "Driver", KindMaintenance: "Maintenance",
		KindNotification: "Notification", KindCommand: "Command", KindOrder: "Order", KindEvent: "Event",
		KindQueued: "QueuedCommand"}[k]
	if name == "" {
		name = "Object"
	}
	return name + " access denied"
}

// validationMessage flattens native field errors into one line.
func validationMessage(msg string, details json.RawMessage) string {
	var fields []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	}
	if len(details) > 0 && json.Unmarshal(details, &fields) == nil && len(fields) > 0 {
		parts := make([]string, 0, len(fields))
		for _, f := range fields {
			parts = append(parts, f.Field+": "+f.Message)
		}
		return msg + ": " + strings.Join(parts, "; ")
	}
	return msg
}
