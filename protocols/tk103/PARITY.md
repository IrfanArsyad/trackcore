# tk103 parity (PR-005)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Tk103Protocol, Tk103FrameDecoder, Tk103ProtocolDecoder, Tk103ProtocolEncoder}
- **Upstream tests:** Tk103ProtocolDecoderTest, Tk103FrameDecoderTest, Tk103ProtocolEncoderTest
- **Vectors:** 100 upstream test steps ported to tests/fixtures/protocols/tk103/upstream-*.json (all pass); 19 TrackCore derived/synthetic steps (responses, stream fragmentation/coalescing, malformed and truncated input).
- **Physical-device verification:** none recorded. Untested variants: every firmware variant is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP+UDP 5002. TCP: "(" ... ")" with an even number of "$" before the closing ")"; noise before "(" skipped; more than 1024 buffered bytes without a frame end discarded to the next "(".
- **Identity:** 12-digit id or IMEI in every message. The identifier is not an authenticator.
- **Responses:** (<id>AP01HSO) for BP00, (<id>AP05) for BP05 (AckImmediate).
- **Commands:** custom, getDeviceStatus, deviceIdentification, modeDeepSleep, modePowerSaving, alarmSos, setConnection, sosNumber, positionSingle, positionPeriodic, positionStop, getVersion, powerOff, rebootDevice, setOdometer, engineStop, engineResume, outputControl (standard and "[begin]sms2,...,[end]" alternative syntax).
- **Options (protocols.tk103.options):** decodeLow, speed (default kmh), alternative, devicePassword (default 123456).

## Reviewed differences

Encoder tests built with forceAlternative=true run with option alternative=true. Noise before "(" is skipped immediately and framing resumes right after a discard (upstream waits for the next read). Complete frames up to 32 KiB are accepted. The greedy .any() before the optional temperature leaves temp1 unset exactly like java.util.regex.

Common to the group C ports: upstream PatternBuilder/Parser semantics are provided by protocols/internal/groupc (RE2 leftmost-first submatches equal java.util.regex results for these anchored patterns; Java's non-multiline $ and \s are translated); values upstream would fail to parse (exceptions) drop the frame with a decode error; attribute value types follow the Java boxed types (Integer/Short -> int, Long -> int64, Double -> float64); speeds are stored in m/s.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/tk103/ && go test -race -count=1 ./protocols/tk103/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/tk103/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/tk103/
```
