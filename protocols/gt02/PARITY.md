# gt02 parity (PR-025)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Gt02Protocol, Gt02ProtocolDecoder}
- **Upstream tests:** Gt02ProtocolDecoderTest
- **Vectors:** 9 upstream test steps ported to tests/fixtures/protocols/gt02/upstream-*.json (all pass); 4 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5022. LengthFieldBasedFrameDecoder(1024, 2, 1, 2, 0).
- **Identity:** IMEI in every message. The identifier is not an authenticator.
- **Responses:** 54 68 1A 0D 0A heartbeat answer (AckImmediate).
- **Commands:** none
- **Options (protocols.gt02.options):** none

## Reviewed differences

None beyond AckImmediate response timing.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/gt02/ && go test -race -count=1 ./protocols/gt02/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/gt02/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/gt02/
```
