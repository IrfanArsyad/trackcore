# skypatrol parity (PR-024)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{SkypatrolProtocol, SkypatrolProtocolDecoder}
- **Upstream tests:** SkypatrolProtocolDecoderTest
- **Vectors:** 6 upstream test steps ported to tests/fixtures/protocols/skypatrol/upstream-*.json (all pass); 4 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** UDP 5021 only, one datagram per message.
- **Identity:** 8- or 22-character device id field. The identifier is not an authenticator.
- **Responses:** none
- **Commands:** none
- **Options (protocols.skypatrol.options):** mask (skypatrol.mask, used when the message carries no mask).

## Reviewed differences

The extracted fixture runs with transport tcp (the extractor marks UDP only for decoders constructed with connectionless=true); Frame treats the buffer as one datagram so the result is identical. Truncated datagrams are decode errors.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/skypatrol/ && go test -race -count=1 ./protocols/skypatrol/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/skypatrol/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/skypatrol/
```
