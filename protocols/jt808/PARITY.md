# jt808 parity record (PR-008)

Status: **implemented** (all pinned upstream test vectors pass). No physical-device verification recorded.

## Upstream classes ported

Traccar v6.17.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`, Apache-2.0:

| Upstream | TrackCore |
|---|---|
| `org.traccar.protocol.Jt808Protocol` (port 5015, TCP, 21 data commands) | `manifest.go` |
| `Jt808FrameDecoder` (noise skip, `(...)` text, 0x7e / 0xe7 delimiters, 0x7d / 0xe6+0x3e unescaping) | `adapter.go` (`Frame`, `unescape`) |
| `Jt808FrameEncoder` (escaping of every response and command) | `adapter.go` (`escape`) |
| `Jt808ProtocolDecoder` (all message types, responses, extensions, transparent payloads) | `decoder.go`, `location.go`, `transparent.go`, `util.go` |
| `Jt600ProtocolDecoder.decodeBinaryLocation` (used for 0x5501/0x5502) | `location.go` (`decodeLocation2`) |
| `Jt808ProtocolEncoder` | `encoder.go` |

Messages decoded: 0x0100 register (0x8100 response, terminal ID as auth code), 0x0102/0x0506/0x8888/0x0003/0x1007
(general response only), 0x0002 heartbeat, 0x0107 terminal attributes, 0x0200 location (+ ADAS/DMS attachment
request), 0x0201 location query response, 0x5501/0x5502 (0x4401 short response), 0x0210 battery/batch, 0x0704 batch,
0x0109 time sync (0x8109), 0x2070 acceleration, 0x0900 transparent (0x40 GTSL, 0x41 OBD-RT, 0xF0 OBD/DTC/alarm/trip/VIN/
event, 0xFF, 0xF3, 0x53/0x54 tags/sensors), 0x0701 command response, 0x0702 driver identity, 0x0104 parameter query,
0x6006 / 0x1300 text responses, `(...)` text results and `BASE,2,TIME` echo. Model variants: padlock (G-360P, G-508P),
AOVX (AL300, GL100), JC (JC371/181/182/450/451 and `JC*`), G1C Pro, MV810G/MV710G, VL300, DT800, C5/C5L, BSJ, W15L.

## Test vectors

137 upstream vectors ported, 137 passing:

- `Jt808ProtocolDecoderTest.testDecode`: 119 vectors (`upstream-Jt808ProtocolDecoderTest-testDecode.json`). The upstream
  test feeds post-frame-decoder (unescaped) bytes to the decoder; TrackCore's `Decode` receives raw wire frames, so the
  test runs every binary vector in its wire form (escaped with the `Jt808FrameEncoder` port, the exact inverse of the
  frame decoder) with the Frame==input check enabled, plus coalesced/byte-by-byte/random-chunk framing invariants.
- `Jt808FrameDecoderTest.testDecode`: 3 vectors, verified by `TestUpstreamFrameDecoder` (Frame cuts the same frames;
  `unescape(frame)` equals the upstream output).
- `Jt808FrameEncoderTest.testEncode`: 1 vector (`TestUpstreamFrameEncoder` and derived step `frame_encoder_vector`).
- `Jt808ProtocolEncoderTest`: 14 vectors. 11 run from the extracted fixtures; lines 31 (`setModelOverride("BSJ")`),
  77 (`decoder.setProtocolVersion(3)`) and 95 (`setModelOverride("JC371")`) use setup the fixture extractor cannot
  translate and are skipped there (reviewed, listed in `jt808_test.go`) and asserted with the upstream expected bytes in
  `derived-encoder.json`.

`TestUpstreamInSync` keeps the extracted fixtures in sync with the pinned upstream tests (`TRACKCORE_UPSTREAM_DIR`).

Additional fixtures: `derived-encoder.json` (every command type and model variant), `synthetic-session.json`
(identity and exact response bytes for register, auth, heartbeat, time sync, protocol-version 2019 header, alternative
0xe7 delimiter, escaped IDs, 0x4401, text frames, unknown types), `synthetic-malformed.json`, `synthetic-stream.json`
(fragmentation inside escape sequences, noise between frames). Robustness: `FuzzJt808` (FuzzAdapter), `TestRobustSeeds`
(CheckRobust over all inputs and mutations), `TestFrameBounds`, `TestDecodeNeverGrowsUnbounded`.

## Reviewed differences

1. ACKs are returned in `Result.Responses` with `AckAfterCommit` (upstream writes them before persistence).
2. Identity: `Result.Identify` is the terminal ID with leading zeros stripped (upstream's first lookup candidate);
   upstream also tries the zero-padded ID, the gateway resolves a single identifier.
3. Malformed bodies (Java IndexOutOfBounds/NumberFormat exceptions upstream) return `ErrInvalidFrame` and no response;
   upstream may already have written the general response before throwing.
4. Frames longer than `MaxFrame` (32 KiB, upstream `MAX_FRAME_LENGTH_LARGE`) are rejected even when they arrive in a
   single read (upstream bounds only buffered partial data); keeps framing independent of TCP segmentation.
5. Global upstream config keys are protocol options: `web.url` -> `webUrl`, `jimiphoto.port` -> `jimiPhotoPort`
   (attachment request), `jt1078.port` -> `jt1078Port` (videoStart), `geolocation.mcc/mnc` -> `mcc`/`mnc` (0x5501 cell),
   `decoder.timezone` -> `timezone` (default GMT+8 as upstream), `jt808.alternative` -> `alternative`.
6. The 0xA006 oil-control timestamp is formatted in UTC (upstream: JVM default zone).
7. `videoStart` without `webUrl`/`jt1078Port`, custom data that is not hex, or IDs that cannot be encoded return an
   error (upstream throws).
8. GBK uses `golang.org/x/text/encoding/simplifiedchinese` (already pinned in go.mod/go.sum and licensed in
   docs/LICENSES.md; currently marked `// indirect`).

## Untested firmware variants

Only the upstream test vectors and TrackCore synthetic messages exercise the decoder. No captures from real devices
were available; all model-specific branches (padlock, AOVX, JC, MV810G/MV710G, VL300, DT800, C5/C5L, G1C Pro, W15L,
BSJ) are verified only to the extent upstream vectors cover them. Attachment upload (0x8900 `VIDEOUPLOAD`) and the
JT/T 1078 video request were not exercised against a device or media server.

## Supported commands

custom, configuration, rebootDevice, positionPeriodic, positionSingle, positionStop, alarmArm, alarmDisarm,
alarmDismiss, engineStop, engineResume, setConnection, powerOff, factoryReset, message, voiceMessage, requestPhoto,
setSpeedLimit, outputControl, videoStart, videoStop. Command retry is not safe (`RetrySafe=false`).
