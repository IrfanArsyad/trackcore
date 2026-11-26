# pt502 parity (PR-022)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Pt502Protocol, Pt502FrameDecoder, Pt502ProtocolDecoder, Pt502ProtocolEncoder}
- **Upstream tests:** Pt502ProtocolDecoderTest, Pt502FrameDecoderTest, Pt502ProtocolEncoderTest
- **Vectors:** 35 upstream test steps ported to tests/fixtures/protocols/pt502/upstream-*.json (all pass); 8 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5017. Text lines end at the first buffered CR (else LF), optional 0xBF 5-byte header; 0xBF "$PHD" binary photo chunks with LE length; Frame delimits, Decode strips header/trailer.
- **Identity:** Device id in every position. The identifier is not an authenticator.
- **Responses:** #PHD<offset>,<size>\r\n photo fragment requests (AckImmediate).
- **Commands:** custom, setTimezone (hours), alarmSpeed, outputControl, requestPhoto.
- **Options (protocols.pt502.options):** mediaBufferSize.

## Reviewed differences

Frame decoder vectors are verified by TestFrameDecoderPayload (Frame + payload) because the strip happens in Decode; decoder vectors (stripped frames) skip only the Frame parity check and are stream-checked with the line break or binary header restored. CR/LF before a frame is skipped (upstream stalls on a leading CR). The photo buffer emulates Netty capacity growth and is bounded by mediaBufferSize.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/pt502/ && go test -race -count=1 ./protocols/pt502/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/pt502/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/pt502/
```
