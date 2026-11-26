# stb parity (PR-029)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{StbProtocol, StbProtocolDecoder}
- **Upstream tests:** StbProtocolDecoderTest
- **Vectors:** 3 upstream test steps ported to tests/fixtures/protocols/stb/upstream-*.json (all pass); 5 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5229. JsonFrameDecoder (brace nesting).
- **Identity:** devId in every message. The identifier is not an authenticator.
- **Responses:** { "msgType": type+1, "devId", "result": 1, "txnNo" } for every message (AckImmediate; AckAfterCommit with a position).
- **Commands:** none
- **Options (protocols.stb.options):** none

## Reviewed differences

Incomplete JSON frames bounded at 64 KiB (upstream 1024 bytes buffered, unbounded when complete). Alarm (410) reports, which have no time upstream, are marked outdated.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/stb/ && go test -race -count=1 ./protocols/stb/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/stb/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/stb/
```
