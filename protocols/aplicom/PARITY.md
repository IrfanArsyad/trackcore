# aplicom — parity with Traccar v6.17.0

Upstream (Apache-2.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562):
`org.traccar.protocol.AplicomProtocol`, `AplicomFrameDecoder`,
`AplicomProtocolDecoder`. Port 5049, TCP only. Status: **implemented**.

## Ported

- Frame decoder: alive-digit skipping, version-dependent header (bit 7:
  4-byte IMEI prefix, bit 6: 3-byte selector), 16-bit body length.
- Identity: full IMEI (version bit 7) or 24-bit unit id expanded through the
  TC65i v1.1 / TC65 v2.8 / TC65 v2.0 IMEI bases with Luhn validation
  (`checksum.Luhn`), raw unit id fallback. Every frame identifies the device
  (`Result.Identify`, `Position.UniqueID`).
- Variants D (GPS/IO, event data incl. EB trailer-brake block, optional CAN
  block), E (tachograph), F (FMS/CAN), H (histograms); unknown variants
  identify without a position, like upstream returning null.
- Default selectors D 0x0002FC, E 0x007FFC, F 0x0007FD.
- Attribute names and Java value types (Integer → int, Long → int64,
  Double → float64), Java `Double.toString` rendering for `kFactor` and
  percentage histograms, Java `String.trim` / empty-string suppression,
  driver id concatenation (`"" + (hi << 32) + lo`), speed km/h → m/s.

## Vectors

| Upstream class | Vectors | Passing |
|---|---|---|
| AplicomProtocolDecoderTest.testDecode | 26 | 26 |
| AplicomFrameDecoderTest.testDecode | 2 | 2 |

Three decoder vectors are not single frames and run with only the
Frame(input)==len(input) parity check disabled (`noFrameCheck` in
`aplicom_test.go`): line 13 (CIF message whose length field exceeds the
vector), line 28 (truncated: 247 bytes declared, 235 present), line 84
(three concatenated frames). Hand-written fixtures: `derived-values.json`
(field-level expectations for D/F/H vectors that upstream only checks for
attribute presence), `synthetic-stream.json` (alive prefix, fragmented and
coalesced delivery, truncated frames, unknown variant, commands).

## Reviewed differences

- Responses: none (upstream writes none); `AckPolicy` is `none`.
- Leading alive digits are discarded through `protocol.Skip`.
- Truncated/malformed frames return `protocol.ErrInvalidFrame` (upstream
  throws `IndexOutOfBoundsException`, dropping the message).
- `MaxFrame` = 65549 (largest frame the header can describe). Upstream's
  `BaseFrameDecoder` default throws once more than 1024 bytes are buffered
  without a complete frame; TrackCore accepts large frames split across
  reads.
- The CAN "decoding error" upstream logs for unknown CAN ids is silent.

## Options

- `can` (upstream `aplicom.can`, `Keys.PROTOCOL_CAN`): decode the CAN block
  after event 119 data. Default false (as in the upstream tests, so the CAN
  path is covered only by robustness tests).

## Commands

Upstream declares no data commands. `custom` is supported through the
BaseProtocol fallback (hex payload written raw).

## Untested / unverified

- CAN block decoding (no upstream vector with the option enabled).
- Firmware variants beyond the upstream vectors; no physical-device
  verification recorded.
