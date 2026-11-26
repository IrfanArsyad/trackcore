# teratrack parity (PR-039)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{TeraTrackProtocol, TeraTrackProtocolDecoder}
- **Upstream tests:** TeraTrackProtocolDecoderTest
- **Vectors:** 2 upstream test steps ported to tests/fixtures/protocols/teratrack/upstream-*.json (all pass); 3 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5239. JsonFrameDecoder.
- **Identity:** MDeviceID (IMEI with option uniqueId=imei or when MDeviceID is empty). The identifier is not an authenticator.
- **Responses:** {01} when MessageAck is "1" (AckAfterCommit).
- **Commands:** none
- **Options (protocols.teratrack.options):** uniqueId (imei).

## Reviewed differences

Upstream offers both MDeviceID and IMEI to the device lookup; the SDK accepts one unique id. Incomplete JSON frames bounded at 64 KiB.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/teratrack/ && go test -race -count=1 ./protocols/teratrack/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/teratrack/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/teratrack/
```
