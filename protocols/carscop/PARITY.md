# carscop parity (PR-026)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{CarscopProtocol, CarscopProtocolDecoder}
- **Upstream tests:** CarscopProtocolDecoderTest
- **Vectors:** 10 upstream test steps ported to tests/fixtures/protocols/carscop/upstream-*.json (all pass); 4 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5040. CharacterDelimiterFrameDecoder(1024, '^'), stripped.
- **Identity:** UB05 messages carry the IMEI; others use the connection identity. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.carscop.options):** none

## Reviewed differences

Decoder vectors lack the stripped '^' and skip only the Frame parity check (stream parity verified with '^').

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/carscop/ && go test -race -count=1 ./protocols/carscop/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/carscop/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/carscop/
```
