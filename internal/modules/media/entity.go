package media

import (
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Sources of media.
const (
	SourceDevice = "device" // protocol decoder ingestion (contracts.MediaStore)
	SourceUpload = "upload" // multipart upload API
)

// Media is the persisted metadata row.
type Media struct {
	ID          uuid.UUID  `json:"id"`
	TenantID    uuid.UUID  `json:"-"`
	DeviceID    uuid.UUID  `json:"deviceId"`
	ContentType string     `json:"contentType"`
	Name        string     `json:"name"`
	Size        int64      `json:"size"`
	SHA256      string     `json:"sha256"`
	Storage     string     `json:"storage"`
	StorageKey  string     `json:"-"`
	Source      string     `json:"source"`
	PositionID  *int64     `json:"positionId,omitempty"`
	UploadedBy  *uuid.UUID `json:"uploadedBy,omitempty"`
	CapturedAt  time.Time  `json:"capturedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// Info converts to the shared contract.
func (m *Media) Info() contracts.MediaInfo {
	return contracts.MediaInfo{ID: m.ID, TenantID: m.TenantID, DeviceID: m.DeviceID, ContentType: m.ContentType,
		Name: m.Name, Size: m.Size, SHA256: m.SHA256, PositionID: m.PositionID, CreatedAt: m.CapturedAt}
}

// Usage is the tenant storage usage report.
type Usage struct {
	Bytes         int64 `json:"bytes"`
	Files         int64 `json:"files"`
	QuotaBytes    int64 `json:"quotaBytes"` // 0 = unlimited
	MaxFileBytes  int64 `json:"maxFileBytes"`
	RetentionDays int   `json:"retentionDays"` // 0 = keep forever
}

// Limits are the upload constraints any authenticated user may read to
// validate uploads client-side (GET /media/limits). Tenant usage figures
// stay admin-only (GET /media/usage).
type Limits struct {
	MaxFileBytes  int64    `json:"maxFileBytes"`
	ContentTypes  []string `json:"contentTypes"`  // sniffed whitelist, sorted
	Extensions    []string `json:"extensions"`    // matching file extensions, sorted
	RetentionDays int      `json:"retentionDays"` // 0 = keep forever
	QuotaLimited  bool     `json:"quotaLimited"`  // a tenant quota applies (value admin-only)
}

// ListFilter filters media listings.
type ListFilter struct {
	DeviceID *uuid.UUID
	From, To time.Time
	Limit    int
	Offset   int
}
