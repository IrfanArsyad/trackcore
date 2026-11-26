# ruptela — parity record (PR-010)

Status: **implemented** (all pinned upstream vectors pass). No physical-device verification recorded.

## Upstream classes ported (Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0)

| Upstream | TrackCore |
|---|---|
| `RuptelaProtocol` (port 5046, TCP, 10 data commands, `LengthFieldBasedFrameDecoder(1024, 0, 2, 2, 0)`) | `manifest.go`, `adapter.go` |
| `RuptelaProtocolDecoder` (records 1, extended records 68 incl. merge, DTCs 9, files 37, identification 15, heartbeat 16, command replies 2/3/4/7/17, I/O parameter table, driver/tag id assembly) | `decoder.go` |
| `RuptelaProtocolEncoder` (`encodeContent`: length, 100+type, content, CRC-16/KERMIT BE) | `encoder.go` |

## Test vectors

| Upstream test | Vectors | Fixture |
|---|---|---|
| `RuptelaProtocolDecoderTest.testDecode` | 16 | `upstream-RuptelaProtocolDecoderTest-testDecode.json` |
| `RuptelaProtocolEncoderTest.testEncode` | 2 | `upstream-RuptelaProtocolEncoderTest-testEncode.json` |

18/18 upstream vectors ported and passing (extracted with `cmd/upstreamfixtures`, no
untranslated statements; drift gate `TestUpstreamInSync`). Two decoder vectors (lines 35 and 43)
declare a payload length shorter than the bytes present; upstream feeds them straight to the
decoder, so only the Frame(input)==len(input) parity assertion is disabled for them
(`noFrameCheck` in `ruptela_test.go`); decoding is still verified.

TrackCore-authored fixtures: `synthetic-session.json` (fragmented extended record with
hand-decoded header values, identification and heartbeat replies, records ACK),
`synthetic-messages.json` (DTCs + ACK, extended-record merge, invalid-location records,
SET_IO/version replies as command results, unhandled reply types), `synthetic-malformed.json`
(truncated records/replies, empty payload, oversize, partial/coalesced frames, optional CRC
verification), `derived-encoder.json` (every supported command). Unit tests cover file
transfer and its bound, identification/command replies, the CRC option, encoder errors and
frame bounds. Fuzz target `FuzzRuptela`; `TestRobustSeeds` runs `CheckRobust` over all seeds
and mutations.

## Reviewed differences

1. Responses (records `0002640113bc`, DTCs `00026d01c4a4`, identification/heartbeat
   `encodeContent(type, 01)`, next-file-part requests) use `AckAfterCommit` (written after
   persistence) instead of before.
2. The trailing CRC-16/KERMIT is verified only with option `verifyCrc=true`; upstream never
   verifies (default off).
3. File transfers (type 37, subtype 2) are bounded by option `mediaMaxBytes` (default 8 MiB;
   upstream `media.bufferSize`); an oversize file is dropped and its last part yields no
   position. The completed file is returned as `Result.Media` with an outdated position carrying
   `image`.
4. Command replies (types 2, 3, 4, 7, 17) are additionally emitted as `Result.CommandResults`.
5. Truncated packets (upstream `IndexOutOfBoundsException`) return `protocol.ErrInvalidFrame`.
6. Encoder: `custom`/`configuration` without `data` and `setConnection` without `server` return
   `ErrMissingData` (upstream NPE or encodes the literal `null`); non-numeric integer attributes
   return `ErrUnsupportedCommand` (upstream `NumberFormatException`); content is bounded by the
   2-byte length field.
7. Speed is converted to m/s (upstream knots) at the boundary.

## Untested firmware variants

- File transfer (type 37) is covered by one upstream mid-transfer vector and TrackCore-built
  packets; no complete device capture.
- DTC (type 9) is covered by one upstream vector (declared length inconsistent with its bytes).
- Extended-record merge with an empty position list (`getLastLocation` path) has no upstream
  vector.

## Configuration

`verifyCrc` (bool, default false), `mediaMaxBytes` (int, default 8388608).

## Supported commands

`custom` (hex string → raw packet as is; text → SMS-via-GPRS type 8), `engineStop`,
`engineResume`, `requestPhoto`, `configuration`, `getVersion`, `firmwareUpdate`,
`outputControl`, `setConnection`, `setOdometer`. No SMS text encoder upstream.
RetrySafe=false (replies are not correlated).
