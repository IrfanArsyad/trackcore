# commands — wiring (TC-16)

```go
cmds := commands.New(commands.Deps{
    DB: db, Access: identity.Access(), Devices: devicesSvc /* auth.DeviceAccess */,
    Directory: devices.Directory(), Catalog: protocolRegistry, // SupportedCommands(protocol) []string
    Router: gateway,            // contracts.SessionRouter (SendCommand, Session, OnConnect)
    SMS: notif.SMS(),           // contracts.SMSSender (optional)
    Positions: positions.Reader(), // safe-state validation; nil ⇒ every risky command fails closed
    Events: events.Emitter(), Outbox: ob, Bus: bus, Metrics: m,
    Text: nil,                  // optional TextEncoder: SMS for non-custom types
    Retry: nil,                 // optional RetryPermitter per protocol
    Options: commands.OptionsFromConfig(cfg.Commands), Log: log,
})
registry.MustRegister(cmds)
positionsDeps.CommandResults = cmds.ResultSink() // contracts.CommandResultSink
```

`Module.Start` registers `SessionRouter.OnConnect` (offline queue flush, async, in request
order); `Stop` waits for in-flight flushes. Capabilities: `Routes`, `Jobs`
Link handlers implement `Link`, `Unlink`, `List` and `ListOwners` (owners of a property, for
`GET /permissions?propertyType=&propertyId=`).
(`commands.lifecycle` every 5 s: expiry, timeout, retry, due re-dispatch), `Links`
(device→command, group→command for saved commands, `ObjCommand`).

Routes (`/api/v1`): GET `/commands/types?deviceId=&textChannel=`, GET/POST `/commands/saved`
(`?deviceId=` = commands linked to the device and supported by its protocol),
GET/PUT/DELETE `/commands/saved/{id}`, POST `/commands/send` (header `Idempotency-Key`,
1-128 visible ASCII; 201 new, 200 + `Idempotent-Replayed: true` replay, 409 key reused with a
different body, 409 `unsafe_state` with `details.reasons`), GET `/commands?deviceId=&state=`,
GET `/commands/{id}` (with transitions), POST `/commands/{id}/approve`, POST `/commands/{id}/cancel`.

Safe-state refusals (`409 unsafe_state`, send and approve): `details.reasons[]` keeps the English
messages; `details.reasonCodes[]` = `{code, message, params?}` with codes
`position_source_unavailable | position_unavailable | no_position | position_stale {ageSeconds?, maxAgeSeconds} |
position_future | position_invalid | position_outdated | device_moving {speed, maxSpeed}` (SI: s, m/s).
The web UI localises the codes (`commands.unsafeReasons`) and formats params in the user's units.
`weblabels_test.go` guards that every catalog type, attribute key and reason code has an en/id label in
`web/src/modules/commands/locales.ts`. The stored command `error` stays the English audit text.

Lifecycle: `queued → (pending_approval) → authorized → dispatched → acknowledged | result | timeout`,
open → `expired | failed | cancelled`. Offline devices: command stays `authorized`
(`queuedOffline=true`), flushed on connect, `queuedCommandSent` event emitted. `noQueue`
attribute fails instead of queueing (upstream `KEY_NO_QUEUE`). SMS: custom `data` (or
`TextEncoder`) to the device phone → `acknowledged` when the gateway accepts. Retries only
for `RetryableTypes` (idempotent queries/settings) within `commands.maxRetries`, with
exponential backoff for transport errors and re-dispatch after timeout.

Permissions: `auth.DeviceAccess` (404), `p.CanSendCommands()` for direct commands;
`limitCommands` users may send visible saved commands (upstream `CommandResource` parity);
viewer/readonly never. Saved-command writes require `CanSendCommands`.

Risky types (`catalog.go` `RiskyTypes`): engineStop, engineResume, outputControl, alarmArm,
alarmDisarm, setOdometer, firmwareUpdate, rebootDevice, factoryReset, powerOff, setConnection,
configuration, modeDeepSleep, custom. With `commands.riskyRequireApproval` they wait in
`pending_approval` until a different tenant admin approves. At dispatch every risky command
needs a verified safe state (fail closed): latest position exists, age ≤
`commands.safeMaxPositionAge`, valid fix, not outdated, speed ≤ `commands.safeMaxSpeed`.

Results: `DeviceResult` correlates by `CommandResult.Correlation` (= command UUID sent as
`protocol.Command.ID`) or the latest dispatched command of the device; emits `commandResult`
(also for unsolicited results, key = device+time+hash). Audit: `command.request` (incl.
denied), `.authorize`, `.approval_required`, `.approve`, `.queue`, `.dispatch`,
`.reject_unsafe`, `.retry`, `.result`, `.timeout`, `.expire`, `.fail`, `.cancel`.
`command.updated` published after every committed transition.

`SendSavedCommand(ctx, tenant, saved, device, key)` serves the notifications "command" channel.

## Task → tests
| Task | Tests |
|---|---|
| TC-16-001 discovery | `TestCatalogCoversUpstreamAndValidates`, `TestTypesDiscovery` |
| TC-16-002 saved commands | `TestSavedCommandsAndLinks` |
| TC-16-003 custom validation | `TestCatalogCoversUpstreamAndValidates`, `TestSendOnlineAndIdempotency` |
| TC-16-004 routing & offline queue | `TestSendOnlineAndIdempotency`, `TestOfflineQueueFlush` |
| TC-16-005 TCP & SMS | `TestSendOnlineAndIdempotency`, `TestSMSDelivery` |
| TC-16-006 expiry/timeout/retry | `TestExpiryTimeoutRetry` |
| TC-16-007 result correlation & history | `TestResultCorrelation` |
| TC-16-008 permissions & approval | `TestPermissionsAndCrossTenant`, `TestRiskyApprovalAndSafeState` |
| TC-16-009 safe state fail closed | `TestRiskyApprovalAndSafeState` |
| TC-16-010 audit | audit assertions in `TestSendOnlineAndIdempotency`, `TestPermissionsAndCrossTenant`, `TestRiskyApprovalAndSafeState`, `TestExpiryTimeoutRetry`, `TestResultCorrelation`; HTTP: `TestCommandsHTTP` |
