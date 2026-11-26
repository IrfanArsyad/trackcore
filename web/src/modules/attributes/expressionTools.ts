import { isApiError } from '@/shared/api/client'

/**
 * Response normalisation for computed-attribute test / JEXL conversion
 * (internal/modules/attributes WIRING):
 *  - `POST /attributes/computed/test` → `{result, type, outputType, costUsed, durationMs, positionId, error?}`;
 *    compile errors are 422 with `details[{field, message, line, column, offset}]`.
 *  - `POST /attributes/computed/convert-jexl` → `{cel, diagnostics[{severity, message, position}], supported}`.
 */

export interface TestOutcome {
  ok: boolean
  value: unknown
  error?: string
  outputType?: string
  costUsed?: number
  durationMs?: number
  positionId?: number
}

export function normalizeTestResult(raw: unknown): TestOutcome {
  if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
    const r = raw as Record<string, unknown>
    const meta = {
      outputType: typeof r.outputType === 'string' ? r.outputType : undefined,
      costUsed: typeof r.costUsed === 'number' ? r.costUsed : undefined,
      durationMs: typeof r.durationMs === 'number' ? r.durationMs : undefined,
      positionId: typeof r.positionId === 'number' ? r.positionId : undefined,
    }
    if (typeof r.error === 'string' && r.error) return { ok: false, value: null, error: r.error, ...meta }
    if ('result' in r) return { ok: true, value: r.result, ...meta }
  }
  return { ok: true, value: raw }
}

export interface Diagnostic {
  severity: 'error' | 'warning' | 'info'
  message: string
  position?: number
}

export interface ConvertOutcome {
  expression: string
  supported: boolean
  diagnostics: Diagnostic[]
}

function severityOf(v: unknown): Diagnostic['severity'] {
  return v === 'error' || v === 'warning' ? v : 'info'
}

export function normalizeConvertResult(raw: unknown): ConvertOutcome {
  const r = (raw ?? {}) as Record<string, unknown>
  const expression = typeof r.cel === 'string' ? r.cel : ''
  const diags = Array.isArray(r.diagnostics) ? r.diagnostics : []
  const diagnostics: Diagnostic[] = diags.map((d) =>
    d && typeof d === 'object'
      ? {
          severity: severityOf((d as Record<string, unknown>).severity),
          message: String((d as Record<string, unknown>).message ?? ''),
          position: typeof (d as Record<string, unknown>).position === 'number' ? ((d as Record<string, unknown>).position as number) : undefined,
        }
      : { severity: 'info', message: String(d) },
  )
  const supported = typeof r.supported === 'boolean' ? r.supported : !!expression && !diagnostics.some((d) => d.severity === 'error')
  return { expression, supported, diagnostics }
}

/** Compile error locations from a 422 test/save response (`line:column message`). */
export function expressionErrors(e: unknown): string[] {
  if (!isApiError(e) || !Array.isArray(e.details)) return []
  return (e.details as Record<string, unknown>[])
    .filter((d) => d && (d.field === 'expression' || d.line !== undefined))
    .map((d) => (typeof d.line === 'number' ? `${d.line}:${typeof d.column === 'number' ? d.column : 0} ${String(d.message ?? '')}` : String(d.message ?? '')))
}

export function displayValue(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}
