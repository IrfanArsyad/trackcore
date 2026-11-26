# gl200 (PR-007 queclink) parity record

Upstream: Traccar v6.17.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`, Apache-2.0.
Status: **implemented** (all upstream test vectors pass). No physical-device verification recorded.

## Upstream classes ported

| Upstream | TrackCore |
|---|---|
| `Gl200Protocol` (TCP + UDP servers, data commands) | `manifest.go` |
| `Gl200FrameDecoder` (binary length fields, `$`/NUL text delimiter, 11-byte minimum) | `adapter.go` `Frame` |
| `Gl200ProtocolDecoder` (text/binary dispatch via `isBinary`) | `adapter.go` `Decode` |
| `Gl200TextProtocolDecoder` (ACK/HBD, INF, OBD, CAN, FRI/ERI/GEO/RTL/DOG, IGN/IGF/VGN/VGF, LSW/TSW, IDA, WIF, GSM, VER, PNA/PFA, DAR, DTT, BAA, BID, LSA, LBS, DAT, basic fallback, PROTOCOL_MODELS) | `text.go` |
| `Gl200BinaryProtocolDecoder` (+RSP incl. LCB/GEO/compressed, +EVT, +INF, 0x00 binary records) | `binary.go` |
| `Gl200ProtocolEncoder` + `StringProtocolEncoder.formatCommand` + `initDevicePassword` | `encoder.go` |
| helpers `PatternBuilder`, `Parser`, `DateBuilder`, `BitUtil`, `BitBuffer`, `DateUtil.parse`, `UnitsConverter.msFromHours`, Java `String.split`/`parseInt`/`parseDouble`, Netty `ByteBuf` reads | `java.go` |

Units: speeds converted km/h -> knots (upstream) -> m/s at the boundary; odometer m, hours ms,
power/battery V as upstream (binary +RSP/+EVT `power` stays the raw Integer like upstream).
Attribute value types follow Java boxing (Integer -> int, Long -> int64, Double -> float64).

## Test vectors

| Upstream test class | Vectors | Passing |
|---|---|---|
| `Gl200TextProtocolDecoderTest.testDecode` | 206 | 206 |
| `Gl200BinaryProtocolDecoderTest.testDecode` | 9 | 9 |
| `Gl200FrameDecoderTest.testDecode` | 4 | 4 |
| (no upstream encoder test) | - | - |
| **Total** | **219** | **219** |

Fixtures: `tests/fixtures/protocols/gl200/upstream-*.json` (extractor output, kept in sync by
`TestUpstreamInSync`), plus `derived-encoder.json` (all 5 commands, password sources,
unsupported), `synthetic-session.json` (identity, HBD SACK, `ack` option, `ignoreFixTime`,
model override), `synthetic-stream.json` (fragmentation, coalescing, leading delimiter, NUL
delimiter, partial frames, zero binary length, oversize), `synthetic-malformed.json`
(truncated/invalid fields, short headers, truncated binary) and `synthetic-udp.json`.

Test-side reviewed adjustments (in `gl200_test.go`, committed upstream fixtures unchanged):

* `decoder.setModelOverride(null)` (lines 284, 316, 666, 778) cannot be translated by the
  extractor; the following step resets the session model to "" exactly like upstream.
* 24 text vectors without a trailing `$` (lines 350, 647, 662, 668, 672, 708-752, 821-844)
  are fed by upstream to the text decoder without the frame decoder; only the
  `Frame(input)==len(input)` assertion is disabled, decoding is verified.
* `Gl200FrameDecoderTest` line 22: the TrackCore text frame includes the `$` delimiter
  (upstream frame excludes it); `Decode` strips it, so decoded output is identical.

Robustness: `FuzzGl200` (protocoltest.FuzzAdapter, incremental equivalence disabled because
upstream's NUL fallback depends on arrival), `FuzzGl200Robust` (all model branches, `ack` on,
7-byte chunked framing), `TestRobustInputs` (CheckRobust on hostile inputs and every binary
header), `TestDecodeNeverPanicsOnTruncations`, `TestFramingInvariants`.

## Differences (reviewed)

1. Decoder exceptions (NumberFormatException, index errors, bad dates) return
   `ErrInvalidFrame`; upstream logs the exception and drops the message. Same outcome.
2. `+SACK:<count>$` (option `ack`) is written after commit (`AckAfterCommit`); upstream
   writes before persistence. `+SACK:GTHBD` heartbeats are `AckImmediate`.
3. TCP text frames carry their delimiter; `Decode` strips one trailing `$`/NUL before the
   upstream logic. A delimiter at the very start of the buffer is skipped (upstream stalls on
   absolute index 0 or emits an empty frame that throws).
4. A binary length field of 0 is rejected as `ErrInvalidFrame` (Netty would fail with
   "decode() did not read anything").
5. Buffered data is bounded by `MaxFrame` = 64 KiB (binary lengths are 16-bit; upstream has
   no text bound).
6. `DateTimeFormatter("yyyyMMddHHmmss")` is reimplemented (14 digits, SMART day clamping,
   24:00:00); `Double.parseDouble` hexadecimal literals are not accepted.
7. Empty IMEI fields are treated as an unknown device (message dropped), like an upstream
   lookup failure; non-ASCII bytes in attribute strings become U+FFFD like the US-ASCII decode.

## Untested firmware variants

Only the variants covered by upstream vectors are exercised. Model-specific branches without
upstream vectors (e.g. GV350M/GV310LAU INF, GV35xCEU CAN extended masks, GV355CEU tachograph
masks, GL320M external battery, GV600M BLE raw data length, binary +RSP LCB/GEO/compressed,
+INF BAT/CSQ/GIR/VER) are ported line by line but unverified against devices.

## Supported commands

`positionSingle` (`AT+GTRTO=<pw>,1,,,,,,FFFF$`), `engineStop` (`AT+GTOUT=<pw>,1,...`),
`engineResume` (`AT+GTOUT=<pw>,0,...`), `deviceIdentification` (`AT+GTRTO=<pw>,8,...`),
`rebootDevice` (`AT+GTRTO=<pw>,3,...`). Password: command attribute `devicePassword`, else
option `devicePassword`, else empty. No SMS/text commands upstream. Retry is not safe.

## Configuration

`protocols.gl200.options`: `ack` (send `+SACK`), `ignoreFixTime`, `devicePassword`.
Session model (device model) selects firmware variants; otherwise PROTOCOL_MODELS by version prefix.
