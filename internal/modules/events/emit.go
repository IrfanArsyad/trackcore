package events

// Helpers for modules that emit events through contracts.EventEmitter
// (TC-13-007). They build NewEvent values with stable dedupe keys so that a
// retried outbox delivery, a replayed command result or a re-evaluated
// maintenance threshold never creates a second event.

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// MaintenanceEvent builds the maintenance event for one threshold crossing
// of a maintenance item. period is the crossed period index (e.g.
// floor((value-start)/period)), so each due period yields exactly one event.
// Upstream: org.traccar.handler.events.MaintenanceEventHandler.
func MaintenanceEvent(tenant, device, maintenanceID uuid.UUID, positionID *int64, period int64, at time.Time,
	attrs map[string]any) contracts.NewEvent {
	a := map[string]any{}
	for k, v := range attrs {
		a[k] = v
	}
	a["period"] = period
	mid := maintenanceID
	return contracts.NewEvent{TenantID: tenant, DeviceID: device, Type: contracts.EventMaintenance,
		Key:       fmt.Sprintf("maintenance:%s:%s:%d", device, maintenanceID, period),
		EventTime: at.UTC(), PositionID: positionID, MaintenanceID: &mid, Attributes: a}
}

// MaxCommandResultLength bounds the stored command result text.
const MaxCommandResultLength = 4096

// CommandResultEvent builds the commandResult event for a command. Each
// command produces at most one result event, keyed by the command id.
// Upstream: org.traccar.handler.events.CommandResultEventHandler (attribute "result").
func CommandResultEvent(tenant, device, commandID uuid.UUID, result string, positionID *int64, at time.Time) contracts.NewEvent {
	result = strings.TrimSpace(result)
	if len(result) > MaxCommandResultLength {
		result = result[:MaxCommandResultLength]
	}
	return contracts.NewEvent{TenantID: tenant, DeviceID: device, Type: contracts.EventCommandResult,
		Key:       fmt.Sprintf("commandResult:%s:%s", device, commandID),
		EventTime: at.UTC(), PositionID: positionID,
		Attributes: map[string]any{"result": result, "commandId": commandID.String()}}
}

// QueuedCommandSentEvent builds the queuedCommandSent event emitted when an
// offline-queued command was delivered to the device.
func QueuedCommandSentEvent(tenant, device, commandID uuid.UUID, at time.Time) contracts.NewEvent {
	return contracts.NewEvent{TenantID: tenant, DeviceID: device, Type: contracts.EventQueuedCommandSent,
		Key:       fmt.Sprintf("queuedCommandSent:%s:%s", device, commandID),
		EventTime: at.UTC(), Attributes: map[string]any{"commandId": commandID.String()}}
}
