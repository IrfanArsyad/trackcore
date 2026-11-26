# sharing — wiring (TC-24, TC-07-009)

Migrations: `migrations/02200_sharing.sql` (`shares`, `share_devices`,
`share_access_log`), `migrations/02201_sharing_groups.sql` (`share_groups`);
RLS; FK to devices/device_groups/tenants only.

```go
shareMod := sharing.New(sharing.Deps{
    DB:           db,
    DeviceAccess: devMod.Service,
    Devices:      devMod.Service.Directory(),
    Positions:    posMod.Service,
    Users:        identityMod.Users,     // contracts.UserDirectory (recommended: creator re-check)
    Access:       identityMod.Access,    // auth.Access (group shares by non-admins)
    Config:       cfg.Sharing,           // enabled, defaultTtl, maxTtl, rateLimit
    PublicURL:    cfg.Server.PublicURL,  // share link = <publicUrl>/share/<token> (UI route)
})
```
Capabilities: `Routes`, `PublicRoutes` (`/api/v1/public/share/{token}`, rate limited
inside the service), `Jobs` (`sharing.purge`, daily: deletes shares expired or
revoked > 90 days ago; access logs cascade).

## Routes
| Method | Path | Auth | Notes |
|---|---|---|---|
| POST | /shares | write-capable user (viewer/read-only → 403) that can read **every** device (404 otherwise) | `{name?, deviceIds[0..100], groupIds[0..20], expiresAt?}` (≥ 1 device or group; groups must be visible — linked directly or through an ancestor — 404 otherwise; without `Access` only admins may share groups); default `now+sharing.defaultTtl`, max `sharing.maxTtl`, ≥ 1 min ahead; returns `token` + `url` **once**; 403 when `sharing.enabled=false` |
| GET | /shares | creator (own) / tenant admin (all) | paginated, never returns tokens; `status` active/expired/revoked |
| GET | /shares/{id} | creator / admin | 404 otherwise |
| DELETE | /shares/{id} | creator / admin | immediate, idempotent revoke (also allowed for read-only accounts), audited |
| GET | /shares/{id}/access-log | creator / admin | `[{accessedAt, ip, userAgent, outcome}]` |
| GET | /public/share/{token} | none | `[{name,latitude,longitude,speed,course,fixTime,status}]` |

## Security decisions
* Token: 32 bytes from `crypto/rand`, base64url (43 chars); only SHA-256 stored (unique index); never logged or audited.
* Public view: per-IP and per-token token buckets (`sharing.rateLimit` req/s, burst 5×), applied before validation so enumeration burns the caller's budget; 429 + `Retry-After`.
* Unknown, malformed, expired, revoked tokens, inactive creators and disabled sharing all return the same 404 body.
* At access time the creator must still exist and be enabled (`UserDirectory`) and only devices the creator can still see are exposed (TC-24-001); when `Users` is nil this check is skipped.
* Group shares (upstream `POST /api/share/group`) are expanded at access time with `DeviceDirectory.DevicesInGroups` (nested subgroups included), so membership changes apply immediately; the creator-visibility filter still applies to the expanded set.
* Every access writes `share_access_log` (ip, user agent ≤ 256, outcome) and an `audit_log` entry (`actor_type=share`, `action=share.access`, outcome success/denied); `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex`, `Cache-Control: no-store`.
* Token → tenant resolution is the only system-scope query (hash lookup); all other reads are tenant scoped.

## Known gaps
* Upstream caps a share's expiry at the creator's account expiration; `auth.Principal` carries no expiration, so this is not applied.
