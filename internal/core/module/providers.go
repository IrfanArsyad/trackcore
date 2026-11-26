package module

import (
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

// Optional capability interfaces discovered by the application wiring.
// A module implements only what it needs.

// ConsumerProvider registers durable outbox consumers.
type ConsumerProvider interface {
	Consumers() []outbox.Consumer
}

// JobProvider registers scheduled jobs.
type JobProvider interface {
	Jobs() []scheduler.Job
}

// LinkProvider registers owner→property link handlers for the generic
// permissions API.
type LinkProvider interface {
	Links() map[auth.LinkKey]auth.LinkHandler
}

// EnricherProvider contributes position enrichers to the ingest pipeline,
// executed in ascending Order().
type EnricherProvider interface {
	Enrichers() []contracts.PositionEnricher
}
