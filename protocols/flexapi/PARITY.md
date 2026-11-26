# flexapi parity (PR-035)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{FlexApiProtocol, FlexApiProtocolDecoder}
- **Upstream tests:** FlexApiProtocolDecoderTest
- **Vectors:** 10 upstream test steps ported to tests/fixtures/protocols/flexapi/upstream-*.json (all pass); 5 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5235. LineBasedFrameDecoder(32 KiB); line = "$" + JSON + 2 characters.
- **Identity:** Client id from the topic v1/<clientId>/... The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.flexapi.options):** none

## Reviewed differences

Decoder vectors lack the stripped line break and skip only the Frame parity check (stream parity verified with CRLF). The trailing 2 characters are not verified, like upstream.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/flexapi/ && go test -race -count=1 ./protocols/flexapi/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/flexapi/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/flexapi/
```
