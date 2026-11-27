# calendars — wiring (TC-14)

## Construction
```go
cal := calendars.New(calendars.Deps{
    DB:     db,             // *database.DB
    Access: identityAccess, // auth.Access (ObjCalendar links)
    Outbox: ob,             // optional: calendar.deleted
    Log:    log,            // optional
    // Now, CacheSize (default 1024), CacheTTL (default 60s) optional
})
registry.MustRegister(cal)
// contracts.CalendarEvaluator for devices / geofences / notifications / reports:
var evaluator contracts.CalendarEvaluator = cal.Service
```
Manifest: id `calendars`, version 1.0.0, optional, depends on `identity`.
No consumers, jobs, links or enrichers. Publishes the durable
`calendar.deleted` (`contracts.CalendarDeleted`, keyed per calendar) in the
delete transaction; devices, geofences, notifications and reports consume it
(`<module>.calendar-deleted`) and set their `calendar_id` to NULL. Assignment links (user→calendar) are
managed by identity's permission graph via `auth.Access`; the permissions API
needs no calendars-owned link handler.

## Routes (`/api/v1`, authenticated) — add to `contracts/openapi.json`
| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | /calendars?limit=&cursor= | read | visible calendars (`Access.Visible`) |
| POST | /calendars | write | `{name, data, attributes}`; `data` = iCalendar text, validated |
| POST | /calendars/import?name= | write | raw body `text/calendar` (also text/plain, application/ics, application/octet-stream), ≤ 256 KiB; name defaults to X-WR-CALNAME, then first SUMMARY |
| GET | /calendars/{id} | read | 404 when not visible / other tenant |
| PUT | /calendars/{id} | write | partial update of present fields |
| DELETE | /calendars/{id} | write | `Access.RevokeObject` + `calendar.deleted`: devices, geofences, notifications and report schedules clear `calendar_id` (upstream `ON DELETE SET NULL`); until the consumers ran, the evaluator already treats the missing id as "no calendar" (always active). Upstream **deletes** scheduled reports with their calendar (`fk_reports_calendarid ON DELETE CASCADE`); TrackCore keeps them and drops only the calendar filter. The UI delete dialog lists the visible devices, geofences, notifications and report schedules that still reference the calendar |
| POST | /calendars/{id}/check | read | `{time?}` (default now) → `{calendarId, time, active, periods:[{start,end,summary}]}` |

Writes require `auth.RequireWrite` (viewer / readonly → 403) plus
`Access.CanWrite`; creation calls `Access.GrantOwner`; every mutation writes an
audit record (`calendar.create|import|update|delete`) in the same transaction.

## Table (migration `01200_calendars.sql`)
`calendars(tenant_id, id, legacy_id identity unique, name 1..200, data text ≤ 256 KiB, attributes jsonb, created_at, updated_at)`, PK `(tenant_id,id)`, RLS forced.

## Evaluation contract (TC-14-004)
`Service.Active(ctx, tenant, calendarID *uuid.UUID, at)`:
* nil / `uuid.Nil` → `true` (no restriction);
* id not found **in that tenant** (deleted, or another tenant's id) → `true`
  — upstream skips the check when the calendar object is missing; this never
  reveals foreign data;
* stored data that fails to parse (only possible by bypassing validation) →
  `(false, error)` so callers do not silently treat it as active;
* otherwise `Schedule.Active(at)` — upstream `Calendar.checkMoment`.

Consumers store the id themselves (devices `calendar_id`, geofences
`calendar_id`, notifications, report schedules) and call the evaluator.
`Service.Periods(ctx, tenant, id, at)` returns matching periods for internal use.
Parsed schedules are cached per (tenant,id) in a bounded LRU; local
updates/deletes invalidate immediately, other instances within `CacheTTL`.

## Semantics (ported from Traccar v6.17.0 `org.traccar.model.Calendar`)
* Floating date-times → UTC; DATE values → UTC days; `Z` → instants; TZID →
  wall clock in that zone with DST-correct recurrence (wall time fixed across
  transitions; gaps shift forward, overlaps take the earlier offset like Java
  `ZonedDateTime.of`). Expansion runs on a naive wall-clock timeline with
  rrule-go; HOURLY/DAILY/WEEKLY open rules are re-anchored near the probe so
  cost does not grow with calendar age.
* TZID resolution: IANA (embedded `time/tzdata`), Windows names, path-prefixed
  IANA (`/mozilla.org/.../Europe/Berlin`), in-file VTIMEZONE via
  `X-LIC-LOCATION` or a fixed-offset definition.
* Supported: RRULE (multiple), EXRULE, EXDATE (DATE-valued EXDATE on timed
  events excludes the whole day), RDATE (DATE, DATE-TIME, PERIOD),
  RECURRENCE-ID overrides (moved occurrence replaces the master's, `STATUS:CANCELLED`
  removes it), DTEND (same zone = nominal, other zone = exact) or DURATION
  (W/D nominal, H/M/S exact).

## Validation limits
≤ 256 KiB data (`MaxDataBytes`; mirrored by the web pre-check `MAX_ICS_BYTES` in `web/src/modules/calendars/ical.ts`, guarded by `TestWebCalendarLimitMatchesServer`), ≤ 8192 bytes per line, ≤ 1000 VEVENTs, ≤ 10 RRULE/EXRULE and ≤ 5000
EXDATE/RDATE values per event, COUNT ≤ 20000, event length ≤ 366 days. All
problems are reported as `validation_failed` details on field `data`.

## Known gaps / deviations
* Period boundaries are start-inclusive, end-exclusive (upstream boundary
  behaviour is untested there).
* DATE-TIME events without DTEND/DURATION are rejected (zero-length events can
  never be active).
* FREQ=SECONDLY/MINUTELY and `RECURRENCE-ID;RANGE=THISANDFUTURE` are rejected.
* VTIMEZONE definitions with DST rules are only honoured when their TZID
  (or `X-LIC-LOCATION`) maps to a known IANA/Windows zone.
* VEVENT `STATUS:CANCELLED` on a master event is ignored (as upstream).
