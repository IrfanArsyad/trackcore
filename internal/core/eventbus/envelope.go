// Package eventbus defines the versioned domain event envelope
// (contracts/event-envelope.schema.json) and a bounded in-process
// publish/subscribe dispatcher for non-durable live fan-out.
//
// Durable, at-least-once delivery goes through internal/core/outbox; the bus
// is only used after commit for latency-sensitive consumers (WebSocket).
package eventbus

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Envelope is the canonical domain event envelope.
type Envelope struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Version    int             `json:"version"`
	TenantID   string          `json:"tenantId"`
	OccurredAt time.Time       `json:"occurredAt"`
	Data       json.RawMessage `json:"data"`
}

// New builds an envelope with a fresh ID. data is JSON-encoded and must
// encode to a JSON object.
func New(typ string, version int, tenantID uuid.UUID, occurred time.Time, data any) (Envelope, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, err
	}
	return NewWithID(uuid.NewString(), typ, version, tenantID, occurred, b)
}

// NewKeyed builds an envelope whose ID is derived deterministically from a
// stable event key so that replays deduplicate (UUIDv5 in a TrackCore namespace).
func NewKeyed(key, typ string, version int, tenantID uuid.UUID, occurred time.Time, data any) (Envelope, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, err
	}
	return NewWithID(KeyID(key).String(), typ, version, tenantID, occurred, b)
}

// Namespace for deterministic event IDs.
var Namespace = uuid.MustParse("6f1d8a4e-3c2b-4f7a-9d4e-1b2c3d4e5f60")

// KeyID returns the deterministic UUID for an event key.
func KeyID(key string) uuid.UUID { return uuid.NewSHA1(Namespace, []byte(key)) }

// NewWithID builds an envelope with an explicit ID and pre-encoded data.
func NewWithID(id, typ string, version int, tenantID uuid.UUID, occurred time.Time, data json.RawMessage) (Envelope, error) {
	e := Envelope{ID: id, Type: typ, Version: version, OccurredAt: occurred.UTC(), Data: data}
	if tenantID != uuid.Nil {
		e.TenantID = tenantID.String()
	}
	return e, e.Validate()
}

// Validate enforces the JSON schema contract.
func (e Envelope) Validate() error {
	switch {
	case e.ID == "":
		return errors.New("envelope: id required")
	case e.Type == "":
		return errors.New("envelope: type required")
	case e.Version < 1:
		return errors.New("envelope: version must be >= 1")
	case e.OccurredAt.IsZero():
		return errors.New("envelope: occurredAt required")
	case len(e.Data) == 0 || e.Data[0] != '{':
		return errors.New("envelope: data must be a JSON object")
	}
	return nil
}

// Tenant parses TenantID (uuid.Nil when empty/invalid).
func (e Envelope) Tenant() uuid.UUID {
	id, _ := uuid.Parse(e.TenantID)
	return id
}

// Decode unmarshals Data into v.
func (e Envelope) Decode(v any) error { return json.Unmarshal(e.Data, v) }
