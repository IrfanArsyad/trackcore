# Protocol SDK module wiring (TC-04)

## Constructor

```go
reg, err := all.NewRegistry()                    // 268 upstream candidates + implemented adapters
sdk, err := protocolsdk.New(protocolsdk.Deps{Registry: reg})   // Registry nil -> all.NewRegistry()
commandsDeps.Catalog = sdk.Catalog()             // SupportedCommands / EncodeText / PermitsRetry
gatewayDeps.Registry = sdk.Registry()
```

Manifest: id `protocolsdk`, deps `gateway`, required, no tables, no routes,
no jobs. Protocol admin views are served by the gateway module.

## SDK packages (`internal/protocol`)

| Package | Content |
|---|---|
| `protocol` (types.go, keys.go, units.go, sim.go) | Adapter/HTTPAdapter/TextEncoder, Session (Model, Options, Values), Result/AckPolicy, Position, SkipError; upstream `Position.KEY_*`/`ALARM_*` and `Command.TYPE_*/KEY_*` names; UnitsConverter ratios + m/s helpers; SimBuilder/SimHTTPBuilder for the simulator |
| `registry` | `New()` (candidates), `Register`, `Manifest`, `List`, `Adapter`, `HTTPAdapter`, `SupportedCommands(protocol) []string`, `EncodeText(protocol, cmd) (string, error)`, `PermitsRetry(protocol) bool`, `Encode`/`EncodeBounded`, `Capabilities`; `Catalog` interface |
| `binary` | bounded sticky-error Reader (u8..u64 BE/LE, signed, 24-bit, floats, BCD, BCD coordinate, hex/ASCII/Latin-1, peeks, indexOf, sub-readers) and bounded Writer; BitUtil check/between/from/to |
| `checksum` | upstream `Checksum` CRC-8 EGTS/ROHC/DALLAS, CRC-16 IBM(ARC)/X25/MODBUS/CCITT-FALSE/KERMIT/XMODEM, CRC-32/MPEG-2, XOR, NMEA, sum/modulo256, Luhn, upstream `ip` (+ RFC 1071 `Internet`) |
| `framing` | LengthField, Delimited(Any), Fixed, Marked (start/end markers with skip), Escape/Unescape, `Next` (bounded adapter driver, panic-safe), `Split` |
| `protocoltest` | golden fixture format + `RunFixtures`/`RunFixturesWith` (Skip, NoFrameCheck), `FramingInvariants`, `FuzzAdapter`/`FuzzAdapterWith`, `FuzzHTTPAdapter`, `Mutations`, `Seeds` |
| `protocoltest/upstream` | differential harness: Java test-DSL extractor, `Extract`, `Write`, `Diff`, `CheckInSync` |

Command semantics: `SupportedCommands` lists encodable data commands of an
implemented adapter (candidates: none; their upstream list is informational in
`Manifest.UpstreamCommands`). `EncodeText` mirrors upstream
`BaseProtocol.sendTextCommand`: `custom` is its raw `data` for every protocol;
other types need `Manifest.TextCommands` + `protocol.TextEncoder` (none of
gt06/teltonika/osmand declare text commands upstream). Upstream `BaseProtocol.getSupportedDataCommands()` always adds `custom`, so
every implemented manifest lists it (osmand: `[custom]`, delivered as the next
HTTP response body via `protocol.HTTPCommandEncoder`; `Registry.Encode`
dispatches to it for HTTP adapters, and `Register` rejects HTTP adapters that
declare commands without the encoder). `PermitsRetry` =
`Manifest.RetrySafe` (false for gt06, teltonika, osmand: responses are not
correlated, a resend may execute twice).

## Candidate catalogue regeneration

`internal/protocol/registry/candidates_gen.go` is generated from the pinned
upstream (Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562):
ID = `BaseProtocol.nameFromClass` (class simple name minus `Protocol`,
lower-cased), port from `ProtocolConfig` (inventory `ports.csv`), transports
from `TrackerServer(config, getName(), datagram)` and HTTP codecs, upstream
commands from `setSupported(Data|Text)Commands`.

```
go run ./internal/protocol/registry/internal/gencandidates \
  -upstream ~/.cache/trackcore-upstream/traccar \
  -ports ~/.cache/trackcore-upstream/inventory/ports.csv \
  -out internal/protocol/registry/candidates_gen.go
```

## Golden fixtures and differential harness

Fixtures: `tests/fixtures/protocols/<protocol>/*.json` (format documented in
`internal/protocol/protocoltest/fixture.go`). One file = one scenario with a
shared session (one upstream JUnit method). Provenance kinds:
`upstream-test` (generated, never hand-edited), `derived`, `synthetic`.
Positions count is always asserted; `checks` mirrors upstream
`ProtocolTest.Checks`; speeds compare in m/s (`speed`) or knots
(`speedKnots`, upstream unit); `attributeTypes` enforces the Java value class.

Regenerate upstream fixtures from the pinned source (only `upstream-*.json`):

```
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar tests/fixtures/protocols/regen-upstream.sh
TRACKCORE_UPSTREAM_DIR=... tests/fixtures/protocols/regen-upstream.sh --check   # CI drift gate
```

Each adapter test calls `upstream.CheckInSync` (skipped unless
`TRACKCORE_UPSTREAM_DIR` is set) so committed fixtures cannot silently drift
from the pinned tests. `TestPinnedUpstreamParses` extracts all 333 upstream
decoder/frame test classes (3368 steps; 54 untranslatable statements are
reported as warnings) to keep the extractor complete for future adapters.
Adding an adapter: implement `protocols/<name>`, add one line to
`protocols/all.Adapters()` and one `gen` line to `regen-upstream.sh`, run it,
then `RunFixtures` + `CheckInSync` + `FramingInvariants` + `FuzzAdapter` in
the adapter tests. Status `implemented` only when every upstream vector
passes; otherwise `partial` with gaps in `Notes`. Never claim
physical-device verification without evidence.

## Implemented adapters

| Protocol | Port | Transports | Upstream vectors | Status |
|---|---|---|---|---|
| gt06 (PR-001) | 5023 | tcp | 198/198 (+30 synthetic/derived steps) | implemented |
| teltonika (PR-002) | 5027 | tcp, udp | 61/61 (+25) | implemented |
| osmand (PR-003) | 5055 | http | 15/15 (+18) | implemented |
