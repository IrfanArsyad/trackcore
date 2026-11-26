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
  icon + text. Status fills that fail contrast as text have separate `*-text` tokens; muted text is
  `#707070` (the palette's `#737373` is 4.4:1 on the `#F7F7F5` sidebar).
- Map basemap is grayscale via `raster-saturation: -1` (tiles only, markers keep their colours);
  dark theme inverts tile brightness.
- Every string is translated (en, id); `src/shared/i18n/i18n.spec.ts` enforces key and placeholder parity.
- Live updates are applied once per animation frame (`modules/tracking/store.ts`); the vehicle list is
  virtualized (`shared/composables/useVirtualList.ts`).
