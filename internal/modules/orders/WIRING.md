# orders — wiring (TC-19)

```go
ord := orders.New(orders.Deps{DB: db, Access: identity.Access(), Devices: devicesSvc /* auth.DeviceAccess */, Log: log})
registry.MustRegister(ord)
```

Capabilities: `Routes`. Owned tables `orders`, `order_history` (migration `01700_orders.sql`).

Routes: GET/POST `/orders` (`?status=&deviceId=&q=`), GET/PUT/DELETE `/orders/{id}`,
POST `/orders/{id}/transition` `{status, note}`, GET `/orders/{id}/history`.

Model (upstream `org.traccar.model.Order` + extensions): `{uniqueId (unique per tenant),
description, fromAddress, toAddress, fromLatitude/fromLongitude, toLatitude/toLongitude
(optional pairs), deviceId, status, attributes}`.

Lifecycle: `pending → assigned → in_progress → completed`; `cancelled` from any non-terminal
state; `assigned → pending` unassigns. `assigned`/`in_progress` require an assigned device
that is still visible to the actor. Setting a device on a pending order assigns it;
clearing it moves back to pending (forbidden while in progress); terminal orders are
immutable. Deleting the device clears the assignment (FK `SET NULL`).

Permissions: `ObjOrder` (`GrantOwner` on create, `RevokeObject` on delete; further user → order links through
identity's generic permission graph — `POST/DELETE /permissions {ownerType:user, propertyType:order}`, legacy
`/api/permissions {userId, orderId}`, UI: Users → Links → Orders — like upstream `tc_user_order`; upstream
`tc_device_order`/`tc_group_order` map to the order's `deviceId` assignment instead), device
assignment needs `auth.DeviceAccess.CanReadDevice`, writes need `RequireWrite`. Every
change is audited and appended to `order_history` (create/update/assign/unassign/transition).

## Task → tests
| Task | Tests |
|---|---|
| TC-19-001 CRUD & assignment | `TestOrderCRUDAndValidation`, `TestOrderLifecycleAndHistory`, `TestOrderPermissions` (device visibility) |
| TC-19-002 location description & lifecycle | `TestOrderCRUDAndValidation` (addresses/coordinates), `TestOrderLifecycleAndHistory` |
| TC-19-003 history & permissions | `TestOrderLifecycleAndHistory`, `TestOrderPermissions`, `TestOrderHTTP` |
