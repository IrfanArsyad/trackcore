# apel parity (PR-027)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{ApelProtocol, ApelProtocolDecoder}
- **Upstream tests:** ApelProtocolDecoderTest (no active vectors)
- **Vectors:** ApelProtocolDecoderTest has no active vectors (0 upstream steps; extraction yields no fixture). Its 4 commented-out upstream frames are ported as tests/fixtures/protocols/apel/derived-ApelProtocolDecoderTest-commented.json and pass (login, T104 state, last log index, archive records).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5041. LengthFieldBasedFrameDecoder(LITTLE_ENDIAN, 1024, 2, 2, 4, 0).
- **Identity:** MSG_TRACKER_ID_EXT login; data requires a prior login. The identifier is not an authenticator.
- **Responses:** ACK_ALARM for alarm-flagged messages, REQUEST_LAST_LOG_INDEX after current data, REQUEST_LOG_RECORDS archive requests, each with CRC32 (AckAfterCommit).
- **Commands:** none
- **Options (protocols.apel.options):** none

## Reviewed differences

The upstream test method has no active assertions (all vectors are commented out); those commented frames are ported as derived fixtures in session order and pass. CRC32 is not verified, like upstream.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/apel/ && go test -race -count=1 ./protocols/apel/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/apel/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/apel/
```
