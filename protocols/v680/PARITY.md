# v680 parity (PR-021)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{V680Protocol, V680ProtocolDecoder}
- **Upstream tests:** V680ProtocolDecoderTest
- **Vectors:** 20 upstream test steps ported to tests/fixtures/protocols/v680/upstream-*.json (all pass); 5 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP+UDP 5016. TCP: CharacterDelimiterFrameDecoder(1024, "##"), stripped; UDP whole datagram.
- **Identity:** 16-character #<imei> login or the IMEI field; positions without IMEI use the connection identity. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.v680.options):** none

## Reviewed differences

Decoder vectors lack the stripped "##" and skip only the Frame parity check; vectors with an empty user field contain "##" and are split by the upstream TCP frame decoder too, so they are exempt from stream parity (only UDP carries them intact).

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/v680/ && go test -race -count=1 ./protocols/v680/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/v680/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/v680/
```
