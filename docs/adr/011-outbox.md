# ADR 011 — Durable outbox design

Status: accepted

## Decision
* `outbox` stores one row per (consumer, event id); producers call
  `Outbox.Enqueue` inside the business transaction, so the domain change and
  its events commit atomically (docs/00 Reliability).
* Event ids are deterministic for replayable facts (`eventbus.NewKeyed`), and
  `UNIQUE(consumer, event_id)` makes replays idempotent.
* Workers lease with `FOR UPDATE SKIP LOCKED`; a row is skipped while an
  earlier row of the same `partition_key` (device id) is in flight or in
  retry backoff, preserving per-device ordering while draining bursts in one batch.
* Failures retry with exponential backoff + jitter, dead-letter after
  `outbox.maxAttempts`; admins can requeue. Expired leases are recovered, so a
  crash between commit and processing never loses work (tested).
* Done rows are purged after `outbox.retention`.
* Live fan-out (WebSocket) uses the in-process bounded bus after commit only;
  slow subscribers drop and resync rather than blocking ingestion.

## Consequences
Single-instance ordering is guaranteed; multi-instance consumers would need
partition ownership (separate ADR, per docs/00 "multi-instance is a separate ADR").
