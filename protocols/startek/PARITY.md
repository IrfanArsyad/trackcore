# startek parity (PR-041)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{StartekProtocol, StartekFrameDecoder, StartekProtocolDecoder, StartekProtocolEncoder}
- **Upstream tests:** StartekProtocolDecoderTest, StartekFrameDecoderTest, StartekProtocolEncoderTest
- **Vectors:** 18 upstream test steps ported to tests/fixtures/protocols/startek/upstream-*.json (all pass); TrackCore tests add decoded-value checks for an Indonesian device report, all four commands, malformed and truncated input.
- **Physical-device verification:** none recorded. Devices: iStartek trackers (sold in Indonesia under names such as iStartrack).

## Behaviour

- **Transport / framing:** TCP 5222. `&&<index><length>,<imei>,<type>,<content><checksum>\r\n`; the frame length is the offset of the first ',' after the 3-byte header plus 4 plus the decimal length field (StartekFrameDecoder); the frame keeps its CR LF.
- **Identity:** IMEI in every message. The identifier is not an authenticator.
- **Messages:** 000 position (event/alarm, GPS, cell tower, I/O, power/battery, ADC, fuel and temperature sensors, OBD, driver id, hours); 710 CAN/J1939 serial dump (T1/T2 records, outdated position); any other type is a command result (outdated position with `type` and `result`).
- **Responses:** none (upstream sends no acknowledgement).
- **Commands:** custom, outputControl (`900,<index>,<data>`), engineStop (`900,1,1`), engineResume (`900,1,0`), wrapped as `$$:<length>,<imei>,<payload><sum>\r\n`.

## Reviewed differences

A declared frame length above 32 KiB, a non-numeric length field or a non-positive frame length is rejected immediately (upstream keeps buffering or throws in the frame decoder). Values upstream would fail to parse (Java exceptions) drop the frame with a decode error.

## Tests

```
go vet ./protocols/startek/ && go test -race -count=1 ./protocols/startek/
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 ./protocols/startek/   # drift check
go test -run='^$' -fuzz=Fuzz -fuzztime=30s ./protocols/startek/
```
