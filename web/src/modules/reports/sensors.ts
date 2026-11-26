/** Core numeric position fields usable as chart keys besides telemetry sensors. */
export const CORE_CHART_KEYS = ['speed', 'altitude', 'course', 'accuracy'] as const

/**
 * Chart keys from `GET /telemetry/sensors` → `{sensors:[{key, valueType, ...}], families, units, categories}`:
 * numeric sensors only, plus core position fields. Keys must match `^[A-Za-z][A-Za-z0-9_.]{0,63}$`.
 */
export function chartKeysFromRegistry(raw: unknown): string[] {
  const list = Array.isArray(raw)
    ? raw
    : raw && typeof raw === 'object' && Array.isArray((raw as { sensors?: unknown }).sensors)
      ? (raw as { sensors: unknown[] }).sensors
      : []
  const keys = new Set<string>(CORE_CHART_KEYS)
  for (const s of list) {
    if (typeof s === 'string') keys.add(s)
    else if (s && typeof s === 'object') {
      const o = s as { key?: unknown; valueType?: unknown }
      const vt = String(o.valueType ?? '').toLowerCase()
      if (typeof o.key === 'string' && !['boolean', 'string', 'text', 'object', 'array'].includes(vt)) keys.add(o.key)
    }
  }
  return [...keys].filter((k) => /^[A-Za-z][A-Za-z0-9_.]{0,63}$/.test(k))
}
