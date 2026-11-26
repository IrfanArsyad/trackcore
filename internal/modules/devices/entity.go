package devices

import (
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// Device is the persisted device entity.
type Device struct {
	ID             uuid.UUID      `json:"id"`
	LegacyID       int64          `json:"legacyId"`
	TenantID       uuid.UUID      `json:"-"`
	UniqueID       string         `json:"uniqueId"`
	Name           string         `json:"name"`
	GroupID        *uuid.UUID     `json:"groupId"`
	CalendarID     *uuid.UUID     `json:"calendarId"`
	Protocol       *string        `json:"protocol"`
	Phone          string         `json:"phone"`
	Model          string         `json:"model"`
	Contact        string         `json:"contact"`
	Category       string         `json:"category"`
	Disabled       bool           `json:"disabled"`
	ExpirationTime *time.Time     `json:"expirationTime"`
	Status         string         `json:"status"`
	LastUpdate     *time.Time     `json:"lastUpdate"`
	Attributes     map[string]any `json:"attributes"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

// Expired reports whether the device expiration time has passed.
func (d *Device) Expired(now time.Time) bool {
	return d.ExpirationTime != nil && !d.ExpirationTime.After(now)
}

// Info converts to the shared read model.
func (d *Device) Info() contracts.DeviceInfo {
	proto := ""
	if d.Protocol != nil {
		proto = *d.Protocol
	}
	return contracts.DeviceInfo{ID: d.ID, LegacyID: d.LegacyID, TenantID: d.TenantID, UniqueID: d.UniqueID, Name: d.Name,
		GroupID: d.GroupID, CalendarID: d.CalendarID, Protocol: proto, Phone: d.Phone, Model: d.Model,
		Contact: d.Contact, Category: d.Category, Disabled: d.Disabled, ExpirationTime: d.ExpirationTime,
		Status: d.Status, LastUpdate: d.LastUpdate, Attributes: d.Attributes, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

// Ref converts to the minimal hot-path reference.
func (d *Device) Ref(now time.Time) contracts.DeviceRef {
	return contracts.DeviceRef{TenantID: d.TenantID, DeviceID: d.ID, UniqueID: d.UniqueID, Name: d.Name,
		GroupID: d.GroupID, Disabled: d.Disabled, Expired: d.Expired(now)}
}

// Group is a nested device group.
type Group struct {
	ID         uuid.UUID      `json:"id"`
	LegacyID   int64          `json:"legacyId"`
	TenantID   uuid.UUID      `json:"-"`
	Name       string         `json:"name"`
	ParentID   *uuid.UUID     `json:"parentId"`
	Attributes map[string]any `json:"attributes"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

// Categories are the upstream device icon categories.
var Categories = []string{"default", "animal", "bicycle", "boat", "bus", "car", "camper", "crane", "helicopter",
	"motorcycle", "offroad", "person", "pickup", "plane", "ship", "tractor", "train", "tram", "trolleybus", "truck", "van", "scooter"}

func validCategory(c string) bool {
	if c == "" {
		return true
	}
	for _, x := range Categories {
		if x == c {
			return true
		}
	}
	return false
}
