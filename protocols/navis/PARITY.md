# navis — parity with Traccar v6.17.0

Upstream (Apache-2.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562):
`NavisFrameDecoder`, `NavisProtocolDecoder`, `NavisProtocolEncoder`,
`NavisProtocol`. Protocol id `navis`, TCP, default port 5019 (ProtocolConfig).
Status: **implemented** (no physical-device verification recorded).

## Ported

- Framing: keep-alive `0x7F`; NTCB `@NTC` 16-byte header + LE body length;
  FLEX 1.0 `~A`/`~T`/`~C` sized by the negotiated record size, FLEX 2.0
  `~E` (per-record BE lengths) and `~X` (LE length). Like upstream, the frame
  decoder copies the decoder's negotiated FLEX record size once, when its own
  size is still 0 (session value `navis.frameFlexDataSize`).
- NTCB: handshake `*>S` (identity, `*<S` reply), `*>T` single and `*>A` array
  positions (formats F10–F60, `*<T`+index / `*<A`+count replies), `*>FLEX`
  negotiation (bitfield, record size, `*<FLEX` reply), `*@C` command responses
  (`result`), keep-alive. Reply header (prefix, swapped addresses, XOR
  checksums) as `sendNtcbReply`.
- FLEX: all 255 bitfield fields (FLEX 1.0/2.0/3.0 table, user fields,
  skipped sizes), FLEX 2.0 extra packages via `parseFlex20Position` including
  upstream's skip relative to the absolute reader index; replies with
  CRC-8/EGTS (`sendFlexReply`).
- Encoder: `custom` → `encodeContent(0, 1, US-ASCII data)`.
- Units: speed km/h → m/s (`protocol.MpsFromKph`), attribute types as Java
  (Integer → int, Long → int64, Float/Double → float64, Boolean → bool).

## Vectors

| Upstream test class | Methods | Vectors | Passing |
|---|---|---|---|
| NavisProtocolDecoderTest | testDecodeNtcb, testDecodeFlex10, testDecodeFlex20, testDecodeFlex30 | 22 | 22 (decode + frame check) |
| NavisFrameDecoderTest | testDecodeNtcb, testDecodeFlex10, testDecodeFlex30Negotiation, testDecodeFlex30Data | 7 | 6; testDecodeFlex30Data is `@Disabled` upstream (skipped) |
| NavisProtocolEncoderTest | testEncode | 1 | 1 |

`frameDecoder.setFlexDataSize(73)` in testDecodeFlex10 (not extractable) is
applied as a session preset in `navis_test.go`. The disabled
testDecodeFlex30Data frame is exercised after negotiation in
`derived-flex30-stream.json` and the decoder-test frame check.

Hand-written fixtures: `derived-session-replies.json` (reply bytes computed
independently), `derived-flex10-stream.json`, `derived-flex30-stream.json`
(coalesced/fragmented delivery), `synthetic-flex20-extra.json` (`~X`/`~E`; no
upstream vector exists), `synthetic-malformed.json`, `synthetic-framing.json`.
Fuzz targets: `FuzzNavis` (fresh sessions), `FuzzNavisSession` (identified,
FLEX 1.0 and 3.0 negotiated).

## Reviewed differences

- FLEX frames are cut at their computed length; upstream returns all
  buffered bytes as one frame (coalesced FLEX messages would be merged and the
  tail lost). Identical for single messages.
- In FLEX mode a frame starting with `@` is framed as NTCB (upstream's frame
  decoder would stall on the `*@C` command responses its own decoder test
  feeds after negotiation); any other unknown FLEX type, or a byte other than
  `~`, is an invalid frame (upstream waits forever).
- A negative signed `~A` record count (upstream `getByte`) is an invalid
  frame; upstream would frame the whole buffer.
- Frames are bounded by MaxFrame = 96 KiB (largest valid: 93095 bytes);
  upstream has no bound.
- Replies are returned with AckAfterCommit and written by the gateway after
  identification/commit (upstream writes immediately). Malformed frames
  (upstream exception) produce an error and no reply, like upstream.
- Messages other than the handshake on an unidentified connection return
  `ErrNotIdentified` (upstream returns null; no reply either way).

## Options

None (upstream NavisProtocolDecoder reads no configuration).

## Commands

`custom` (upstream supported data command). Not retry-safe (uncorrelated).

## Untested firmware variants

NTCB formats F10, F30, F40, F50, F51, F60 (only F52 `0x25` vectors exist
upstream), FLEX `~C`, FLEX 2.0 extra packages from real devices, FLEX
renegotiation mid-session.
