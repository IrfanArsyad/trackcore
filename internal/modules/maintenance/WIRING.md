# maintenance — wiring (TC-18)

```go
mnt := maintenance.New(maintenance.Deps{
    DB: db, Access: identity.Access(), Devices: devicesSvc /* auth.DeviceAccess */,
    Directory: devices.Directory(), Events: events.Emitter(), Outbox: ob, Log: log,
    Positions: positions.Reader(), // optional: seeds status current values before tracking state exists
})
registry.MustRegister(mnt)
reportsDeps.Maintenance = mnt.Reader()       // contracts.MaintenanceReader
notificationsDeps.Maintenance = mnt.Reader()
```

Capabilities: `Routes`, `Consumers` (`maintenance.thresholds` on `position.created`),
Link handlers implement `Link`, `Unlink`, `List` and `ListOwners` (owners of a property, for
`GET /permissions?propertyType=&propertyId=`).
`Jobs` (`maintenance.date` every minute), `Links` (device→maintenance, group→maintenance).

Routes: GET/POST `/maintenance` (`?deviceId=` = items applying to the device),
GET/PUT/DELETE `/maintenance/{id}`, POST `/maintenance/{id}/complete`
`{deviceId, notes, odometer?, hours?}`, GET `/maintenance/{id}/history?deviceId=`,
GET `/maintenance/status?deviceId=` → `{deviceId, items:[{maintenanceId, name, type, start,
period, currentValue, lastDue, nextDue, remaining, overdue, lastCompletion}]}`.

Types: `totalDistance` (metres, position `totalDistance`), `hours` (position attribute, upstream
unit ms), any numeric position attribute key (e.g. `odometer`, `obdOdometer`), upstream
`serverTime|deviceTime|fixTime` (epoch ms), and `date` (start = unix seconds, period =
seconds, evaluated by the scheduler job; baseline = item creation so past thresholds do not fire).

Detection (port of `MaintenanceEventHandler`): thresholds `start + k·period`; an event fires
when the value moves from the previous observation (persisted in `maintenance_state`, replay
safe) across a threshold; zero values = no data; the first observation seeds the state;
late positions are ignored; skipped intervals fire once for the highest k. `period = 0` is
a one-shot threshold (extension). Event `maintenance`, key `maintenance:<id>:<device>:<k>`,
`maintenanceId`, `positionId`, attributes `{<type>: value, threshold, index, maintenanceName}`.
Changing type/start/period resets tracking state.

Status: items without tracking state take the current value from the latest
position (`Deps.Positions`), so `nextDue` is correct before the next position arrives
(regression `TestStatusSeedsFromLatestPosition`).

Status/recurrence: `lastDue` = highest threshold ≤ current value; overdue when no completion
covers it (completion value ≥ lastDue; value = explicit odometer/hours, completion time for
date items, else the last observed value); `nextDue` = overdue ? lastDue : next threshold.

## Task → tests
| Task | Tests |
|---|---|
| TC-18-001 CRUD & assignment | `TestMaintenanceCRUDPermissions`, `TestLinksValidation`, `TestThresholdEventsFromPositions` (ForDevice via group ancestry) |
| TC-18-002 mileage/hours/date thresholds | `TestCrossingMatchesUpstream`, `TestThresholdEventsFromPositions`, `TestDateSchedule` |
| TC-18-003 recurring schedule & completion history | `TestCompletionStatusAndHistory`, `TestDateSchedule` |
| TC-18-004 due event & notification | `TestThresholdEventsFromPositions`, `TestDateSchedule`, `TestMaintenanceHTTPAndOutbox` (notifications deliver `maintenance` events, template `maintenance.*`) |
