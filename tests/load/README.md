# TrackCore load tests (docs/06-testing-benchmark.md)

Tiers drive the gateway with the TC-27 simulator: 100 / 1k / 5k / 10k devices,
30 s position interval, mixed protocols (GT06 TCP, Teltonika TCP+UDP, OsmAnd
HTTP), a reconnect burst, and a 72 h soak. Results are evidence only when the
recording template below is filled in; the 8 cores / 8 GB / 60 GB lab host is
an initial lab, not a capacity guarantee.

## Prerequisites

* A TrackCore server with PostgreSQL/PostGIS, protocols enabled on their
  default ports (`protocols.gt06|teltonika|osmand.enabled: true`), and either
  the simulated IMEIs registered (`35` + 12-digit number + Luhn digit, numbers
  from `-id-start`) or `tracking.registerUnknown: true` with
  `tracking.defaultTenant` set. Raise `gateway.quarantineAfter` if devices are
  not pre-registered.
* Separate load host (or at least separate cgroup) for the simulator.
* File descriptors: `ulimit -n 65535` on both hosts (simulator and server).
* Kernel (both hosts, 5k/10k tiers):
  `sysctl -w net.ipv4.ip_local_port_range="10240 65000"`,
  `sysctl -w net.core.somaxconn=4096`, `sysctl -w net.ipv4.tcp_max_syn_backlog=8192`,
  `sysctl -w net.core.rmem_max=8388608` (UDP), `sysctl -w net.ipv4.tcp_tw_reuse=1`.
* Gateway limits sized for the tier: `gateway.maxConnections >= devices`,
  `gateway.maxConnectionsPerIp >= devices` when one load host is used,
  `gateway.udpMaxPeers >= UDP devices`.

## Running

```bash
# tier presets: 100, 1k, 5k, 10k, burst
TARGET=10.0.0.5 RESULTS=results tests/load/tier.sh 1k
# 72 h soak (1k devices by default)
TARGET=10.0.0.5 tests/load/soak.sh
# server-side sampling while a tier runs (CPU, RSS, goroutines, queue lag, WAL)
METRICS_URL=http://10.0.0.5:8082/metrics PID=$(pgrep trackcore) tests/load/collect.sh results/1k-server.csv
```

`tier.sh` uses a prebuilt `$SIMULATE` binary when set, otherwise
`go run ./internal/modules/simulator/cmd/simulate`. Reports are JSON lines
(one per `-report` interval plus the final one) in `$RESULTS/<tier>-<ts>.jsonl`.

| Tier | Devices | Interval | Ramp/s | Duration | Mix (gt06/teltonika tcp/teltonika udp/osmand) | Storm |
|---|---|---|---|---|---|---|
| 100 | 100 | 30s | 20 | 15 min | 4/3/1/2 | at 10 min |
| 1k | 1000 | 30s | 50 | 30 min | 4/3/1/2 | at 20 min |
| 5k | 5000 | 30s | 100 | 60 min | 4/3/1/2 | at 40 min |
| 10k | 10000 | 30s | 200 | 60 min | 4/3/1/2 | at 40 min |
| burst | 1000 | 30s | 0 (all at once) | 10 min | 4/3/1/2 | at 5 min |
| soak | 1000 | 30s | 50 | 72 h | 4/3/1/2 | none |

All tiers add `-malformed 0.001 -fragment` (realistic noise) and keep the
offline buffer on so the burst exercises flush-after-reconnect.

## What to measure

From the simulator report: samples/s, acks vs acksExpected, ackTimeouts, ACK
latency P50/P95/P99/max, reconnects, connect errors, buffer drops.

From the server (`collect.sh` + database):

* CPU %, RSS, goroutines (`go_goroutines`), open FDs.
* `trackcore_gateway_connections`, `trackcore_gateway_errors_total`,
  `trackcore_ingest_duration_seconds` (decode-to-commit), ingest queue depth and
  backpressure waits (`GET /api/v1/admin/connections` -> `ingest`).
* Device-to-UI latency P50/P95/P99: subscribe a WebSocket client to
  `/ws/v1/tracking` and compare `fixTime`/`serverTime` of received deltas with
  arrival time (record sample count).
* Outbox/queue lag (`GET /api/v1/admin/outbox`), PostgreSQL WAL rate
  (`pg_stat_wal` / `pg_current_wal_lsn()` deltas), disk growth of the data
  directory and `positions` partitions.

Storage estimate: 1k devices at 30 s = 2.88 M positions/day; at ~350 bytes each
about 1.008 GB/day before indexes and WAL. Scale linearly for other tiers
(10k ≈ 10 GB/day) and size the 60 GB lab disk accordingly.

## Recording template

```
date/time (UTC):
tier / preset:              devices / interval / duration:
TrackCore version (git sha):           go version:
server host: CPU model, cores, RAM, disk, OS/kernel:
load host:                              network (same LAN? RTT):
config overrides (gateway.*, database.maxConns, ...):
PostgreSQL version / settings (shared_buffers, wal_level, synchronous_commit):
simulator command line:
results file(s):
samples sent / acked / timeouts:          ack latency p50/p95/p99/max:
device-to-UI latency p50/p95/p99 (samples):
server CPU avg/max, RSS max, goroutines max:
queue lag max, WAL MB/h, disk growth GB/day:
errors / anomalies:
reviewer:
```
