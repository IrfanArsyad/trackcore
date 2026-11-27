# TrackCore web UI

Vue 3 + TypeScript + Vite single-page app embedded into the Go binary
(`internal/webassets`, `go:embed all:dist`). Design direction: Fleetly shell/list +
Fleety trip card (`trackcore/design`, ADR-005).

## Scripts (run inside WSL via `~/.local/bin/tcenv "cd web && …"`)

| Script | Purpose |
|---|---|
| `npm run dev` | Vite dev server; proxies `/api` and `/ws` to `TRACKCORE_DEV_BACKEND` (default `http://127.0.0.1:8082`) |
| `npm run build` | `vue-tsc -b` + production build into `../internal/webassets/dist` (empties it, then restores `.gitkeep`) |
| `npm run typecheck` / `lint` | vue-tsc (strict) / ESLint flat config (vue + ts, zero warnings) |
| `npm test` | Vitest (jsdom) unit and component tests |
| `npm run e2e` | Playwright (desktop + `@mobile` Pixel 7) against the dev server with a fully mocked API and WebSocket (`e2e/fixtures/mockApi.ts`, payloads mirror the real backend); includes axe WCAG 2.1 AA scans. First run: `npm run e2e:install` |
| `npm run e2e:live` | Opt-in core journeys (`e2e/live/`) against a real server serving the embedded build: `E2E_LIVE_URL` (default `http://127.0.0.1:8082`), `E2E_LIVE_EMAIL` / `E2E_LIVE_PASSWORD` (default: dev seed admin). Creates and deletes its own temporary device and geofence |

## Structure

```
src/app        router, routes (meta: titleKey, caps, liveToggle, fullBleed), guards, nav, shell layout
src/shared     api client (CSRF, error envelope), ws client (snapshot/delta/resync/backoff),
               i18n (en/id), formatters (units, timezones), session/permissions/preferences/lookups,
               ui kit (Reka UI based), crud (ResourcePage, FormDialog, LinksDialog), map (MapLibre)
src/modules/<domain>  pages, components, store/helpers, locales.ts ({ en, id } under the <domain> namespace)
src/styles     semantic light/dark tokens (tokens.css) mapped into Tailwind v4 (main.css)
e2e            Playwright specs + mocked API fixture
```

## Conventions

- API contract: `apps/trackcore/docs/API-ROUTES.md`. Unsafe requests send `X-CSRF-Token`
  (from `GET/POST /session`); errors show their `requestId`; lists are `{items,nextCursor}`.
- Permissions (`src/shared/session/permissions.ts`) mirror `internal/core/auth/principal.go`;
  route `meta.caps` + nav filtering + 403 page. The server stays authoritative.
- Connection (online/offline/unknown) and motion (moving/idle/stationary) are always shown with
  icon + text. A stale position (device offline, or fix older than the snapshot's `staleAfter` =
  `tracking.offlineTimeout`, re-evaluated every 30 s against server-aligned time) has no motion: it shows
  "Outdated", its speed only as "last known speed", no ongoing trip, and counts as offline/outdated in the
  legend (`shared/status/status.ts` `isStale`, `modules/tracking/tracked.ts` `trackedStale`; also on the
  public share page).
- Units come only from `useFormat` / `shared/format/units.ts` (`speedLabel`, `distanceLabel`, `volumeLabel`),
  localized per UI language (Indonesian `km/j`); never hard-code unit symbols. Values shown side by side
  (maintenance start/interval) use `distanceInUnit` (never switches to metres); odometer readings use
  `odometer` (0/missing = no odometer → "–", trips page and summary report alike).
- Status colours come from 12-step scales mapped to semantic tokens (`src/styles/tokens.css`,
  principles and sources in `src/styles/DESIGN-NOTES.md`); `src/styles/tokens.spec.ts` enforces WCAG AA
  for every text token on its tint and on the surfaces. Status fills that fail contrast as text have
  separate `*-text` tokens.
- The optional AI assistant (`src/modules/assistant`, ADR-015) is hidden unless `GET /assistant/info`
  reports `enabled: true`. Answers stream over SSE (`fetch` + ReadableStream, `sse.ts`) and are rendered
  from a safe Markdown AST with render functions (`markdown.ts`, `MarkdownView.ts`) — never `v-html`.
