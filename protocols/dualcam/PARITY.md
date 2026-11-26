# dualcam — parity with Traccar v6.17.0

Upstream (Apache-2.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562):
`org.traccar.protocol.DualcamProtocol`, `DualcamFrameDecoder`,
`DualcamProtocolDecoder` (extends `org.traccar.BaseMediaProtocolDecoder`).
Port 5232, TCP only. Status: **implemented**.

## Ported

- Frame decoder: INIT frames are 16 bytes, all others 4 + 16-bit length.
- INIT: 64-bit IMEI identifies the session; response by settings bits:
  bit 25 → PATH_REQUEST `000c 0002 0000`; bits 26–29 → FILE_REQUEST with
  `%photof` / `%photor` / `%videof` / `%videor`; otherwise `0000`.
- PATH_RESPONSE → FILE_REQUEST echoing the path (US-ASCII re-encoding).
- START → RESUME `0002 0004 <dataCurrent>`; packet counting when the size is
  below 8192, byte counting otherwise; DATA reassembly; COMPLETE.
- Completion: outdated position with `image` (jpg) or `video` (h265) set to
  the file name (`yyyyMMddHHmmss.<ext>` from the session clock, like
  MediaManager) plus `Result.Media`, then INIT_REQUEST `0009`.
- Messages other than INIT before identification are ignored (upstream
  `getDeviceSession` returns null).

## Vectors

| Upstream class | Vectors | Passing |
|---|---|---|
| DualcamProtocolDecoderTest.testDecode | 6 | 6 |
| DualcamFrameDecoderTest.testDecode | 2 | 2 |

Line 25 (DATA) carries 1396 payload bytes while declaring 1026; it runs with
only the Frame parity check disabled. `synthetic-session.json` asserts the
response bytes of a full transfer (upstream tests have no channel, so
responses are unasserted there), fragmented INIT, unidentified traffic and
malformed frames; `robust_test.go` covers byte-counted video transfers and
the media bound.

## Reviewed differences

- Responses use `AckAfterCommit`: written once the gateway identified the
  device / committed the media position (upstream writes immediately).
- Files are returned as `Result.Media` for the media module instead of
  being written by MediaManager; the media module's content-type whitelist
  may reject raw H.265 (`video/h265`) files.
- Reassembly is bounded by option `mediaBufferSize` (default 4 MiB;
  upstream `media.bufferSize` 32 MiB). Exceeding it returns
  `ErrFrameTooLarge` and drops the transfer (upstream throws and keeps the
  buffer).
- DATA before START / after a dropped transfer and negative lengths return
  `ErrInvalidFrame` (upstream NullPointer/IllegalArgument exceptions).
- Declared frames above 32 KiB are rejected immediately (upstream only
  bounds partially buffered data at 32 KiB).

## Options

- `mediaBufferSize` (bytes, default 4194304).

## Commands

Upstream declares no data commands. `custom` is supported through the
BaseProtocol fallback (hex payload written raw).

## Untested / unverified

- Video transfers and path-request flows exist only in synthetic tests;
  no physical-device verification recorded.
