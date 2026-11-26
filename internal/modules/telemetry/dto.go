package telemetry

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// CalibrationInput is the body of POST /telemetry/calibrations and
// PUT /telemetry/calibrations/{id} (full replacement; deviceId is immutable).
type CalibrationInput struct {
	DeviceID    uuid.UUID `json:"deviceId"`
	SourceKey   string    `json:"sourceKey"`
	TargetKey   string    `json:"targetKey"`
	Method      string    `json:"method"`
	Factor      *float64  `json:"factor"`
	Offset      *float64  `json:"offset"`
	Points      []Point   `json:"points"`
	Clamp       *bool     `json:"clamp"`
	Unit        string    `json:"unit"`
	Description string    `json:"description"`
	Enabled     *bool     `json:"enabled"`
}

var keyPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// Validate checks the input and returns the normalised calibration.
func (in *CalibrationInput) Validate() (*Calibration, error) {
	var v httpx.Validation
	c := &Calibration{
		DeviceID:    in.DeviceID,
		SourceKey:   strings.TrimSpace(in.SourceKey),
		TargetKey:   strings.TrimSpace(in.TargetKey),
		Method:      strings.TrimSpace(in.Method),
		Factor:      1,
		Clamp:       true,
		Enabled:     true,
		Unit:        strings.TrimSpace(in.Unit),
		Description: strings.TrimSpace(in.Description),
		Points:      []Point{},
	}
	if in.Factor != nil {
		c.Factor = *in.Factor
	}
	if in.Offset != nil {
		c.Offset = *in.Offset
	}
	if in.Clamp != nil {
		c.Clamp = *in.Clamp
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	v.Check(c.DeviceID != uuid.Nil, "deviceId", "required")
	v.Check(keyPattern.MatchString(c.SourceKey), "sourceKey", "must be an attribute key (letter first, max 64 of A-Z a-z 0-9 _ . -)")
	v.Check(keyPattern.MatchString(c.TargetKey), "targetKey", "must be an attribute key (letter first, max 64 of A-Z a-z 0-9 _ . -)")
	if c.TargetKey != "" {
		v.Check(c.TargetKey != c.SourceKey, "targetKey", "must differ from sourceKey (raw values are never overwritten)")
		v.Check(!IsCoreField(c.TargetKey), "targetKey", "must not be a core position field")
	}
	v.Check(utf8.RuneCountInString(c.Unit) <= 32, "unit", "at most 32 characters")
	v.Check(utf8.RuneCountInString(c.Description) <= 500, "description", "at most 500 characters")
	switch c.Method {
	case MethodLinear:
		v.Check(finite(c.Factor), "factor", "must be a finite number")
		v.Check(finite(c.Offset), "offset", "must be a finite number")
		v.Check(len(in.Points) == 0, "points", "only allowed for method table")
	case MethodTable:
		v.Check(in.Factor == nil && in.Offset == nil, "factor", "only allowed for method linear")
		switch {
		case len(in.Points) < MinTablePoints:
			v.Addf("points", "at least %d points required", MinTablePoints)
		case len(in.Points) > MaxTablePoints:
			v.Addf("points", "at most %d points allowed", MaxTablePoints)
		default:
			for i, p := range in.Points {
				if !finite(p[0]) || !finite(p[1]) {
					v.Add(fmt.Sprintf("points[%d]", i), "must be finite numbers")
					break
				}
				if i > 0 && p[0] <= in.Points[i-1][0] {
					v.Add(fmt.Sprintf("points[%d]", i), "x values must be strictly increasing")
					break
				}
			}
			c.Points = append([]Point(nil), in.Points...)
		}
		c.Factor, c.Offset = 1, 0
	default:
		v.Add("method", "must be linear or table")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	return c, nil
}

// SeriesQuery is GET /telemetry/series.
type SeriesQuery struct {
	DeviceID uuid.UUID
	Keys     []string
	From, To time.Time
	Bucket   time.Duration // 0 = raw points
}

// Series limits.
const (
	MaxSeriesKeys      = 10
	MaxSeriesBuckets   = 10000
	MinSeriesBucket    = time.Second
	MaxSeriesPositions = 200000
	seriesPageSize     = 1000
)

// SeriesPoint is one bucket (or one raw position). Value is null when the
// bucket/position has no data for the key; min/max/avg are null for
// non-numeric data or empty buckets.
type SeriesPoint struct {
	T     time.Time `json:"t"`
	Value any       `json:"value"`
	Min   *float64  `json:"min"`
	Max   *float64  `json:"max"`
	Avg   *float64  `json:"avg"`
	Count int       `json:"count"`
}

// Series is one key's data.
type Series struct {
	Key       string        `json:"key"`
	Unit      string        `json:"unit,omitempty"`
	ValueType string        `json:"valueType"`
	Category  string        `json:"category"`
	Known     bool          `json:"known"`
	Points    []SeriesPoint `json:"points"`
}

// SeriesResult is the response of GET /telemetry/series.
type SeriesResult struct {
	DeviceID  uuid.UUID `json:"deviceId"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Bucket    *int64    `json:"bucket"` // seconds; null for raw points
	Series    []Series  `json:"series"`
	Positions int       `json:"positions"`
	Truncated bool      `json:"truncated"`
}

// Validate checks series parameters against the maximum range.
func (q *SeriesQuery) Validate(maxRange time.Duration) error {
	var v httpx.Validation
	v.Check(q.DeviceID != uuid.Nil, "deviceId", "required")
	seen := map[string]bool{}
	keys := q.Keys[:0:0]
	for _, k := range q.Keys {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if !keyPattern.MatchString(k) {
			v.Add("keys", "invalid key "+truncate(k, 64))
			continue
		}
		keys = append(keys, k)
	}
	q.Keys = keys
	v.Check(len(q.Keys) > 0, "keys", "at least one key required")
	v.Check(len(q.Keys) <= MaxSeriesKeys, "keys", fmt.Sprintf("at most %d keys", MaxSeriesKeys))
	if !q.To.After(q.From) {
		v.Add("to", "must be after from")
	} else if maxRange > 0 && q.To.Sub(q.From) > maxRange {
		v.Add("to", fmt.Sprintf("range exceeds maximum of %s", maxRange))
	}
	if q.Bucket != 0 {
		if q.Bucket < MinSeriesBucket || q.Bucket%time.Second != 0 {
			v.Add("bucket", "must be a whole number of seconds >= 1s")
		} else if q.To.After(q.From) && bucketCount(q.From, q.To, q.Bucket) > MaxSeriesBuckets {
			v.Add("bucket", fmt.Sprintf("too many buckets (max %d); use a larger bucket", MaxSeriesBuckets))
		}
	}
	return v.Err()
}

func bucketCount(from, to time.Time, b time.Duration) int64 {
	d := to.Sub(from)
	n := int64(d / b)
	if d%b != 0 {
		n++
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
