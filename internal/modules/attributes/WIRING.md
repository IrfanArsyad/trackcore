# attributes module — wiring (TC-12)

## Construction

```go
attrs := attributes.New(attributes.Deps{
    DB:        db,                       // *database.DB
    Access:    identity.Access(),        // auth.Access (ObjAttribute, ObjGroup)
    Devices:   devicesSvc,               // auth.DeviceAccess
    Directory: devicesSvc.Directory(),   // contracts.DeviceDirectory (GroupAncestors, EffectiveAttributes, Get)
    Positions: positionsSvc,             // contracts.PositionReader (preview endpoint only)
    Limits:    attributes.DefaultLimits(), // optional; zero values use defaults
    CacheTTL:  30 * time.Second,         // optional
    Log:       log,
})
registry.MustRegister(attrs)
```

Manifest: id `attributes`, version 1.0.0, optional, dependencies `telemetry`, `devices`.

## Capabilities

| Capability | Provided |
|---|---|
| `Routes(chi.Router)` | yes (see below) |
| `Links()` | `device→attribute`, `group→attribute` (tables `attribute_device_links`, `attribute_group_links`; Link is idempotent; unknown/cross-tenant ids → 404 via composite FKs) |
| `Enrichers()` | `attributes.computed`, Order **200** (after telemetry calibration 100) |
| `Consumers()` / `Jobs()` | none |

## Routes (`/api/v1`, add to `contracts/openapi.json`)

| Method | Path | Auth |
|---|---|---|
| GET | `/attributes/computed?deviceId=&groupId=&limit=&cursor=` | any user; visible attributes (`Access.Visible(ObjAttribute)`); `deviceId` requires device visibility, `groupId` group visibility |
| POST | `/attributes/computed` | write-capable user; compiled + type-checked; `GrantOwner`; audited `attribute.create` |
| GET | `/attributes/computed/{id}` | `CanRead(ObjAttribute)` (404 otherwise) |
| PUT | `/attributes/computed/{id}` | write + `CanWrite`; full replacement; audited `attribute.update` |
| DELETE | `/attributes/computed/{id}` | write + `CanWrite`; `RevokeObject`; links cascade; audited `attribute.delete` |
| POST | `/attributes/computed/test` `{deviceId, expression, type}` | any user with device visibility; evaluates against `PositionReader.Latest` + `Previous` + effective device attributes → `{result, type, outputType, costUsed, durationMs, positionId, error?}`; compile errors → 422 with `details[{field,message,line,column,offset}]`; no position → 422 |
| POST | `/attributes/computed/convert-jexl` `{expression}` | any authenticated user → `{cel, diagnostics[{severity,message,position}], supported}` |

Body `{description, attribute, expression, type: number|boolean|string, priority}`.
`attribute` may be a position field (`valid` boolean; `latitude longitude altitude speed course accuracy` number; `address` string) — the type must match.

## CEL environment

Variables: position fields (`id deviceId protocol serverTime deviceTime fixTime valid outdated latitude longitude altitude speed course accuracy address distance totalDistance`, SI units), `attributes` (position attributes), `device` (effective device attributes), `last` (previous position fields + attributes). Extensions: `ext.Strings`, `ext.Math`, optional types, cross-type numeric comparisons.

## Limits (TC-12-004, `Limits`)

| Limit | Default |
|---|---|
| expression length | 4096 characters (also `ParserExpressionSizeLimit`), recursion 64 |
| AST nodes | 512 |
| runtime cost (`cel.CostLimit`, `OptTrackCost`) | 10000 |
| timeout (`ContextEval`, `InterruptCheckFrequency` 50) | 10 ms |
| input (position + device attributes JSON) | 64 KiB → attribute set skipped |
| string result | 4096 characters |

## Precedence (TC-12-003)

For each target key only assignments from the most specific level survive: device link, then
the device's group, then each ancestor up to the root (`DeviceDirectory.GroupAncestors`). Survivors
execute in upstream order — priority descending (Traccar `ComputedAttributesHandler`) — so earlier
results are visible to later expressions; for equal-level same-key attributes the last executed
(lowest priority) value is kept, exactly as upstream. Plans are cached per device (TTL `CacheTTL`)
and invalidated on every definition or link change.

## Tables (migration `01000_attributes.sql`)

`computed_attributes` (legacy_id identity), `attribute_device_links` (FK devices, cascade),
`attribute_group_links` (FK device_groups, cascade); all with tenant RLS.

## Known gaps

* Link-handler cache invalidation happens just before the permission transaction commits; a
  concurrent enrichment in that window can cache the old plan until `CacheTTL` expires.
* The JEXL converter maps bare identifiers to `attributes.*` only (upstream also resolves device
  attributes in the same namespace); see `JEXL-COMPAT.md` for all deviations.
* `math:pow` and other `java.lang.Math` functions without a CEL extension equivalent are reported as unsupported.
* Device attribute snapshots used by the enricher are cached up to `CacheTTL` (device attribute
  edits are not observed instantly; `devices` does not publish an invalidation hook to this module).
