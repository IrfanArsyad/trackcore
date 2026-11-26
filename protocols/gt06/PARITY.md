# gt06 parity (PR-001)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{Gt06Protocol, Gt06FrameDecoder, Gt06ProtocolDecoder, Gt06ProtocolEncoder}
- **Upstream tests:** Gt06ProtocolDecoderTest (188 steps), Gt06FrameDecoderTest (9), Gt06ProtocolEncoderTest (1)
- **Vectors:** 198 upstream test steps ported to tests/fixtures/protocols/gt06/upstream-*.json, 198/198 pass, none skipped; 30 TrackCore synthetic/derived steps (login ACK bytes, heartbeat ACK, exact location fields, alarm mapping, bad CRC, truncated/fragmented/coalesced streams, oversize length, garbage resync, encoder variants, unsupported commands).
- **Physical-device verification:** none recorded. Untested variants: every firmware/model variant (model overrides LW4G-4B, SEEWORLD, R11, NT20, XT40, G18, QH302R, VL103 and others) is verified only against the pinned upstream vectors.

## Behaviour

- **Transport / framing:** TCP 5023. 0x7878 (1-byte length) and 0x7979 (2-byte length) frames ending in 0d0a; 32 KiB bound (upstream MAX_FRAME_LENGTH_LARGE), oversize lengths rejected before buffering.
- **Identity:** IMEI in the login message (0x01) -> Result.Identify. The IMEI is an identifier, not an authenticator. Every other message type returns protocol.ErrNotIdentified until the session is identified (upstream: null device session, nothing sent).
- **Responses / ACK policy:** all upstream responses (login, heartbeat/status, alarm, address/time requests...) are returned with AckAfterCommit: the login ACK is written only after the device resolves as known and enabled, data ACKs only after the ingest commit. Command echoes (0x80-0x82) and unknown extended types get no response.
- **Command results:** string results (0x15, 0x21, 0x9B) produce an outdated position with attribute `result` (counts match upstream) and a Result.CommandResults entry.
- **Media:** photo reassembly returns completed photos in Result.Media, bounded by option mediaBufferSize (default 4 MiB).
- **Commands:** data: custom, engineResume, engineStop (incl. G109, alternative DYD/HFYD and language variants); content over 243 bytes -> ErrFrameTooLarge; other types -> ErrUnsupportedCommand. Text/SMS: custom only (raw data via registry EncodeText; upstream declares no text commands). RetrySafe=false (responses not correlated, a resend may execute engine commands twice).
- **Options (protocols.gt06.options):** timezone, language, alternative, devicePassword (default 123456), checksum (CRC16-X25 verification, default off), mediaBufferSize. Device model from the device record or option `model`.

## Reviewed differences

- ACKs written after commit instead of before persistence (device retransmits when the server failed to persist).
- Noise before a 0x7878/0x7979 header is skipped (protocol.Skip); upstream decodes it as a frame.
- CRLF fallback framing is applied to a partially buffered frame only when the buffer ends in CRLF with fewer than 6 declared bytes missing (fragmentation safety); identical to upstream on complete buffers. Because upstream framing depends on arrival here, FuzzGt06 skips the byte-by-byte equivalence check (FuzzOptions.SkipIncrementalEquivalence).
- Two decoder vectors are not single frames upstream (line 294 truncated vector, line 613 three concatenated 0x7979 frames); they skip only the Frame()==len(input) check, decoding is verified.
- Incomplete 0x41 multimedia chunks yield an outdated position instead of a time-less one.
- CRC16-X25 verification is opt-in (upstream never verifies).
- Photo buffer default 4 MiB (upstream media.bufferSize 32 MiB).

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/gt06/ && go test -race -count=1 ./protocols/gt06/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 -run TestUpstreamInSync ./protocols/gt06/   # drift check
go test -run='^$' -fuzz=FuzzGt06Robust -fuzztime=30s ./protocols/gt06/
```
