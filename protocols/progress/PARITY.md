# progress — parity record (PR-019)

Upstream: Traccar v6.17.0 (Apache-2.0), commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562.

## Classes ported

| Upstream class | TrackCore |
|---|---|
| `ProgressProtocol` (TCP, port 5012, `LengthFieldBasedFrameDecoder(LITTLE_ENDIAN, 1024, 2, 2, 4, 0, true)`) | `manifest.go`, `adapter.go` (`Frame`) |
| `ProgressProtocolDecoder` (MSG_IDENT/IDENT_FULL, MSG_POINT, MSG_ALARM + 0xC9 ACK, MSG_LOGMSG archive records, MSG_LOG_SYNC archive request) | `decoder.go` |

Upstream has no protocol encoder; `custom` is sent as hex data like
`BaseProtocol.sendDataCommand` on a binary pipeline (`adapter.go`).

Status: **implemented**.

## Upstream vectors

| Test class / method | Vectors | Passing |
|---|---|---|
| `ProgressProtocolDecoderTest.testDecode` | 1 (MSG_IDENT) | 1 |

Synthetic fixtures built from the decoder source (20 steps): point field
decoding (time, coordinates `* 180 / 0x7FFFFFFF`, speed in 1/100 knot,
course/altitude 1/100), validity (satellites >= 3), extra flags (adc, can,
passenger), alarm ACK, archive request once a newer index is reported,
MSG_LOGMSG records with alarm subtype and the record-length workaround,
unknown types, unidentified points, truncations, fragmented stream,
oversize length, encoder.

## Reviewed differences

- Alarm ACKs and archive requests are returned in `Result.Responses` with
  `AckAfterCommit` instead of being written while decoding.
- When a message fails mid-way after an alarm ACK was produced (upstream
  throws after writing it), the ACK is kept and the records are dropped; a
  failure before any ACK is `ErrInvalidFrame`.
- Points before identification return `ErrNotIdentified` (upstream returns
  null).
- Frames declaring more than 1024 bytes are `ErrFrameTooLarge` (upstream
  TooLongFrameException).

## Untested firmware variants

No physical device verified; MSG_POINT/MSG_ALARM/MSG_LOGMSG layouts are
ported from source without upstream test vectors.

## Commands

`custom` (hex data). No SMS text encoder upstream.
