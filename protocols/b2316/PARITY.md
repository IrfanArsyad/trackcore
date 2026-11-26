# b2316 parity (PR-030)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{B2316Protocol, B2316ProtocolDecoder}
- **Upstream tests:** B2316ProtocolDecoderTest
- **Vectors:** 2 upstream test steps ported to tests/fixtures/protocols/b2316/upstream-*.json (all pass); 3 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** UDP 5230 only, one JSON object per datagram.
- **Identity:** imei. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.b2316.options):** none

## Reviewed differences

The extracted fixture runs with transport tcp (see skypatrol); identical results. Malformed JSON/fields are decode errors.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/b2316/ && go test -race -count=1 ./protocols/b2316/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/b2316/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/b2316/
```
