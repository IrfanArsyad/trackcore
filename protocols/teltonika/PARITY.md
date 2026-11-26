# teltonika parity (PR-002)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{TeltonikaProtocol, TeltonikaFrameDecoder, TeltonikaProtocolDecoder, TeltonikaProtocolEncoder}
- **Upstream tests:** TeltonikaProtocolDecoderTest (57 steps: testDecode 51, testDecodePhoto 4, testDecodeConnectionless 2), TeltonikaFrameDecoderTest (2), TeltonikaProtocolEncoderTest (2)
- **Vectors:** 61 upstream test steps ported to tests/fixtures/protocols/teltonika/upstream-*.json, 61/61 pass, none skipped; 25 TrackCore synthetic steps (21 TCP: login + ACK bytes, AVL record-count ACK, bad CRC with verifyCrc, truncated/fragmented/coalesced streams, oversize length, codec 12 command responses, encoder outputs and unsupported commands; 4 UDP: datagram ACK bytes).
- **Physical-device verification:** none recorded. Untested variants: model-dependent IO mappings (e.g. FMB130, FTC880, ATC700) and the `extended` option are verified only against the pinned upstream vectors.
- **Not ported:** TeltonikaIridium (separate upstream protocol, org.traccar.protocol.TeltonikaIridiumProtocol, port 5268; remains a registry candidate).

## Behaviour

- **Transport / framing:** TCP and UDP 5027. TCP: 0xFF keep-alive byte, 000F+IMEI login, 4-byte zero preamble + 4-byte data length AVL packets; 32 KiB bound (upstream frame decoder limit), oversize lengths rejected before allocation. UDP: datagrams decoded whole.
- **Codecs:** 8, 8E, 16 (AVL), 12/13/14 (command responses), 0x0C/0x0D/0x0E camera/photo transfer; all IO element mappings, attribute keys and Java value types identical to upstream.
- **Identity:** TCP: IMEI login frame -> Result.Identify; UDP: IMEI in every datagram. The IMEI is an identifier, not an authenticator. TCP data before login returns protocol.ErrNotIdentified.
- **Responses / ACK policy:** login ACK 0x01 written after the gateway identified the device (AckAfterCommit); unknown devices are disconnected instead of upstream's 0x00 reply. AVL ACK (4-byte record count, TCP) and UDP ACK (0005 0000 01 <packet id> <count>) written after commit. Keep-alive 0xFF: empty result, no ACK. Camera "next chunk" requests are AckImmediate.
- **Command results:** codec 12/13 replies produce a position with attribute `result` (as upstream) and a Result.CommandResults entry.
- **Media:** completed camera transfers -> Result.Media plus a position with `image` attribute `<imei>-<photoId>.jpg`; transfers above mediaMaxBytes (default 8 MiB) are refused without allocation.
- **Commands:** data: custom (text, or hex when the data is a hex string), engineStop, engineResume (codec 12 framing, CRC-16/IBM). Text/SMS: custom only (raw data via registry EncodeText; upstream declares no text commands). RetrySafe=false (codec 12 responses are not correlated to a request id).
- **Options (protocols.teltonika.options):** extended, verifyCrc, mcc, mnc, mediaMaxBytes. Device model from the device record or option `model`.

## Reviewed differences

- Unknown devices: connection closed without ACK (upstream replies 0x00).
- ACKs written after commit instead of before persistence.
- AVL CRC-16/IBM verified only with option verifyCrc=true: upstream never verifies and several upstream vectors carry wrong CRCs.
- Four testDecode vectors (lines 133, 153, 165, 182) declare a data length that does not match their size; upstream feeds them directly to the decoder. They skip only the Frame()==len(input) check; decoding is verified.

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/teltonika/ && go test -race -count=1 ./protocols/teltonika/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 -run TestUpstreamInSync ./protocols/teltonika/   # drift check
go test -run='^$' -fuzz=FuzzTeltonika -fuzztime=30s ./protocols/teltonika/
```
