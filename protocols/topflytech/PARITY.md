# topflytech parity (PR-013)

Upstream: Traccar v6.17.0 (Apache-2.0), commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562.

Status: **implemented**. No physical-device verification has been done.

## Upstream classes ported

| Upstream | TrackCore |
|---|---|
| `TopflytechProtocol` (TCP, `CharacterDelimiterFrameDecoder(1024, ')')`, `StringDecoder`, port 5047, no commands) | `manifest.go`, `adapter.go` |
| `TopflytechProtocolDecoder` (extends `BaseProtocolDecoder` directly) | `decoder.go` |
| `helper.PatternBuilder`/`Parser` (`matches()`, `nextCoordinate` DEG_MIN_HEM, `nextDateTime` YMD_HMS UTC), `DateBuilder` (lenient Calendar) | private `pattern`, `coordinate`, `time.Date` normalisation |

Upstream has no encoder and no frame-decoder class for this protocol. No other upstream decoder is reused. The binary Topflytech devices (T8xxx) are a separate upstream protocol (`t800x`) and are not part of this adapter.

## Test vectors

1 upstream vector is ported and passes: `TopflytechProtocolDecoderTest.testDecode`, line 13, in `upstream-TopflytechProtocolDecoderTest-testDecode.json`.

Upstream feeds that vector to the decoder without its `)` delimiter. Only the Frame parity check is disabled for it (`noFrameCheck`). `derived-messages.json` replays it with the delimiter and asserts exact values: time 2013-05-31T15:22:05Z, valid, latitude -7.102325, longitude 110.4016083, speed 0, course 251.25.

The other hand-written fixtures are:
- `synthetic-stream.json`: fragmented and coalesced frames, a partial frame, an oversize frame, and a frame at the maximum payload.
- `synthetic-malformed.json`: no match, a missing course, trailing garbage, out-of-range latitude and longitude, binary noise, and lenient date normalisation.

Go tests: `FuzzTopflytech`, `TestRobust`, `TestFramingInvariants`, `TestUpstreamInSync` and `TestManifestRegisters`.

## Differences (reviewed)

- **Speed units:** speed is converted from knots to m/s (SI).
- **Out-of-range coordinates:** they return `ErrInvalidFrame`. Upstream `Position.setLatitude`/`setLongitude` throw `IllegalArgumentException`; the message is dropped in both cases.
- **Oversize data:** more than 1024 bytes without `)` returns `ErrFrameTooLarge`, and the gateway closes the connection. Netty's `DelimiterBasedFrameDecoder` discards until the next delimiter and keeps the connection open.
- **Delimiter handling:** `Frame` returns the frame including `)`, and `Decode` strips it. Netty strips it in the frame decoder.

## Untested variants

The vector-bearing message layout is the only one documented upstream. No device capture beyond the single upstream vector exists.

## Supported commands

None (upstream `TopflytechProtocol` declares no commands). `Encode` returns `ErrUnsupportedCommand`.
