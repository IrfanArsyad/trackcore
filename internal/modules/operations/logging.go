package operations

import (
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"

	"trackcore/internal/core/config"
)

// Redacted replaces sensitive log values.
const Redacted = "[REDACTED]"

// sensitiveKey matches attribute keys whose values must never be logged.
var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|passphrase|secret|token|authorization|cookie|api[_-]?key|private[_-]?key|dsn|credential|signature|totp)`)

var (
	urlPassword  = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+:)[^\s@/]+@`)
	kvPassword   = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|secret[_-]?key)=([^\s&;]+)`)
	bearerHeader = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
)

// RedactString masks credentials embedded in free text: URL user-info
// passwords (postgres://u:p@h), key=value secrets (DSNs, query strings)
// and Authorization header values.
func RedactString(s string) string {
	if s == "" {
		return s
	}
	s = urlPassword.ReplaceAllString(s, "${1}"+Redacted+"@")
	s = kvPassword.ReplaceAllString(s, "${1}="+Redacted)
	s = bearerHeader.ReplaceAllString(s, "${1} "+Redacted)
	return s
}

// SensitiveKey reports whether an attribute key names a secret.
func SensitiveKey(k string) bool { return sensitiveKey.MatchString(k) }

// redactAttr is a slog ReplaceAttr hook.
func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if SensitiveKey(a.Key) {
		if a.Value.Kind() == slog.KindString && a.Value.String() == "" {
			return a
		}
		return slog.String(a.Key, Redacted)
	}
	switch a.Value.Kind() {
	case slog.KindString:
		a.Value = slog.StringValue(RedactString(a.Value.String()))
	case slog.KindAny:
		switch v := a.Value.Any().(type) {
		case error:
			a.Value = slog.StringValue(RedactString(v.Error()))
		case fmt.Stringer:
			a.Value = slog.StringValue(RedactString(v.String()))
		}
	}
	return a
}

// ParseLevel maps logging.level to a slog level.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("invalid log level %q", s)
}

// NewLogger builds the process logger from logging.* config: JSON (default)
// or text lines on w, level filtering, static service/version attributes,
// and redaction of secrets by key name and inside string/error values.
// The standard keys are time, level, msg; request logs add requestId.
func NewLogger(c config.LoggingConfig, w io.Writer, version string) (*slog.Logger, error) {
	lvl, err := ParseLevel(c.Level)
	if err != nil {
		return nil, err
	}
	opts := &slog.HandlerOptions{Level: lvl, ReplaceAttr: redactAttr}
	var h slog.Handler
	switch strings.ToLower(c.Format) {
	case "", "json":
		h = slog.NewJSONHandler(w, opts)
	case "text":
		h = slog.NewTextHandler(w, opts)
	default:
		return nil, fmt.Errorf("invalid log format %q (json|text)", c.Format)
	}
	if version == "" {
		version = "dev"
	}
	return slog.New(h).With("service", "trackcore", "version", version), nil
}
