# JEXL compatibility inventory (TC-12-006, ADR-006)

TrackCore evaluates computed attributes with **CEL-Go** (`cel.dev/cel-go` v0.33.4).
Upstream Traccar v6.17.0 (Apache-2.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`)
evaluates **Apache Commons JEXL 3** scripts in `org.traccar.handler.ComputedAttributesProvider`:
`JexlBuilder().strict(true).namespaces({"math": java.lang.Math}).sandbox(...)`, features
`localVar`/`loops`/`newInstance` gated by `processing.computedAttributes.*` config keys,
`structuredLiteral(true)`. The JEXL context contains every `Position` getter, the
flattened position attribute map, optionally device attributes
(`processing.computedAttributes.deviceAttributes`) and `last<Name>` values of the previous
position (`processing.computedAttributes.lastAttributes`).

`POST /api/v1/attributes/computed/convert-jexl {expression, attribute?}` converts the subset below
(`jexl.go`) and returns `{cel, diagnostics:[{severity, message, position}], supported}`.
`position` is the 0-based byte offset in the JEXL source. Converted output is always
compiled in the production CEL environment before `supported=true` is returned.
Conversions are verified by `TestConvertJEXLTable` (evaluated against a fixture position),
unsupported constructs by `TestConvertJEXLDiagnostics`, robustness by `FuzzConvertJEXL`.

## Context mapping

| Upstream JEXL variable | CEL | Notes |
|---|---|---|
| position getters `latitude longitude altitude speed course accuracy address valid outdated protocol deviceTime fixTime serverTime totalDistance distance` | same top-level names | **speed is m/s** in TrackCore (upstream knots): the converter emits `knots(speed)` and an info diagnostic. Times are CEL timestamps. `address` is `''` when absent. |
| `id`, `deviceId` | `id` (int), `deviceId` (string UUID) | converter emits `double(id)` so arithmetic works |
| flattened attribute `fuel` | `attributes.fuel` (`attributes['key']` when not a CEL identifier) | missing keys raise a runtime error → attribute skipped, as upstream strict mode does. Exceptions, as in upstream: a bare attribute used as ternary condition (`ignition ? 1 : 0` → `has(attributes.ignition) && attributes.ignition ? …`), `?:` and `??`. `empty(x)` returns true for a missing attribute where upstream fails |
| device attribute `fuelCapacity` | `device.fuelCapacity` (effective device attributes: server < groups < device) | converter maps bare identifiers to `attributes` only; rewrite device keys manually |
| `lastSpeed`, `lastFuel` | `knots(last.speed)`, `last.fuel` (previous position fields + attributes) | `last` is empty for the first position |

## Feature inventory

| JEXL feature | Status | CEL output / diagnostic |
|---|---|---|
| number, string (`'..'`/`".."`), `true false null` literals | converted | numbers always emitted as CEL doubles (`5` → `5.0`) because JSON attribute numbers are doubles |
| number suffixes `L l d D f F b B h H`, hex `0x1F` | converted | suffix dropped, value emitted as double |
| arithmetic `+ - * /` | converted | `/` is floating point (info diagnostic; upstream integer operands used integer division, warning for two integer literals) |
| `%`, `mod` | converted (warning) | `double(int(a) % int(b))` |
| `div` | converted | `/` |
| string concatenation `'a' + x` | converted (warning) | non-string side wrapped in `string()` |
| comparisons `== != < <= > >=` and word forms `eq ne lt le gt ge` | converted | `CrossTypeNumericComparisons` enabled |
| logical `&& \|\| !` and `and or not` | converted | non-boolean operands → comparison with zero / non-empty (warning) |
| ternary `c ? a : b` | converted | branch types must unify in CEL (checked) |
| elvis `a ?: b` | converted (warning) | `has(attributes.a) ? attributes.a : b`; JEXL also treats false/0/'' as missing |
| null coalescing `a ?? b` | converted | `has(attributes.a) ? attributes.a : b` |
| `x == null`, `x != null` | converted | `!has(attributes.x)` / `has(attributes.x)`; `address == null` → `address == ''`; other fields are never null (constant, warning) |
| `empty(x)`, `empty x` | converted | `(!has(path) \|\| size(path) == 0)` |
| `size(x)`, `size x`, `x.length()`, `x.size()` | converted | `double(size(x))` |
| `=~` with array literal | converted | `x in [..]` |
| `=~` / `!~` with string pattern, `x.matches('re')` | converted (warning) | `string(x).matches('^(?:re)$')` (full match like Java); RE2 syntax only — look-around, back-references → error |
| `=~` / `!~` with a variable pattern | unsupported | error |
| `=^ !^ =$ !$` (starts/ends with) | converted | `startsWith` / `endsWith` |
| string methods `startsWith endsWith contains` | converted | CEL standard |
| `equals`, `equalsIgnoreCase` | converted | `==`, `lowerAscii() ==` |
| `toUpperCase`, `toLowerCase` | converted (info) | `upperAscii()`, `lowerAscii()` (ASCII only) |
| `trim`, `strip` | converted | `trim()` (ext.Strings) |
| `indexOf`, `lastIndexOf`, `substring`, `replace`, `isEmpty`, `toString` | converted | ext.Strings, int arguments wrapped in `int()` |
| other methods (`charAt`, `split`, `format`, `getClass`, …) | unsupported | error |
| `math:abs ceil floor sqrt signum` | converted | `math.abs` … (ext.Math) |
| `math:round`, `math:rint` | converted (warning) | `math.round` rounds half away from zero (Java `Math.round` rounds half up) |
| `math:min`, `math:max` | converted | `math.least`, `math.greatest` |
| `math:pow log exp sin cos tan atan2 random …` | unsupported | error (no CEL equivalent in the approved extensions) |
| other namespaces (`java:`, custom functions) | unsupported | error |
| bitwise `& \| ^ ~ << >>` | converted (warning) | `double(math.bitAnd(int(a), int(b)))` etc. |
| unsigned shift `>>>` | unsupported | error |
| array literal `[a, b]`, map literal `{'k': v}` | converted | CEL list / map literals |
| index `x[i]`, nested property `x.y` on attribute values | converted | map/list access (`int()` for numeric indexes) |
| null-safe navigation `a?.b` | unsupported | error |
| local variables `var`/`let`/`const`, assignments `= += …`, `++ --` | unsupported | error (config-gated upstream, disabled by default) |
| loops `for while do`, `break continue` | unsupported | error; use CEL macros `all/exists/map/filter` manually |
| `if/else`, `switch`, `return`, `try/throw` statements | unsupported | error; use ternaries |
| multiple statements `a; b` | unsupported | error (a single trailing `;` is accepted) |
| lambdas `function(x){}`, `x -> …` | unsupported | error |
| `new(...)` object creation | unsupported | error (sandboxed upstream) |
| template strings `` `...${x}` `` | unsupported | error |
| range / spread `...`, annotations `#pragma`, `@` | unsupported | error |
| comments `//`, `##`, `/* */` | supported | stripped |

## Semantic differences (documented deviations)

* **Units:** TrackCore positions are SI (speed m/s, distances m). The converter keeps upstream
  knot values: inputs become `knots(speed)` / `knots(last.speed)` and, when the target
  attribute is `speed`, the result is wrapped in `fromKnots(...)`. Existing `knots()` and
  `fromKnots()` calls are kept, so converting twice never scales twice. Expressions written
  directly in CEL are not converted and use m/s. Expressions sent to the upstream-compatible
  API are JEXL, i.e. in knots; an unchanged stored expression is kept as is.
* **Numbers:** attribute numbers are JSON doubles; CEL has no implicit int↔double arithmetic,
  so the converter emits doubles and casts to `int()` only for integer-only operations.
* **Output coercion:** see `coerce` in `cel.go` — `number` accepts int/uint/double and numeric
  strings, `boolean` accepts booleans and `"true"/"false"`, `string` formats any value
  (lists/maps as JSON). Upstream casts and logs `ClassCastException`; both skip the attribute
  on failure. A `null` result removes the attribute (same as upstream).
* **Early/late split:** upstream runs attributes with `priority < 0` in an early handler
  (before filtering) and the rest late. TrackCore runs one enricher stage (Order 200, after
  telemetry calibration); negative priorities simply execute last.
* **Errors:** upstream strict mode throws on undefined variables; CEL raises "no such key".
  In both cases the single attribute is skipped and the position is still stored. Upstream
  protects a bare variable used as ternary condition and the `?:`/`??` operands; the converter
  emits `has()` guards for exactly these cases. Verified against a running Traccar 6.17.0 by the
  `EVAL` exchanges of `tests/compat/diffimport_test.go` (same position, same expressions).
