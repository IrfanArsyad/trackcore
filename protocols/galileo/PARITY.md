# galileo — parity record (PR-014)

Status: **implemented** (all pinned upstream vectors pass). No physical-device verification recorded.

## Upstream classes ported (Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0)

| Upstream | TrackCore |
|---|---|
| `GalileoProtocol` (port 5034, TCP, data commands custom/outputControl) | `manifest.go` |
| `GalileoFrameDecoder` (Iridium SBD `3 + BE length`; main `5 + (LE length & 0x7fff)`) | `adapter.go` |
| `GalileoProtocolDecoder` (main packets, tag table, Iridium SBD, compressed `0x08`, photo `0x07`, ACKs) | `decoder.go` |
| `GalileoProtocolEncoder` (tag 0xE1 text command, CRC-16/MODBUS LE) | `encoder.go` |
| `helper.BitBuffer.readUnsigned` (minimal data set) | `decoder.go` (`bitReader`) |

## Test vectors

| Upstream test | Vectors | Fixture |
|---|---|---|
| `GalileoProtocolDecoderTest.testDecode` | 14 | `upstream-GalileoProtocolDecoderTest-testDecode.json` |
| `GalileoProtocolDecoderTest.testDecodeIridium` | 1 (the compressed vector is commented out upstream) | `upstream-GalileoProtocolDecoderTest-testDecodeIridium.json` |
| `GalileoFrameDecoderTest.testDecode` | 3 | `upstream-GalileoFrameDecoderTest-testDecode.json` |
| `GalileoProtocolEncoderTest.testEncode` | 1 | `upstream-GalileoProtocolEncoderTest-testEncode.json` |

19/19 upstream vectors ported and passing (extracted with `cmd/upstreamfixtures`, no
untranslated statements; drift gate `TestUpstreamInSync`). Every decoder vector also passes the
Frame(input)==len(input) parity check.

TrackCore-authored fixtures: `synthetic-session.json` (unidentified rejection, identification via
tag 0x03, ACK bytes `0x02 + echoed checksum`, fragmented stream, 0xE1 command replies as
command results), `synthetic-values.json` (hand-decoded field values of upstream line 13),
`synthetic-iridium.json` (Iridium identity, no ACK), `synthetic-malformed.json` (unknown tag,
truncated tag, unknown header, partial/coalesced frames, oversize Iridium), `derived-encoder.json`
(outputControl and custom bytes). Unit tests cover photo reassembly and its bound, compressed
(0x08) packets with a hand-built minimal data set, BitBuffer bit order, encoder errors and frame
bounds. Fuzz target `FuzzGalileo`; `TestRobustSeeds` runs `CheckRobust` over all seeds and mutations.

## Reviewed differences

1. ACKs (`02 crc` for main/compressed packets, `07 crc` for photo parts) use `AckAfterCommit`
   (written after persistence) instead of before; Iridium packets get no response (as upstream).
2. The packet checksum is echoed but never verified (as upstream).
3. Photo reassembly is bounded by option `mediaMaxBytes` (default 8 MiB; upstream
   `media.bufferSize`); an oversize photo is dropped (parts are still acknowledged) and the final
   part yields no position. The completed photo is returned as `Result.Media` with an outdated
   position carrying `image`. A final part with no buffered data yields no position (upstream
   writes an empty file); a final part on an unidentified connection returns
   `ErrNotIdentified` (upstream NPE).
4. Unknown tags (upstream `IllegalArgumentException`) and truncated packets (upstream
   `IndexOutOfBoundsException`) return `protocol.ErrInvalidFrame`.
5. Iridium packets declaring more than `MaxFrame` (32772) bytes are rejected as too large before
   buffering; upstream fails once 32 KiB are buffered without a frame. `MaxFrame` admits every
   legal main packet (5 + 0x7fff).
6. Tag 0xE1 replies are additionally emitted as `Result.CommandResults`.
7. Encoder: text longer than 255 bytes is rejected (upstream writes a truncated one-byte length);
   missing `data` returns `ErrMissingData` (upstream NPE); an unidentified session returns
   `ErrNotIdentified`.
8. Speed is converted to m/s (upstream knots) at the boundary.

## Untested firmware variants

- Compressed Iridium data (`galileo.extended` / option `compressed`): implemented, but the only
  upstream vector is commented out, so it has no upstream evidence.
- Compressed main packets (header 0x08) and photo transfer: covered only by TrackCore-built
  packets, not by upstream vectors or device captures.
- Variable-length tag 0x5b is skipped as 7 bytes, as upstream.

## Configuration

`compressed` / `extended` (bool, default false), `mediaMaxBytes` (int, default 8388608).

## Supported commands

`custom` (data → tag 0xE1 text), `outputControl` (`Out <index>,<data>`). No SMS text encoder
upstream. RetrySafe=false (replies are not correlated).
