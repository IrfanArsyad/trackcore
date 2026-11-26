# h02 parity (PR-006)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{H02Protocol, H02FrameDecoder, H02ProtocolDecoder, H02ProtocolEncoder}
- **Upstream tests:** H02ProtocolDecoderTest, H02FrameDecoderTest, H02ProtocolEncoderTest
- **Vectors:** 106 upstream test steps ported to tests/fixtures/protocols/h02/upstream-*.json (all pass); 15 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP+UDP 5013. TCP: noise before '*', '$' or 'X' skipped; '*' frames end at '#'; '$' frames are 32 or 45 bytes (fixed per connection by the first '$' frame or option messageLength); 'X' frames 32 bytes; 1024-byte bound.
- **Identity:** Device id in every message (empty V1 id uses the connection identity). The identifier is not an authenticator.
- **Responses:** Heartbeat echo (V0/HTBT, AckImmediate), *HQ,<id>,V4,V1,<time># for V1, *HQ,<id>,V4,NBR,<time># for NBR, *HQ,<id>,R12,<HHmmss># with option ack (AckAfterCommit).
- **Commands:** alarmArm, alarmDisarm, engineStop, engineResume, positionPeriodic (S71 or D1 with option alternative).
- **Options (protocols.h02.options):** messageLength, ack, alternative, mcc, mnc.

## Reviewed differences

Binary '$' decoder vectors (and text vectors ending in CR/LF) skip only the Frame parity check: their frame length is per-connection frame decoder state verified by H02FrameDecoderTest. Encoder tests use NewWithEncoderTime (upstream H02ProtocolEncoder(protocol, time)). Command/response times are UTC (upstream: JVM default zone for commands).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/h02/ && go test -race -count=1 ./protocols/h02/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/h02/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/h02/
```
