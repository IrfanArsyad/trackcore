# naviset — parity with Traccar v6.17.0

Upstream (Apache-2.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562):
`NavisetFrameDecoder`, `NavisetProtocolDecoder`, `NavisetProtocol`. Protocol
id `naviset` (separate from `navis`), TCP, default port 5194. Status:
**implemented** (no physical-device verification recorded).

## Ported

- Framing: `2 + (LE16 & 0x0FFF) + 2` (MaxFrame 4099, the 12-bit maximum).
- Header (type 0b00): 15-character IMEI → `Result.Identify`.
- Data (type 0b01): records while more than 2 bytes remain — index, status,
  time, unsigned lat/lon (1e-6°), speed (0.1 km/h → m/s); optional blocks
  0–4 (satellites/validity, course, altitude, HDOP, power/battery, I/O,
  odometer, ADC1–8, device temperature, temp1–8, hours, fuel1/fuel2/fuel,
  RPM, coolant temperature, CAN odometer). Upstream checks block bit 4 twice
  (the second block was presumably meant to be bit 5); reproduced as is.
- Types 0b10/0b11: reply only.
- Reply: `0x01` + the frame's last two bytes, for every frame.

## Vectors

| Upstream test class | Vectors | Passing |
|---|---|---|
| NavisetProtocolDecoderTest.testDecode | 5 | 5 (decode + frame check) |
| NavisetFrameDecoderTest.testDecode | 1 | 1 |

Hand-written: `derived-replies.json` (replies and fields decoded
independently from the upstream layout), `derived-stream.json`
(coalesced/fragmented), `synthetic-malformed.json`. Fuzz target
`FuzzNaviset`; `robust_test.go` also decodes mutations on identified sessions.

## Reviewed differences

- Upstream writes the reply before decoding, so it also acknowledges
  malformed frames and data from unidentified connections. Here the reply is
  returned with AckAfterCommit (written after identification / ingest
  commit); malformed frames return an error and no reply, and unidentified
  data returns `ErrNotIdentified`.

## Options

None.

## Commands

Upstream declares no data commands; `custom` is accepted like upstream
BaseProtocol (hex data written raw). Not retry-safe.

## Untested firmware variants

Block 3 (fuel) and block 4 (CAN) layouts, accelerometer/key-code payloads,
response/reserve message types from real devices.
