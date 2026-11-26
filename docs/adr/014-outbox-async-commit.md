# ADR 014 — Asynchronous commit for outbox work, bounded parallelism

Status: accepted (refines ADR-011)

## Context
Benchmarks (tests/load/results) showed consumer backlog dominating database
load at 5k–10k devices: every position fans out to ~11 consumers, each doing
its own transactions, and each commit waited for a WAL flush. Serial
per-consumer processing could not keep up; naive parallelism starved the
ingest path of database connections.

## Decision
* `Outbox.Enqueue` writes all consumer rows in one statement.
* Successful rows are marked done in one statement per batch.
* Distinct partitions (devices) of a consumer run in parallel
  (`outbox.workers`, default 8); a partition is still processed strictly in
  order by one goroutine.
* A global in-flight cap (2 × workers) bounds handler executions across all
  consumers so ingest keeps its share of the connection pool.
* Outbox work runs with `synchronous_commit=off`
  (`database.WithAsyncCommit`). This is safe because the work is replayable
  and idempotent and PostgreSQL applies WAL in order: if a crash loses a
  consumer's commit it also loses the later "done" mark, so the event is
  processed again after lease expiry. Ingest transactions (whose commit
  precedes the device ACK) and user writes keep synchronous commit.

## Consequences
Crash windows can replay up to `wal_writer_delay` worth of consumer work
(tested by the crash-replay release-gate test). Consumers must stay
idempotent and concurrency-safe across devices (each module has a
multi-device race test through the real outbox).
