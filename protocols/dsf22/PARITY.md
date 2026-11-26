# dsf22 parity (PR-036)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Dsf22Protocol, Dsf22FrameDecoder, Dsf22ProtocolDecoder}
- **Upstream tests:** Dsf22ProtocolDecoderTest, Dsf22FrameDecoderTest
- **Vectors:** 6 upstream test steps ported to tests/fixtures/protocols/dsf22/upstream-*.json (all pass); 2 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP+UDP 5236. 5 + count * 16 bytes once 21 bytes are buffered; UDP whole datagram.
- **Identity:** 16-bit device id in every message. The identifier is not an authenticator.
- **Responses:** 0x01 after every message (AckAfterCommit).
- **Commands:** none
- **Options (protocols.dsf22.options):** none

## Reviewed differences

Partially buffered frames are accepted up to the largest possible frame (4085 bytes; upstream BaseFrameDecoder rejects more than 1024 buffered bytes).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/dsf22/ && go test -race -count=1 ./protocols/dsf22/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/dsf22/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/dsf22/
```
