# atrack — parity record (PR-016)

Upstream: Traccar v6.17.0 (Apache-2.0), commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562.

## Classes ported

| Upstream class | TrackCore |
|---|---|
| `AtrackProtocol` (TCP + UDP servers, port 5044, data command `custom`) | `manifest.go` |
| `AtrackFrameDecoder` | `adapter.go` (`Frame`) |
| `AtrackProtocolDecoder` (binary `@P`, photo `@R`, ASCII `@P,...`, `$INFO`/`$OK`/`$ERROR`, keep-alive `0xFE02`, text and binary custom forms, beacon data, FULS fuel) | `decoder.go` |
| `AtrackProtocolEncoder` (custom data + CRLF) | `encoder.go` |

Status: **implemented**.

## Upstream vectors

| Test class / method | Vectors | Passing |
|---|---|---|
| `AtrackProtocolDecoderTest.testDecode` | 29 | 29 |
| `AtrackProtocolDecoderTest.testDecodeCustom` | 2 | 2 |
| `AtrackProtocolDecoderTest.testDecodeBeacon` | 1 | 1 (incl. `tag1Temp` = 23.49) |
| `AtrackFrameDecoderTest.testDecode` | 7 | 7 |

Seven decoder vectors (lines 20, 24, 40, 46, 70, 98, 137) are fed to the
upstream decoder without the frame decoder and are not single
`AtrackFrameDecoder` frames (ASCII length field disagreeing with the vector,
a `0x0203` UDP-style binary datagram, `$INFO` whose second CSV field the
framer parses as a length, trailing padding); only the
`Frame(input)==len(input)` assertion is disabled for them (`noFrameCheck` in
`atrack_test.go`), decoding is still asserted.

Synthetic fixtures (32 steps): binary field values and ACK bytes, keep-alive
echo, `alarmMap` and `decimalFuel` options, truncated records, photo
transfer (two chunks, media bound), ASCII ACK (index truncated to 16 bits),
custom cell data, malformed headers, `$OK` before identification,
fragmented/coalesced streams, leading CRLF, oversize binary/ASCII lengths,
non-numeric length field, UDP datagrams (`$INFO`, binary, `$OK`), encoder.

## Reviewed differences

- ACKs (`0xFE02` + unit id + index) are returned with `AckAfterCommit`;
  upstream writes them before decoding the records. When a record fails to
  decode after the ACK (upstream exception after `sendResponse`), the ACK is
  still returned and the records are dropped, matching upstream's effect.
- Keep-alives are echoed (`AckImmediate`) but the gateway writes no response
  on an unidentified connection; upstream echoes before identification.
- A CRLF at the start of the TCP buffer is skipped (upstream would stall
  until the frame limit). Declared frames beyond 32 KiB are rejected with
  `ErrFrameTooLarge` before buffering; a non-numeric ASCII length field is
  `ErrInvalidFrame` (upstream NumberFormatException).
- Completed `@R` photos are returned as `Result.Media` (bounded by option
  `mediaBufferSize`, default 4 MiB; upstream `media.bufferSize`), the
  `image` attribute is the media name `<id>.jpg` instead of a stored file
  path. An overflowing transfer is discarded until its last chunk.
- ASCII time fields longer than 14 digits are rejected (upstream
  `yyyyMMddHHmmss` adjacent-value parsing of 5+ digit years is not ported).
- Framing is arrival dependent exactly like upstream (trailing LF absorbed
  only when buffered; CRLF fallback versus later length field), so the fuzz
  target disables only the byte-by-byte equivalence check; fixture
  fragmentation parity is asserted by `TestFramingInvariants`.

## Options

`longDate`, `decimalFuel`, `custom`, `frameMask`, `form` (implies custom),
`alarmMap` (`type=alarm,...`), `mediaBufferSize`.

## Untested firmware variants

No physical device verified. Binary custom form keys without upstream test
vectors (ZO*/ZH*/ZL*/JO*/JH*/JL*/JS*/JN*/IN* J1939/FMS fields, `EO`, `EH`)
and beacon modes 1, 2 and 4 are ported from source only.

## Commands

`custom` (data + CRLF, US-ASCII). No SMS text encoder upstream.
