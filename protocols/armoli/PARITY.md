# armoli parity (PR-038)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{ArmoliProtocol, ArmoliProtocolDecoder, ArmoliProtocolPoller}
- **Upstream tests:** ArmoliProtocolDecoderTest
- **Vectors:** 6 upstream test steps ported to tests/fixtures/protocols/armoli/upstream-*.json (all pass); 4 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5238. CharacterDelimiterFrameDecoder(1024, ";;", ";\r", ";"), stripped.
- **Identity:** [M reports carry the IMEI; [W results use the connection identity. The identifier is not an authenticator.
- **Responses:** [TX,];; for [Q and [L messages; ArmoliProtocolPoller request [TX,];; (AckImmediate).
- **Commands:** none
- **Options (protocols.armoli.options):** none

## Reviewed differences

ArmoliProtocolPoller (BaseProtocolPoller(180000) scheduled with TimeUnit.SECONDS) writes [TX,];; when the connection becomes active and then every 180000 s (50 h). The TrackCore SDK has no connection-open hook or per-connection timer, so the request is emitted with the first decoded frame of a connection and then with the first frame after each further 180000 s of session time (TestPollerMapping). Exact connect-time parity requires a gateway connect hook. The upstream duplicate adc1 assignment is preserved. Byte-by-byte framing equivalence is not asserted because ";;" versus ";" depends on arrival, like Netty.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/armoli/ && go test -race -count=1 ./protocols/armoli/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/armoli/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/armoli/
```
