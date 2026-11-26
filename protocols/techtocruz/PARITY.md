# techtocruz parity (PR-034)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{TechtoCruzProtocol, TechtoCruzFrameDecoder, TechtoCruzProtocolDecoder}
- **Upstream tests:** TechtoCruzProtocolDecoderTest, TechtoCruzFrameDecoderTest
- **Vectors:** 4 upstream test steps ported to tests/fixtures/protocols/techtocruz/upstream-*.json (all pass); 2 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5234. "$$A<length>," frames of 3 + length bytes (1024 bound).
- **Identity:** IMEI in every position. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.techtocruz.options):** none

## Reviewed differences

A non-numeric or negative length field is an invalid stream (upstream NumberFormatException/IndexOutOfBounds in the frame decoder).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/techtocruz/ && go test -race -count=1 ./protocols/techtocruz/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/techtocruz/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/techtocruz/
```
