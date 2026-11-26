# jt600 parity (PR-020)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Jt600Protocol, Jt600FrameDecoder, Jt600ProtocolDecoder, Jt600ProtocolEncoder}
- **Upstream tests:** Jt600ProtocolDecoderTest, Jt600FrameDecoderTest, Jt600ProtocolEncoderTest
- **Vectors:** 56 upstream test steps ported to tests/fixtures/protocols/jt600/upstream-*.json (all pass); 11 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5014. '$' frames: 16-bit length at offset 7 (8 in long format) + 10; '(' frames end at ')'; any other first byte is an invalid stream (upstream ParseException).
- **Identity:** Device id in every message. The identifier is not an authenticator.
- **Responses:** (P35) / (P69,0,<index>) for binary reports requiring confirmation, (S39) for U01-U03, (S20) for U06, (P69,0,<index>) for P45 (AckAfterCommit).
- **Commands:** engineStop, engineResume, setTimezone (standard offset in minutes), rebootDevice.
- **Options (protocols.jt600.options):** mcc, mnc.

## Reviewed differences

Jt600FrameDecoder's '(' unescaping (=\x15/\x14/\x11/\x00) runs in Decode, so the frame decoder vector is verified by TestFrameDecoderUnescaped (Frame + Unescape) instead of the generic frame step. WLNET peripheral decoder vectors (already unescaped, with raw ')' bytes) skip only the Frame parity check. Partially buffered frames are accepted up to MaxFrame (upstream BaseFrameDecoder rejects more than 1024 buffered bytes).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/jt600/ && go test -race -count=1 ./protocols/jt600/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/jt600/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/jt600/
```
