import type { FormModel } from '@/shared/crud/types'

/** Tenant as returned by the identity module (`status` instead of a `disabled` flag). */
export interface TenantRow {
  id: string
  name: string
  status?: 'active' | 'suspended' | string
  attributes?: Record<string, unknown>
  createdAt?: string
  updatedAt?: string
}

/**
 * Body for `POST/PUT /tenants[/{id}]`. The server decodes strictly, so only
 * `name`, `status`, `attributes` and (create only) `admin` are sent.
 */
export function tenantPayload(f: FormModel, mode: 'create' | 'edit'): Record<string, unknown> {
  const body: Record<string, unknown> = {
    name: String(f.name ?? '').trim(),
    status: f.status === 'suspended' ? 'suspended' : 'active',
    attributes: (f.attributes as Record<string, unknown>) ?? {},
  }
  const email = String(f.adminEmail ?? '').trim()
  const name = String(f.adminName ?? '').trim()
  const password = String(f.adminPassword ?? '')
  if (mode === 'create' && (email || name || password)) body.admin = { email, name, password }
  return body
}
