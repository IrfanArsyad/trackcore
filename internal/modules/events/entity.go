package events

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// snapshot is the compact copy of the last in-order position kept in
// event_device_state; detectors compare the current position with it
// (upstream "lastPosition").
type snapshot struct {
	ID            int64           `json:"id"`
	FixTime       time.Time       `json:"fixTime"`
	Speed         float64         `json:"speed"`
	Latitude      float64         `json:"lat"`
	Longitude     float64         `json:"lon"`
	TotalDistance float64         `json:"totalDistance"`
	Ignition      *bool           `json:"ignition,omitempty"`
	Fuel          *float64        `json:"fuel,omitempty"`
	Alarm         string          `json:"alarm,omitempty"`
	Driver        *string         `json:"driverUniqueId,omitempty"`
	Custom        map[string]bool `json:"custom,omitempty"`
	// Motion is the upstream KEY_MOTION flag of the position (see positionMotion).
	Motion bool `json:"motion,omitempty"`
}

// motionState mirrors upstream MotionState (old trip logic).
type motionState struct {
	Streak     bool       `json:"streak"`
	State      bool       `json:"state"`
	PositionID int64      `json:"positionId,omitempty"`
	Time       *time.Time `json:"time,omitempty"`
	Distance   float64    `json:"distance,omitempty"`
}

// overspeedState mirrors upstream OverspeedState.
type overspeedState struct {
	Active     bool       `json:"active"`
	Since      *time.Time `json:"since,omitempty"`
	GeofenceID *uuid.UUID `json:"geofenceId,omitempty"`
}

// deviceState is the JSON document stored in event_device_state.state.
type deviceState struct {
	Last *snapshot `json:"last,omitempty"`
	// Motion is the legacy (report.trip.newLogic=false) MotionProcessor state.
	Motion motionState `json:"motion"`
	// NewMotion is the default NewMotionProcessor state (streak, event
	// position, bounded position deque).
	NewMotion newMotionState `json:"newMotion"`
	Overspeed overspeedState `json:"overspeed"`
}

// stateRow is one event_device_state row.
type stateRow struct {
	TenantID    uuid.UUID
	DeviceID    uuid.UUID
	LastFix     *time.Time
	LastPosID   *int64
	State       deviceState
	LastSeenAt  *time.Time
	LastStatus  string
	InactiveKey *string
}

// isNewer reports whether p orders strictly after the last processed
// position by (fixTime, id), the PositionReader.Range ordering.
func (r *stateRow) isNewer(p contracts.Position) bool {
	if r.LastFix == nil || r.LastPosID == nil {
		return true
	}
	f := p.FixTime.UTC()
	if f.After(*r.LastFix) {
		return true
	}
	return f.Equal(*r.LastFix) && p.ID > *r.LastPosID
}

func snapshotOf(p contracts.Position, customKeys []string) *snapshot {
	s := &snapshot{ID: p.ID, FixTime: p.FixTime.UTC(), Speed: p.Speed, Latitude: p.Latitude, Longitude: p.Longitude,
		TotalDistance: p.TotalDistance}
	if v, ok := boolAttr(p.Attributes, "ignition"); ok {
		s.Ignition = &v
	}
	if v, ok := numAttr(p.Attributes, "fuel"); ok {
		s.Fuel = &v
	}
	if v, ok := p.Attributes["alarm"].(string); ok {
		s.Alarm = v
	}
	if v, ok := stringAttr(p.Attributes, "driverUniqueId"); ok {
		s.Driver = &v
	}
	if len(customKeys) > 0 {
		s.Custom = map[string]bool{}
		for _, k := range customKeys {
			if v, ok := boolAttr(p.Attributes, k); ok && v {
				s.Custom[k] = true
			}
		}
	}
	return s
}

// ---------------------------------------------------------------- attribute helpers

// numAttr reads a numeric attribute (JSON number, integer or numeric string).
func numAttr(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	return toNum(m[key])
}

func toNum(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

// boolAttr reads a boolean attribute (bool, number != 0, "true"/"1"/"false"/"0").
func boolAttr(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	return toBool(m[key])
}

func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
		return false, false
	}
	if f, ok := toNum(v); ok {
		return f != 0, true
	}
	return false, false
}

func stringAttr(m map[string]any, key string) (string, bool) {
	if m == nil {
		return "", false
	}
	switch x := m[key].(type) {
	case string:
		return x, x != ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case int:
		return strconv.Itoa(x), true
	}
	return "", false
}

// listAttr reads a comma-separated string or JSON array of strings.
func listAttr(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	var raw []string
	switch x := m[key].(type) {
	case string:
		raw = strings.Split(x, ",")
	case []any:
		for _, v := range x {
			if s, ok := v.(string); ok {
				raw = append(raw, s)
			}
		}
	case []string:
		raw = x
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 128 || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// ---------------------------------------------------------------- geo

const earthRadius = 6378137.0 // upstream DistanceCalculator.EQUATORIAL_EARTH_RADIUS

// distance is the haversine distance in metres.
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.DistanceCalculator
// @45ae7321fe56688ca26f2f5b62e6dbb7a4737562.
func distance(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dlon := (lon2 - lon1) * rad
	dlat := (lat2 - lat1) * rad
	sdlat, sdlon := math.Sin(dlat/2), math.Sin(dlon/2)
	a := sdlat*sdlat + math.Cos(lat1*rad)*math.Cos(lat2*rad)*sdlon*sdlon
	return earthRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
