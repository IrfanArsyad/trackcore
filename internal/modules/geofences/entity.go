package geofences

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Geofence is the persisted geofence (native API representation).
type Geofence struct {
	ID          uuid.UUID       `json:"id"`
	LegacyID    int64           `json:"legacyId"`
	TenantID    uuid.UUID       `json:"-"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Type        string          `json:"type"`
	Geometry    json.RawMessage `json:"geometry"` // GeoJSON (lon, lat)
	Area        string          `json:"area"`     // upstream WKT (lat lon)
	Radius      *float64        `json:"radius,omitempty"`
	Width       *float64        `json:"width,omitempty"`
	CalendarID  *uuid.UUID      `json:"calendarId"`
	SpeedLimit  *float64        `json:"speedLimit"` // m/s
	Attributes  map[string]any  `json:"attributes"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

// Info converts to the shared read model; speedLimit (m/s) is exposed in
// Attributes for the events overspeed detector.
func (g *Geofence) Info() contracts.GeofenceInfo {
	attrs := make(map[string]any, len(g.Attributes)+1)
	for k, v := range g.Attributes {
		attrs[k] = v
	}
	if g.SpeedLimit != nil {
		attrs["speedLimit"] = *g.SpeedLimit
	} else {
		delete(attrs, "speedLimit")
	}
	return contracts.GeofenceInfo{ID: g.ID, Name: g.Name, Description: g.Description, CalendarID: g.CalendarID, Attributes: attrs}
}

// Visit is one stay of a device inside a geofence.
type Visit struct {
	ID              uuid.UUID  `json:"id"`
	DeviceID        uuid.UUID  `json:"deviceId"`
	GeofenceID      uuid.UUID  `json:"geofenceId"`
	GeofenceName    string     `json:"geofenceName"`
	EnterTime       time.Time  `json:"enterTime"`
	ExitTime        *time.Time `json:"exitTime"`
	EnterPositionID int64      `json:"enterPositionId"`
	ExitPositionID  *int64     `json:"exitPositionId"`
	Duration        *int64     `json:"duration"` // seconds; null while open
	Open            bool       `json:"open"`
}

// VisitFilter selects visits overlapping [From, To).
type VisitFilter struct {
	DeviceIDs   []uuid.UUID
	GeofenceIDs []uuid.UUID // nil = all
	From, To    time.Time
	Limit       int
	Offset      int
}

// geofenceRow is a geofence evaluated against a position by the consumer.
type evalRow struct {
	ID          uuid.UUID
	Name        string
	CalendarID  *uuid.UUID
	Attributes  map[string]any
	Inside      bool // within the area
	WithinHyst  bool // within area + hysteresis
	HasState    bool
	StateInside bool
	EnteredAt   time.Time
	EnterPosID  int64
	DwellDone   bool
	Assigned    bool
}

func numAttr(m map[string]any, k string) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	}
	return 0
}