- Basemaps come from the `/tracking/map-config` catalogue (raster tile templates or vector style
  URLs, incl. our own `public/map-styles/vivid.json`). Raster basemaps are grayscale by default via
  `raster-saturation: -1` (tiles only, markers keep their colours; user preference `mapGrayscale`);
  switching styles keeps all app layers (`shared/map/basemap.ts`). Maps start flat and north-up; every map rotates and vector
  styles can tilt (3D button, right-drag, Shift + arrow keys; raster styles stay flat, `shared/map/view.ts`); a
  compass button resets north and tilt. Marker clustering follows `map-config.clustering` (`map.clustering`). Markers are arrows or category
  vehicle icons (`markerStyle`, `modules/vehicles`).
- Every string is translated (en, id); `src/shared/i18n/i18n.spec.ts` enforces key and placeholder parity.
- Form inputs follow the app language, not the browser locale: date/time fields use
  `shared/ui/DateTimeInput.vue` (text in the locale's field order, 24-hour clock, also accepts ISO typing;
  the model keeps the native `YYYY-MM-DD` / `HH:mm` / `YYYY-MM-DDTHH:mm` formats; `TextField` with
  `type="date|time|datetime-local"` and `FormRenderer` `datetime` use it), file pickers use
  `shared/ui/FileInput.vue` (localized button + file name; `id`, `accept` and `@change` reach the native input).
  Never use a raw `<input type="date|time|datetime-local|file">`.
- Live updates are applied once per animation frame (`modules/tracking/store.ts`); the vehicle list is
  virtualized (`shared/composables/useVirtualList.ts`).

## Error messages (localised API errors)

The server sends `{"error":{code,message,details}}` with a stable `code` and an English
`message`. Never print `e.message` directly; use `errorMessage(e)` / `errorDetail(e)` /
`toast.fromError(e)` from `src/shared/composables/errors.ts` (`ErrorAlert`, `FormDialog` and
`States` already do). Resolution order (`src/shared/api/errorRules.ts`):

1. **message rules** — code + exact (case-insensitive) server message or a RegExp → i18n key;
2. **code rules** — code + a `details` condition (e.g. `quota_exceeded` with `details.userLimit`);
3. `errors.<code>` for every specific code (`totp_setup_required`, `rate_limited`, …);
4. generic codes (`forbidden`, `conflict`, `not_found`, `bad_request`, `unavailable`,
   `precondition_failed`): English shows the server message, other locales the localised
   generic text plus the server message as a secondary detail line;
5. the server message, then `errors.unknown`.

`validation_failed` field messages (`ApiError.fieldErrors`) go through **field rules** in
non-English locales (`rawFieldErrors` keeps the server text); English keeps the server text.

**Adding codes/messages for your module:** create `src/modules/<module>/errors.ts`

```ts
import type { ErrorRules } from '@/shared/api/errorRules'
export default {
  messages: [{ code: 'conflict', match: 'a device with this identifier is already registered', key: 'devices.errors.duplicate' }],
  codes: [{ code: 'unsafe_state', key: 'commands.errors.unsafe' }],
  fields: [{ match: /^range exceeds maximum of (.+)$/, key: 'history.errors.range', params: (m) => ({ max: m?.[1] }) }],
} satisfies ErrorRules
```

and put the keys (en + id) in that module's `locales.ts`. The files are collected
automatically (`import.meta.glob`); module rules win over the core rules. A brand-new
specific error code only needs `errors.<code>` in `src/shared/i18n/locales/{en,id}.ts`.
Examples: `src/modules/auth/errors.ts` (identity), `src/modules/admin/errors.ts`.

## Identity notes

- Password minimum: always `session.minPasswordLength` (from `GET /server/info`
  `passwordMinLength`, server default 10) for hints and client validation.
- `security.totpEnforce`: sessions with `totpSetupRequired` are routed to `/setup-2fa`
  (guard + the API client's `onTotpSetupRequired` hook for 403 `totp_setup_required`);
  enrolment shows the server-rendered QR code (`qrCode` PNG data URI) with the secret and
  otpauth URI as manual fallback.
