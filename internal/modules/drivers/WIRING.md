# drivers — wiring (TC-17)

```go
drv := drivers.New(drivers.Deps{
    DB: db, Access: identity.Access(), Devices: devicesSvc /* auth.DeviceAccess */,
    Directory: devices.Directory(), Events: events.Emitter(), Outbox: ob, Log: log,
    // IdentifierKeys: defaults to driverUniqueId, rfid, iButton, ibutton, card
})
registry.MustRegister(drv)
reportsDeps.Drivers = drv.Reader()      // contracts.DriverReader
notificationsDeps.Drivers = drv.Reader()
```

Capabilities: `Routes`, `Consumers` (`drivers.associations` on `position.created`, partition
Link handlers implement `Link`, `Unlink`, `List` and `ListOwners` (owners of a property, for
`GET /permissions?propertyType=&propertyId=`).
= device), `Links` (device→driver, group→driver), `Enrichers` (`drivers`, Order 300).

Routes: GET/POST `/drivers` (`?q=`, `?deviceId=` = drivers assigned to the device directly or
via its group ancestry), GET/PUT/DELETE `/drivers/{id}`, GET `/drivers/{id}/history?from=&to=`
(max 366 days; only associations on devices visible to the caller).

Model: `{name, uniqueId (unique per tenant), identifiers[] (RFID/iButton aliases, ≤20,
unique per tenant across uniqueIds and aliases, case-insensitive), attributes}`.

Enricher: reads the first identifier among `driverUniqueId`, `rfid`, `iButton`, `ibutton`,
`card` (numbers normalized), maps aliases to the driver's canonical `uniqueId` (30 s cache)
and writes `attributes.driverUniqueId`; unknown identifiers are kept verbatim (upstream).

Association history (`driver_history`, one open row per device): a position with a
different driver closes the open row and opens a new one and emits `driverChanged`
(key `driverChanged:<device>:<positionId>`, attributes `driverUniqueId`,
`previousDriverUniqueId`, `driverId`). Divergence from upstream `DriverEventHandler`
(documented): comparison is against the open association rather than the previous position,
so positions without driver data do not cause a spurious change event; late positions
(older than the open association) never rewrite history.

Reports: `DriverReader.ByUniqueID` also resolves aliases (unknown ⇒ `nil, nil`); the
non-contract `Service.DeviceAssociations(ctx, tenant, device, from, to, limit)` provides
per-device driver intervals (see requested contract change in the final report).

## Task → tests
| Task | Tests |
|---|---|
| TC-17-001 CRUD & identifiers | `TestDriverCRUDAndIdentifiers` |
| TC-17-002 RFID/iButton mapping | `TestEnricherRFIDMapping`, `TestAssociationHistoryAndEvents` (raw `rfid` key) |
| TC-17-003 device/group assignment | `TestDriverAssignmentLinks` |
| TC-17-004 history & change events | `TestAssociationHistoryAndEvents`, `TestConsumerThroughOutbox` |
| TC-17-005 reports & permissions | `TestDriverPermissions`, `TestDriverCRUDAndIdentifiers` (DriverReader), `TestDriverHTTP` |
