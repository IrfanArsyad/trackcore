package compatibility

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
	"trackcore/internal/protocol"
)

// UpstreamTimeLayout is the Jackson date format of Traccar 6.17.0
// ("2026-11-26T14:09:56.585+00:00", always UTC).
const UpstreamTimeLayout = "2006-01-02T15:04:05.000-07:00"

// FormatTime formats t as upstream does (UTC, millisecond precision).
func FormatTime(t time.Time) string { return t.UTC().Format(UpstreamTimeLayout) }

// upTime converts a native RFC 3339 value to the upstream format (nil stays nil).
func upTime(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	t, err := httpx.ParseTime(s)
	if err != nil {
		return s
	}
	return FormatTime(t)
}

// ParseUpstreamTime accepts upstream ISO 8601 variants (Z, +00:00, +0000,
// with or without milliseconds) and returns UTC.
func ParseUpstreamTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	// form-encoded "+" arrives as a space
	if i := strings.LastIndex(s, " "); i > 10 {
		s = s[:i] + "+" + s[i+1:]
	}
	if t, err := httpx.ParseTime(s); err == nil {
		return t, nil
	}
	for _, l := range []string{"2006-01-02T15:04:05.000Z0700", "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05", "2006-01-02T15:04:05.000"} {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), nil
		}
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMilli(ms).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q", s)
}

// Knots converts m/s to knots (UnitsConverter.knotsFromMps ratio).
func Knots(mps float64) float64 { return protocol.KnotsFromMps(mps) }

// Mps converts knots to m/s.
func Mps(kn float64) float64 { return protocol.MpsFromKnots(kn) }

// num reads a JSON number.
func num(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func numOr(v any, def float64) float64 {
	if f, ok := num(v); ok {
		return f
	}
	return def
}

// int64Of reads an integral JSON number (or numeric string).
func int64Of(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return int64(f)
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case string:
		i, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return i
	}
	return 0
}

func strOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}

func boolOf(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1"
	}
	return false
}

// nullable returns nil for empty strings (upstream null for unset text).
func nullable(v any) any {
	if s, ok := v.(string); ok && s == "" {
		return nil
	}
	return v
}

func uuidOf(v any) uuid.UUID {
	s, _ := v.(string)
	id, _ := uuid.Parse(s)
	return id
}

func mapOf(v any) obj {
	if m, ok := v.(map[string]any); ok && m != nil {
		return m
	}
	return obj{}
}

func copyMap(m obj) obj {
	out := make(obj, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// jnum keeps numbers JSON-friendly (NaN/Inf are not representable).
func jnum(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0.0
	}
	return f
}

// decodeUpstream reads an upstream JSON body (lenient: unknown fields kept).
func decodeUpstream(w http.ResponseWriter, r *http.Request, v any, max int64) error {
	if max <= 0 {
		max = 2 << 20
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		return httpx.ErrTooLarge
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return httpx.BadRequest("request body is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return httpx.BadRequest("malformed JSON: " + err.Error())
	}
	return nil
}

// ---------------------------------------------------------------- translation context

// xf carries per-request translation state (principal tenant id cache).
type xf struct {
	ctx context.Context
	ids *idCache
}

func (m *Module) xf(r *http.Request) *xf {
	c := rc(r.Context())
	return &xf{ctx: r.Context(), ids: c.ids}
}

// legacy maps a native UUID reference to the upstream numeric id (0 = none).
func (x *xf) legacy(k Kind, v any) int64 {
	id := uuidOf(v)
	if id == uuid.Nil {
		return 0
	}
	l, err := x.ids.Legacy(x.ctx, k, id)
	if err != nil {
		return 0
	}
	return l
}

// ref maps an upstream numeric reference to a native UUID value (nil = none).
func (x *xf) ref(k Kind, v any) (any, error) {
	l := int64Of(v)
	if l <= 0 {
		return nil, nil
	}
	id, err := x.ids.UUID(x.ctx, k, l)
	if err != nil {
		return nil, err
	}
	return id.String(), nil
}

// uuid maps an upstream numeric id (required) to its UUID.
func (x *xf) uuid(k Kind, legacy int64) (uuid.UUID, error) { return x.ids.UUID(x.ctx, k, legacy) }

// prefetch batch-resolves UUID references found under the given fields.
func (x *xf) prefetch(items []obj, fields map[string]Kind) {
	by := map[Kind][]uuid.UUID{}
	for _, it := range items {
		for f, k := range fields {
			switch v := it[f].(type) {
			case string:
				if id := uuidOf(v); id != uuid.Nil {
					by[k] = append(by[k], id)
				}
			case []any:
				for _, e := range v {
					if id := uuidOf(e); id != uuid.Nil {
						by[k] = append(by[k], id)
					}
				}
			}
		}
	}
	for k, ids := range by {
		_, _ = x.ids.LegacyMany(x.ctx, k, ids)
	}
}

// legacyList maps a UUID array to upstream ids (null when empty, as upstream).
func (x *xf) legacyList(k Kind, v any) any {
	arr, _ := v.([]any)
	if len(arr) == 0 {
		return nil
	}
	out := make([]int64, 0, len(arr))
	for _, e := range arr {
		if l := x.legacy(k, e); l > 0 {
			out = append(out, l)
		}
	}
	return out
}
