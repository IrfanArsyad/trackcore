# hoopo parity (PR-031)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{HoopoProtocol, HoopoProtocolDecoder}
- **Upstream tests:** HoopoProtocolDecoderTest
- **Vectors:** 2 upstream test steps ported to tests/fixtures/protocols/hoopo/upstream-*.json (all pass); 3 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5231. JsonFrameDecoder.
- **Identity:** deviceId. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.hoopo.options):** none

## Reviewed differences

Incomplete JSON frames bounded at 64 KiB (upstream 1024 bytes buffered).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/hoopo/ && go test -race -count=1 ./protocols/hoopo/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/hoopo/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/hoopo/
```
