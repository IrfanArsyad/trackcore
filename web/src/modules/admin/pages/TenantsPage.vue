<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useSession } from '@/shared/session/session'
import { useFormat } from '@/shared/composables/useFormat'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import Badge from '@/shared/ui/Badge.vue'
import { tenantPayload, type TenantRow } from '../tenants'

/**
 * Tenants (TC-02, server admin), identity module: `GET/POST /tenants`, `GET/PUT/DELETE /tenants/{id}`.
 * Body `{name, status: active|suspended, attributes, admin?: {email,name,password}}` (strict decode;
 * `admin` only on create).
 */
const { t } = useI18n()
const session = useSession()
const fmt = useFormat()
const canWrite = computed(() => session.can('serverAdmin') && session.can('write'))
const minPassword = computed(() => session.minPasswordLength)

/** Deleting a tenant removes all of its data: name it, list the consequences, require typing the name. */
function deleteConfirm(x: TenantRow) {
  return {
    title: t('admin.tenants.deleteTitle', { name: x.name }),
    message: t('admin.tenants.deleteMessage', { name: x.name }),
    confirmLabel: t('admin.tenants.deleteConfirm'),
    typeToConfirm: x.name,
  }
}

const columns = computed<Column<TenantRow>[]>(() => [
  { key: 'name', label: t('admin.tenants.name'), sortable: true },
  { key: 'status', label: t('admin.tenants.status'), sortable: true },
  { key: 'createdAt', label: t('common.createdAt'), sortable: true, format: (r) => fmt.dateTime(r.createdAt), hideOnMobile: true },
])

const statusOptions = computed(() => [
  { value: 'active', label: t('admin.tenants.active') },
  { value: 'suspended', label: t('admin.tenants.suspended') },
])

function adminRequired(f: FormModel): boolean {
  return [f.adminEmail, f.adminName, f.adminPassword].some((v) => String(v ?? '').trim() !== '')
}

function fields(mode: 'create' | 'edit'): FieldDef[] {
  const base: FieldDef[] = [
    { key: 'name', label: t('admin.tenants.name'), type: 'text', required: true, full: true },
    { key: 'status', label: t('admin.tenants.status'), type: 'select', required: true, options: statusOptions.value, hint: t('admin.tenants.statusHint'), full: true },
    { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
  ]
  if (mode === 'edit') return base
  // Custom validators only run for non-empty values, so an incomplete
  // administrator block is reported on the fields the user did fill in.
  const complete = (f: FormModel) => [f.adminEmail, f.adminName, f.adminPassword].every((v) => String(v ?? '').trim() !== '')
  const partial = (_v: unknown, f: FormModel) => (adminRequired(f) && !complete(f) ? t('admin.tenants.adminHint') : undefined)
  return [
    ...base,
    { key: 'adminEmail', label: t('admin.tenants.adminEmail'), type: 'email', hint: t('admin.tenants.adminHint'), autocomplete: 'off', validate: partial },
    { key: 'adminName', label: t('admin.tenants.adminName'), type: 'text', autocomplete: 'off', validate: partial },
    {
      key: 'adminPassword',
      label: t('admin.tenants.adminPassword'),
      type: 'password',
      validate: (v, f) => {
        const p = partial(v, f)
        if (p) return p
        return String(v ?? '').length < minPassword.value ? t('validation.minLength', { min: minPassword.value }) : undefined
      },
    },
  ]
}

const defaults = (): FormModel => ({ name: '', status: 'active', attributes: {}, adminEmail: '', adminName: '', adminPassword: '' })
const fromItem = (x: TenantRow): FormModel => ({ name: x.name, status: x.status ?? 'active', attributes: { ...(x.attributes ?? {}) } })
</script>

<template>
  <div class="flex flex-col gap-4">
    <p class="text-[13px] text-muted">{{ t('admin.tenants.intro') }}</p>
    <ResourcePage
      path="/tenants"
      :title="t('adminNav.tenants')"
      :columns="columns"
      :fields="fields"
      :item-name="(x: TenantRow) => x.name"
      :create-label="t('admin.tenants.create')"
      :can-write="canWrite"
      :defaults="defaults"
      :from-item="fromItem"
      :to-payload="tenantPayload"
      :delete-confirm="deleteConfirm"
      :search-keys="['name']"
      :empty-title="t('admin.tenants.empty')"
      :empty-hint="t('admin.tenants.emptyHint')"
      dialog-size="md"
    >
      <template #cell-status="{ row }">
        <Badge :tone="(row as TenantRow).status === 'suspended' ? 'warning' : 'success'">
          {{ (row as TenantRow).status === 'suspended' ? t('admin.tenants.suspended') : t('admin.tenants.active') }}
        </Badge>
      </template>
    </ResourcePage>
  </div>
</template>
