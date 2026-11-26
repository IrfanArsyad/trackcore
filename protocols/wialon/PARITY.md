# wialon — parity with Traccar v6.17.0

Upstream pin: traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0).

## Upstream classes ported

| Upstream class | TrackCore |
|---|---|
| `WialonProtocol` (TCP `LineBasedFrameDecoder(MAX_FRAME_LENGTH_LARGE)`, UDP whole datagrams, `wialon.utf8`) | `manifest.go`, `adapter.go` |
| `WialonProtocolDecoder` | `decoder.go` |
| `WialonProtocolEncoder` (`StringProtocolEncoder.formatCommand`) + `BaseProtocol.sendDataCommand` custom text fallback | `encoder.go` |

Regex parsing uses the shared `protocols/internal/groupb` PatternBuilder/Parser port.

## Test vectors

| Upstream test | Vectors | Passing | Fixture |
|---|---|---|---|
| `WialonProtocolDecoderTest.testDecode` | 27 | 27 | `upstream-WialonProtocolDecoderTest-testDecode.json` (26, generated) + `derived-network.json` (line 109, `CellTower` assertion hand-converted) |

Every upstream vector also runs framed (CRLF appended, `Frame` must consume the
whole line) with coalesced, byte-by-byte and random-chunk reassembly
(`TestFramedFixtures`). The two Cyrillic `#B#` vectors (lines 88, 93) are fed
as UTF-8 bytes with option `utf8=true` because the fixture `text` field is
ISO-8859-1 (upstream passes Java Strings directly); no vector is skipped.

TrackCore fixtures: `synthetic-session.json` (login/heartbeat/data/black
box/message replies, unidentified data, LF-only delimiter, fragmentation,
coalescing, malformed lines, attribute conversion failures),
`synthetic-udp.json` (2.0 and `imei#SD#` datagrams, garbage),
`synthetic-encoder.json` (all supported commands, custom escapes, errors).
`robust_test.go`: seeds + mutations through `CheckRobust`, 32 KiB line bound,
hostile inputs on TCP/UDP, identified/unidentified, utf8 on/off.
`FuzzWialon` (FuzzAdapter, full incremental-framing equivalence) ran 60 s clean.

## Reviewed differences

- Replies (`#AL#1`, `#AP#`, `#AD#1`, `#AB#<n>`, `#AM#1`) are returned in
  `Result.Responses` with `AckAfterCommit` (written after the positions are
  committed, and only once the session is bound to a device) instead of being
  written by the decoder before persistence.
- A line longer than 32 KiB (no `\n`) closes the connection
  (`ErrFrameTooLarge`); upstream `LineBasedFrameDecoder` discards the line
  and continues.
- Default charset is ISO-8859-1 (byte transparent); upstream uses the JVM
  default charset. Option `utf8` matches upstream `wialon.utf8`.
- Data without an IMEI on an unidentified session returns
  `ErrNotIdentified` (upstream returns null without replying).
- Numeric conversion failures of `accuracy`/`bat`/`temp`/cell attributes
  reject the frame (upstream throws `NumberFormatException`).
- Wialon IPS 2.0 CRC fields are not verified (upstream does not verify them
  either).

## Options

- `utf8` (upstream `wialon.utf8`): decode frames as UTF-8.

## Identity

`#L#imei;password` / `#L#2.0;imei;password;crc` identifies the session; the
password is not checked (upstream ignores it). `2.0;imei#D#...` and
`imei#SD#...` identify per message. The IMEI is an identifier, not an
authenticator.

## Supported commands

`custom` (text, `\r`/`\n` escapes), `rebootDevice` (`reboot`), `sendUssd`
(`USSD:<phone>`), `deviceIdentification` (`VER?`), `outputControl`
(`L<index>=<data>`). No SMS text encoder upstream.

## Untested firmware variants

No physical device or firmware has been verified. Message types beyond
upstream support (`#I#` images, `#US#` etc.) are ignored like upstream.
