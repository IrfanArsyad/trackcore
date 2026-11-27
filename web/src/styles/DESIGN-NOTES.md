# TrackCore UI — design notes (ADR-015 refinement)

The structure stays Fleetly/Fleety (ADR-005, DESIGN-SYSTEM V4): warm neutral
sidebar, white content surface, orange primary action, map-first fleet view,
connection vs motion status always as icon + text. This pass adds a richer,
accessible palette and a clearer component hierarchy. Tokens live in
`tokens.css`; `tokens.spec.ts` enforces the contrast rules below.

## Principles adopted

1. **12-step scales, semantic roles on top.** Every hue is a 12-step scale
   with fixed jobs: 1–2 app backgrounds, 3–5 component backgrounds
   (rest/hover/pressed), 6–8 borders, 9–10 solid fills, 11–12 text (Radix
   Colors). Components never use scale steps directly; they use semantic
   tokens (`--tc-moving-soft`, `--tc-danger-border`), the "functional token"
   layer of GitHub Primer. Values are from Radix Colors v3 (MIT).
2. **Two emphasis levels per role.** *Soft* (tint + same-hue border + step-11
   text) for status chips, badges and banners; *solid* (step 9 + on-colour
   text) only for the one thing that must win attention — Primer's
   muted/emphasis pair, Atlassian's subtler/bolder accent backgrounds.
3. **Colour carries meaning, not decoration.** Teal = moving/success/online,
   amber = idle/warning, slate = stationary/offline/neutral, red =
   alarm/danger, blue = information, places and links, violet only for the AI
   assistant ("new/AI"), orange = brand action. Statuses group to the
   highest-attention colour and are always paired with an icon and a label
   (IBM Carbon status indicators; Polaris: never colour alone, warning means
   "needs attention", critical means "blocked/failed").
4. **WCAG 2.1 AA by construction.** `*-text` ≥ 4.5:1 on its own tint, on the
   white surface and on the sidebar; orange is a fill with dark text (7.2:1),
   never warning text; white text only on solids ≥ 4.5:1 (danger `#c4282e`,
   info `#0b66b8`, violet step 9). Radix step 11 targets APCA Lc 60, which in
   a few light hues falls just under WCAG 2's 4.5:1 on step 3, so `--<hue>-text`
   is darkened slightly there (documented in tokens.css). Non-text status
   marks and the switch track keep ≥ 3:1.
5. **Neutral-first density.** Data-heavy pages stay mostly neutral (Linear,
   Vercel Geist): tinted neutral for secondary buttons, a single solid orange
   primary per region, borders on steps 5–7, row hover on step 3, stripes on
   step 2. Tables: sticky header in a bounded scroll area, right-aligned
   tabular numbers, skeleton rows while loading, remembered
   comfortable/compact density on the large lists (Devices, Activity, Audit,
   Packets).
6. **Not "AI-looking".** No gradients, glassmorphism, glows or oversized
   radii; radius 6–12 px; shadows are 1–2 px hairlines except overlays;
   motion 100–150 ms colour/shadow transitions only, all disabled under
   `prefers-reduced-motion`; no emoji; the sparkle icon appears only on the
   assistant entry point. Typography is Inter with tabular figures in tables,
   slight negative tracking on headings, `cv11`/`ss01` for unambiguous IMEIs
   and plates.

## Component map

| Component | Treatment |
|---|---|
| Button | completely flat (no gradient, inner shade or drop shadow); compact heights xs 24 / sm 28 / md 32 (default) / lg 36 px, inputs 32 px; `primary` solid orange, `secondary` surface + border (default), `outline` for toolbars beside inputs, `ghost`, `danger` solid red, `danger-soft`; sizes xs/sm/md/lg; loading spinner keeps width; focus ring 2 px blue offset |
| IconButton | ghost (muted icon → fg on hover), secondary, outline, map, danger; `pressed` = orange tint + orange-text icon |
| Badge | tones neutral/success/warning/danger/info/primary/violet × soft/outline/solid, optional dot or icon |
| Status | MotionBadge / ConnectionBadge / admin StatusText: icon + text, `pill` tint in tables and cards |
| DataTable | refined header, hover, optional zebra, sticky header, skeleton, density footer, selected row = orange tint only (no accent bar) |
| Tabs | orange underline, tinted count chip on the active tab |
| Inputs/selects | step-7 border, hover step 8, focus = blue border + 3 px soft ring; drawn chevron for native selects |
| Toasts | tinted icon tile per tone, medium-weight message |
| Dialog | layered shadow, muted footer band, bottom-sheet variant (mobile assistant) |
| Sidebar | active item = white raised pill with orange icon; quick-add is a quiet surface button with an orange plus (the page header keeps the single orange action); credit "Powered by studiolab.id" under the organisation block |
| Settings / Admin sub nav | active item = orange tint + orange semibold text, no accent bar; hover = neutral tint |
| Selects / slider | native selects draw a thin 1.5 px chevron; `.tc-range` = 4 px track filled orange up to the value, 14 px ringed thumb |
| Vehicle card | four equal action tiles (icon over label, one row at any label length); favourite star beside the close button |
| Auth pages | card centred vertically with logo + tagline above, faint dot grid fading out behind it |
| Activity | event type badges: severity first (alarm red, warning amber), then category (teal start/online, blue places/commands, neutral other) |

## Sources

- Radix Colors — Understanding the scale: https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale
- GitHub Primer — Color overview (functional vs base tokens, muted/emphasis): https://primer.style/foundations/color/overview
- Atlassian Design — Color, accents (subtlest…bolder backgrounds, pairing rules): https://atlassian.design/foundations/color-new/accents
- Shopify Polaris — Palettes and roles (info/success/warning/critical semantics): https://polaris.shopify.com/design/colors/palettes-and-roles
- IBM Carbon — Status indicator pattern (≥ 2 of colour/shape/symbol, severity colours, 3:1 non-text): https://carbondesignsystem.com/patterns/status-indicator-pattern/
- Vercel Geist — Colors (component bg / border / solid / text steps): https://vercel.com/geist/colors
- WCAG 2.1 SC 1.4.3 Contrast (Minimum) and 1.4.11 Non-text Contrast: https://www.w3.org/TR/WCAG21/
