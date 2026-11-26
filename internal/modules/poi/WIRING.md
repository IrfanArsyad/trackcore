# poi — wiring (TC-20)

```go
poiMod := poi.New(poi.Deps{DB: db, Access: identity.Access(), Egress: egressPolicy, Log: log})
registry.MustRegister(poiMod)
// tracking GET /tracking/map-config may include tenant overlays:
//   layers, _ := poiMod.Service.TenantLayers(ctx, tenantID) // enabled layers only
```

Capabilities: `Routes`. Owned tables `pois` (PostGIS `geometry(Point,4326)` generated from
latitude/longitude, GIST index) and `map_layers` (migration `01800_poi.sql`).

Routes: GET/POST `/poi` (`?q=&category=&bbox=` + paging), GET/PUT/DELETE `/poi/{id}`,
GET `/poi/search?q=&bbox=minLon,minLat,maxLon,maxLat&category=` (at least one criterion;
LIKE wildcards matched literally; name-prefix matches first), POST `/poi/import?dryRun=`
(GeoJSON FeatureCollection, ≤ 5 MiB, ≤ 5000 Point features, per-feature diagnostics, valid
features imported in one transaction), GET `/poi/export` (`application/geo+json`,
re-importable), GET `/map/layers` (any user of the tenant), PUT `/map/layers`
`{layers:[{name,type:xyz|wms,urlTemplate,attribution,minZoom,maxZoom,opacity,enabled}]}`
(tenant admin, replaces the list, ≤ 20 layers).

Layer validation: known placeholders only (`{z} {x} {y} {-y} {s} {r} {quadkey}
{bbox-epsg-3857} {width} {height} {ratio}`), xyz needs z/x/y (or quadkey), wms needs
`{bbox-epsg-3857}`, only `{s}` in the host, https only (`AllowHTTPLayers` to relax), no
credentials/fragments, and the sample-expanded URL must pass `egress.Policy.ValidateURL`
(no loopback/private/metadata IP literals or `localhost`/`.internal` names unless the policy
allows private destinations). Attribution is plain text (no `<`/`>`), ≤ 500 characters.

PUT accepts the exact GET shape: read-only `id`, `updatedAt` are ignored, `position`
orders the list (stable; absent = array order); unknown fields are still rejected
(regression `TestMapLayersRoundTrip`).

Permissions: `ObjPOI` (`GrantOwner`/`RevokeObject`), writes need `RequireWrite`.

## Task → tests
| Task | Tests |
|---|---|
| TC-20-001 CRUD, category, coordinates | `TestPOICRUDAndValidation`, `TestPOISearchAndPermissions` (permissions, cross-tenant) |
| TC-20-002 map display, search, external layers | `TestPOISearchAndPermissions`, `TestGeoJSONImportExport`, `TestMapLayers`, `TestPOIHTTP` |
