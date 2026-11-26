# gps103 parity (PR-004)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Gps103Protocol, Gps103ProtocolDecoder, Gps103ProtocolEncoder}
- **Upstream tests:** Gps103ProtocolDecoderTest, Gps103ProtocolEncoderTest
- **Vectors:** 83 upstream test steps ported to tests/fixtures/protocols/gps103/upstream-*.json (all pass); 22 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP+UDP 5001. TCP: CharacterDelimiterFrameDecoder(32 KiB, stripDelimiter=false, CRLF/LF/;/*); UDP: whole datagram.
- **Identity:** imei:<id> in every message; logon "##,imei:<id>,A" identifies the connection. The identifier is not an authenticator.
- **Responses:** LOAD (logon, AckImmediate), ON (heartbeat, AckImmediate), **,imei:<id>,E; (SOS, AckAfterCommit).
- **Commands:** custom, positionSingle, positionPeriodic (NNh/NNm/NNs), positionStop, engineStop, engineResume, alarmArm, alarmDisarm, requestPhoto.
- **Options (protocols.gps103.options):** mcc, mnc (LAC/CID cells), mediaBufferSize (photo bound, default 4 MiB).

## Reviewed differences

Upstream decoder vectors without a trailing delimiter skip only the Frame parity check (stream parity verified with ';' appended). Responses are returned in Result.Responses (upstream writes them only with a channel). Photo chunks are bounded by mediaBufferSize and completed photos are Result.Media. Java exceptions (bad numbers, short sentences) are decode errors.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/gps103/ && go test -race -count=1 ./protocols/gps103/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/gps103/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/gps103/
```
