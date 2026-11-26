// Package audit records security-relevant actions in audit_log.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Outcomes.
const (
	Success = "success"
	Denied  = "denied"
	Failure = "failure"
)

// Entry is one audit record.
type Entry struct {
	TenantID   uuid.UUID // uuid.Nil = server-level
	ActorType  string    // user|token|system|device|share|anonymous
	ActorID    uuid.UUID
	Action     string // e.g. "device.create", "command.dispatch", "session.login"
	ObjectType string
	ObjectID   string
	Outcome    string
	Details    map[string]any
}

// FromContext pre-fills actor fields from the request principal.
func FromContext(ctx context.Context, action, objectType, objectID string) Entry {
	e := Entry{Action: action, ObjectType: objectType, ObjectID: objectID, Outcome: Success, ActorType: "anonymous"}
	if p, ok := auth.FromContext(ctx); ok {
		e.TenantID, e.ActorID = p.TenantID, p.UserID
		switch p.Method {
		case auth.MethodToken:
			e.ActorType = "token"
		case auth.MethodSystem:
			e.ActorType = "system"
		default:
			e.ActorType = "user"
		}
	}
	return e
}

// Record inserts the entry using q (pass the business transaction so the
// audit row commits atomically with the change).
func Record(ctx context.Context, q database.Querier, e Entry) error {
	if e.Outcome == "" {
		e.Outcome = Success
	}
	if e.ActorType == "" {
		e.ActorType = "system"
	}
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	b, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("audit: details: %w", err)
	}
	var tenant, actor any
	if e.TenantID != uuid.Nil {
		tenant = e.TenantID
	}
	if e.ActorID != uuid.Nil {
		actor = e.ActorID
	}
	ip := httpx.ClientIP(ctx)
	_, err = q.Exec(ctx, `INSERT INTO audit_log (tenant_id, actor_type, actor_id, action, object_type, object_id, outcome, ip, request_id, details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,nullif($8,''),nullif($9,''),$10)`,
		tenant, e.ActorType, actor, e.Action, e.ObjectType, e.ObjectID, e.Outcome, ip, httpx.RequestID(ctx), b)
	if err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	return nil
}
