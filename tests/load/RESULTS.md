# Benchmark evidence (TC-31-004 / TC-31-005)

Recorded 2026-11-26 on the development lab host. **Not a capacity guarantee**
(docs/06-testing-benchmark.md). Raw data: `results/<run>/` (simulator JSON
lines per 30 s, server CPU/RSS samples, Prometheus snapshot, outbox backlog,
device-to-UI latency JSON).

## Host and method
* Host: WSL2 on Windows 11, 16 vCPU, 15 GiB RAM, kernel 6.18 (`host.txt`).
  PostgreSQL 17 + PostGIS 3.5 in Docker **on the same host, default
  configuration** (shared_buffers 128 MB). The simulator, a second TrackCore
  instance (development server) and the UI test runner shared the host.
* Server: `trackcore serve` with `tracking.registerUnknown`, gateway limits
  raised (`maxConnections 30000`, `ingestWorkers 16`), `database.maxConns 60`.
* Load: `trackcore simulate` (TC-27), 30 s interval per device, mix GT06 TCP 4 :
  Teltonika TCP 3 : Teltonika UDP 1 : OsmAnd HTTP 2, `-malformed 0.001
  -fragment`, ramp devices/20 per s, reconnect storm of **all** devices at
  3 min, 5 min per tier. Device-to-UI latency measured by
  `tests/load/wslatency` (WebSocket client, receive time − fixTime; "precise"
  = millisecond-precision fixTime samples, i.e. Teltonika).

## Runs (each run is a code change found by the previous run)

| Run | Change | 1k | 5k | 10k |
|---|---|---|---|---|
| 1 `20261126T141748Z` | baseline | ACK p95 712 ms; UI p95 399 ms ✅ | ACK p95 6.4 s; UI p95 6.7 s ❌ | 3 417 ACK timeouts, 6 612 HTTP connect errors ❌ |
| 2 `20261126T143947Z` | outbox: one INSERT for all consumers, batched done marks | — | ACK p95 6.7 s ❌ | connect errors 0, timeouts 281, ACK p50 0.95 s / p95 5.0 s ❌ |
| 3 `20261126T150557Z` | outbox: partitions in parallel | — | ACK p95 5.0 s ❌ | worse (pool starvation) ❌ |
| 4 `20261126T152108Z` | async commit for outbox work (ADR-014), global in-flight cap | **ACK p95 25 ms, UI p95 253 ms** ✅ | **ACK p95 65–340 ms steady, 1.2 s after storm; UI p95 478 ms** ✅ | first 90 s p95 1.1–1.9 s, then backlog (`admin.stats` hot row) ❌ |
| 5 `20261126T154030Z` | statistics without hot row | — | — | first 90 s **ACK p95 377–908 ms** ✅, then consumer backlog (geofences/maintenance/events) grows and latency degrades ❌ |

Steady-state server CPU stayed at 0.7–2.4 cores of 16 in every run: the
limit on this host is the co-located, untuned PostgreSQL, not the Go process.

## Verdict
* **100 / 1k / 5k devices: target met** (device-to-UI P95 < 1 s), including a
  full reconnect storm; outbox drains completely.
* **10k devices: target not met on this host** — sustained ~285 positions/s
  meets the target for ~90 s, after which consumer backlog accumulates.
  Next steps (not done): tuned PostgreSQL on its own host (shared_buffers,
  max_wal_size, wal_compression, checkpoint settings), connection-pool split
  between ingest and workers, and per-consumer batch handlers for
  geofences/maintenance/events.
* **Reconnect storm:** exercised in every tier (all devices dropped and
  reconnected simultaneously); no connect errors from run 2 on.
* **72-hour soak: not performed.** A 30-minute 1k soak was run instead
  (`results/20261126T155412Z`, see below). The 72 h soak remains an open
  release-gate item (`tests/load/soak.sh`).

## 30-minute soak (1k devices, no storm)
`results/20261126T155412Z/` (code state of run 5 plus later parity fixes):
* ~59 600 samples at a steady 33 samples/s; ACK p50 12 ms, **p95 28–40 ms**
  across the whole run (no drift), p99 75–92 ms.
* Device-to-UI latency (millisecond-precision samples): p50 155 ms,
  **p95 255 ms**, p99 263 ms, 7 198 deltas, 0 resyncs.
* Server RSS flat at ~93 MiB, 23 threads, CPU 0.6–0.7 cores; outbox backlog
  zero at the end.
* Finding to investigate: 157 ACK timeouts (0.26 %), accumulating slowly over
  the run. Not yet attributed (UDP datagrams carry no retransmission in the
  simulator and are the first suspect); recorded as an open item.
