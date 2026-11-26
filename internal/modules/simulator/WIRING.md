# simulator module wiring (TC-27)

Optional module `simulator` (Required: false, depends on `protocolsdk`). It owns
no tables, migrations, HTTP routes, outbox consumers or scheduled jobs.

## Constructor

```go
sim := simulator.New(simulator.Deps{
    Registry: protocolRegistry, // optional *registry.Registry; builders from implemented adapters
    Log:      logger,           // optional
    Now:      time.Now,         // optional
})
registry.MustRegister(sim)
```

Traffic builders are taken from adapters implementing `protocol.SimBuilder`
(stream: gt06, teltonika) and `protocol.SimHTTPBuilder` (osmand). Without a
registry `simulator.DefaultBuilders()` uses `protocols/all.Adapters()`.

## CLI (`trackcore simulate`)

Add to `cmd/trackcore/main.go`:

```go
case "simulate":
    return simulator.Main(ctx, os.Args[2:], os.Stdout)
```

A standalone binary exists for load hosts: `go run ./internal/modules/simulator/cmd/simulate [flags]`.

| Flag | Default | Meaning |
|---|---|---|
| `-target` | 127.0.0.1 | gateway host |
| `-protocols` | `gt06:5023=1,teltonika:5027=1,osmand:5055=1` | `protocol[:port][/transport][=weight]` list |
| `-transport` | | overrides, e.g. `teltonika=udp` |
| `-devices` | 10 | virtual devices (IMEIs `-id-prefix` + number + Luhn digit) |
| `-id-prefix` / `-id-start` | 35 / 1 | identifier generation |
| `-interval` | 30s | position interval per device |
| `-duration` | 0 | run time (0 = until SIGINT/SIGTERM) |
| `-ramp` | 50 | connects per second (0 = all at once) |
| `-route` | synthetic | GeoJSON LineString/MultiLineString/Feature/FeatureCollection or CSV `lat,lon` (<= 8 MiB, <= 100k points); default: loop (r=3 km) around BSD City, Tangerang Selatan |
| `-speed` | 20-60 | cruising km/h range |
| `-stop-prob` / `-stop-samples` | 0.02 / 10 | ignition-off stops |
| `-sensor-prob` | 1 | battery, power, fuel, temperature, odometer, serving cell (MCC 510) |
| `-alarm-prob` | 0.005 | sos, overspeed, powerCut, vibration, lowBattery, geofenceEnter/Exit |
| `-offline-buffer` / `-batch` | 1000 / 10 | samples kept while disconnected, flushed in batches after login |
| `-reconnect-storm` | 0 | offset at which every device drops and reconnects simultaneously |
| `-malformed` | 0 | per-sample probability of an extra malformed frame (truncate, bitflip, checksum, oversize-length, garbage; HTTP: corrupted query) |
| `-fragment` / `-fragment-max` | false / 8 | split TCP writes into 1..N byte chunks |
| `-heartbeat` | 4 | keep-alive every N samples |
| `-ack-timeout` / `-dial-timeout` | 10s / 5s | |
| `-seed` | 1 | deterministic vehicles/jitter |
| `-report` / `-json` | 10s / false | periodic + final report, text or JSON lines |

Devices must exist in the target server (or run it with `tracking.registerUnknown`),
otherwise the gateway quarantines them as unknown devices.

## Behaviour

* TCP: dial, login (wait for its ACK), flush offline buffer, then one position per
  interval (+ heartbeat, malformed frames); responses are framed with
  `SimSplitResponse` and matched FIFO to expected ACKs for latency.
* UDP: one datagram per message; each response datagram is one ACK; a storm uses a
  new socket (new peer).
* HTTP: one request per sample; 200 = ACK (request RTT = latency); 5xx and
  connection errors buffer the sample; 4xx is counted and dropped.
* Reconnect with jittered exponential backoff (200 ms .. 10 s); storms reconnect
  immediately.

## Report (text or JSON line)

`elapsedSec, devices, connections, peakConnections, connects, reconnects,
connectErrors, messages, samples, samplesPerSec, malformed, fragmented,
acksExpected, acks, ackTimeouts, unsolicited, buffered, bufferDropped, bytesOut,
bytesIn, errors{kind:count}, ackLatency{count,meanMs,p50Ms,p95Ms,p99Ms,maxMs},
protocols{id:{samples,acked}}`. Latencies use a fixed-memory geometric histogram
(5% resolution, 10 us .. 10 min).

## Programmatic use

```go
r, err := simulator.NewRunner(simulator.Config{Targets: ..., Devices: 100, Interval: time.Second}, simulator.DefaultBuilders())
ids := r.UniqueIDs() // pre-register devices
rep, err := r.Run(ctx)
```

## Tests

`go test -race ./internal/modules/simulator/...` — unit tests for routes,
behaviour, generators, metrics, flags and an end-to-end run against a real
gateway (GT06 TCP, Teltonika TCP+UDP, OsmAnd HTTP; storm, fragmentation,
malformed frames, goroutine-leak check). Load tiers: `tests/load/README.md`.
