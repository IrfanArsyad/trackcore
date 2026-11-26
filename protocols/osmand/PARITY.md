# osmand parity (PR-003)

- **Status:** implemented
- **Upstream:** Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562 (Apache-2.0): org.traccar.protocol.{OsmAndProtocol, OsmAndProtocolDecoder}; command types per org.traccar.BaseProtocol.getSupportedDataCommands
- **Upstream tests:** OsmAndProtocolDecoderTest (15 steps: testDecodeJson 4, testDecodeQuery 11)
- **Vectors:** 15 upstream test steps ported to tests/fixtures/protocols/osmand/upstream-*.json, 15/15 pass, none skipped; 18 TrackCore synthetic steps (POST form body, JSON body, missing id -> no position + 400, oversize body, invalid numbers, response statuses).
- **Physical-device verification:** none recorded. Untested variants: Traccar Client versions and other OsmAnd-format senders are verified only against the pinned upstream vectors.

## Behaviour

- **Transport:** HTTP 5055 (optional TLS via protocols.osmand.tls). Formats: query string (GET or POST form) as sent by Traccar Client, and the JSON body (location/coords/battery/activity/extras, device_id). Cell/Wi-Fi network parsing, timestamps as epoch seconds/milliseconds, ISO-8601 or "yyyy-MM-dd HH:mm:ss"; unknown parameters become attributes with upstream typing. Body bounded by MaxFrame (64 KiB, upstream HTTP aggregator limit).
- **Identity:** every request names its device (id / deviceid / JSON device_id) -> Result.Identify and Position.UniqueID. The identifier is not an authenticator.
- **Responses / ACK policy:** AckAfterCommit: 200 after the ingest commit; 400 for missing/unknown/quarantined/disabled devices or malformed input (errors wrapping protocol.ErrNotIdentified / ErrInvalidFrame); 413 oversize body; 503 for ingest failures so the client retries.
- **Commands:** `custom` only (upstream BaseProtocol adds custom to every protocol's data commands, so /commands/types reports [custom]). OsmAnd devices cannot receive pushes: the gateway queues the encoded command (its `data`, verbatim) on the device's live HTTP session (max 16) and returns it as the text/plain body of the 200 response to the next accepted request, one per request, like upstream `readQueuedCommands(deviceId, 1)`. Rejected requests do not consume a command; without a live session SendCommand returns ErrDeviceOffline so the commands module keeps it queued. Text/SMS: custom only. RetrySafe=false.
- **Options (protocols.osmand.options):** speed (unit of the query speed parameter: kn default, kmh, mps, mph), minAccuracy (default 10 m), timezone (for "yyyy-MM-dd HH:mm:ss" timestamps, default UTC).

## Reviewed differences

- Unknown devices in the JSON format get 400 (upstream answers 404).
- Queued commands are held in gateway memory for the HTTP session lifetime (gateway.udpPeerTtl) instead of the upstream database queue; commands not fetched before the session expires are counted as dropped and logged.
- "yyyy-MM-dd HH:mm:ss" timestamps use option timezone (upstream uses the JVM default zone).
- Not ported: notificationToken registration (depends on the upstream CommandsManager).

## Tests

```
~/.local/bin/tcenv "go vet ./protocols/osmand/ && go test -race -count=1 ./protocols/osmand/"
TRACKCORE_UPSTREAM_DIR=~/.cache/trackcore-upstream/traccar go test -count=1 -run TestUpstreamInSync ./protocols/osmand/   # drift check
go test -run='^$' -fuzz=FuzzOsmAnd -fuzztime=30s ./protocols/osmand/
~/.local/bin/tcenv "go test -race -run TestHTTPQueuedCommandDelivery ./internal/gateway/"   # pull delivery end to end
```
