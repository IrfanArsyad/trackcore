package poi

import (
	"time"

	"github.com/google/uuid"
)

// POI is a tenant point of interest.
type POI struct {
	ID          uuid.UUID      `json:"id"`
	LegacyID    int64          `json:"legacyId"`
	TenantID    uuid.UUID      `json:"-"`
	Name        string         `json:"name"`
	Category    string         `json:"category"`
	Description string         `json:"description"`
	Latitude    float64        `json:"latitude"`
	Longitude   float64        `json:"longitude"`
	Attributes  map[string]any `json:"attributes"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// Layer is an external overlay map layer (tile URL template).
type Layer struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"` // xyz | wms
	URLTemplate string    `json:"urlTemplate"`
	Attribution string    `json:"attribution"`
	MinZoom     int       `json:"minZoom"`
	MaxZoom     int       `json:"maxZoom"`
	Opacity     float64   `json:"opacity"`
	Enabled     bool      `json:"enabled"`
	Position    int       `json:"position"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// BBox is a WGS84 bounding box.
type BBox struct {
	MinLon, MinLat, MaxLon, MaxLat float64
}
