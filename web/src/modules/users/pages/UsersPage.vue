<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Link2, ShieldOff } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { confirm } from '@/shared/composables/confirm'
import { toast } from '@/shared/composables/toast'
import type { User } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import LinksDialog from '@/shared/crud/LinksDialog.vue'
import type { FieldDef, FormModel, PropertyType } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import Badge from '@/shared/ui/Badge.vue'
import { useFormat } from '@/shared/composables/useFormat'
import { assignableRoles, FALLBACK_QUOTAS, formToUser, normalizeQuotaDefaults, roleRank, userToForm, type QuotaDefaults } from '../roles'

/** Users (TC-02): CRUD with role, flags, limits and permission connections. */
const { t } = useI18n()
const session = useSession()
const fmt = useFormat()
const canWrite = computed(() => session.can('manager') && session.can('write'))
const roles = computed(() => assignableRoles(session.principal))
const isAdmin = computed(() => session.principal?.role === 'admin')
const isServerAdmin = computed(() => !!session.principal?.serverAdmin)
const minPassword = computed(() => session.minPasswordLength)
// Quota defaults of new accounts (admin settings limits.deviceLimit / limits.userLimit),
// readable by tenant administrators only — the only accounts that may set quotas.
const quotaDefaults = ref<QuotaDefaults | null>(null)
// creating waits for the defaults (success or failure) so the form is prefilled with the real values
const quotaReady = ref(!isAdmin.value)
if (isAdmin.value) {
  api
    .get<unknown>('/users/defaults')
    .then((r) => (quotaDefaults.value = normalizeQuotaDefaults(r)))
    .catch(() => (quotaDefaults.value = null))
    .finally(() => (quotaReady.value = true))
}
// the values the open create form was prefilled with (defaults may arrive after the form opened)
let prefilled: QuotaDefaults = FALLBACK_QUOTAS
function toPayload(f: FormModel, mode: 'create' | 'edit' = 'edit'): Record<string, unknown> {
  // create: quotas still equal to the prefilled server defaults are omitted, so the server applies its role-aware default
  const quota = mode === 'create' ? prefilled : undefined
  return formToUser(f, { quotas: isAdmin.value, serverAdmin: isServerAdmin.value, quotaDefaults: quota })
}

const linksOpen = ref(false)
const linkUser = ref<User | null>(null)
// Same user → property types as the permissions page (and upstream tc_user_* tables, incl. tc_user_order).
const PROPS: PropertyType[] = ['device', 'group', 'geofence', 'notification', 'calendar', 'attribute', 'driver', 'command', 'maintenance', 'user', 'order', 'poi', 'forwarder']

const columns = computed<Column<User>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'email', label: t('common.email'), sortable: true, hideOnMobile: true },
  { key: 'role', label: t('users.role'), sortable: true, sortValue: (r) => -roleRank(r.role) },
  { key: 'flags', label: t('users.flags'), hideOnMobile: true },
  { key: 'status', label: t('common.status'), sortValue: (r) => (r.disabled ? 1 : 0) },
])

const fields = (mode: 'create' | 'edit', item?: User): FieldDef[] => {
  const editingSelf = mode === 'edit' && item?.id === session.principal?.userId
  return [
    { key: 'name', label: t('common.name'), type: 'text', required: true, autocomplete: 'off' },
    { key: 'email', label: t('common.email'), type: 'email', required: true, autocomplete: 'off' },
    { key: 'phone', label: t('common.phone'), type: 'text' },
    {
      key: 'password',
      label: t('users.password'),
      type: 'password',
      required: mode === 'create',
      hint: mode === 'create' ? t('users.passwordCreateHint', { min: minPassword.value }) : t('users.passwordEditHint', { min: minPassword.value }),
      // the server refuses own password changes here (PUT /account/password)
      visible: () => !editingSelf,
      validate: (v) => (typeof v === 'string' && v && v.length < minPassword.value ? t('validation.minLength', { min: minPassword.value }) : undefined),
    },
    {
      key: 'role',
      label: t('users.role'),
      type: 'select',
      required: true,
      options: () => {
        const list = [...roles.value]
        if (item && !list.includes(item.role)) list.push(item.role)
        return list.map((r) => ({ value: r, label: t(`user.roles.${r}`), disabled: !roles.value.includes(r) }))
      },
      disabled: () => editingSelf,
    },
    { key: 'expirationTime', label: t('users.expiration'), type: 'datetime' },
    { key: 'readonly', label: t('users.readonly'), hint: t('users.readonlyHint'), type: 'switch', disabled: () => editingSelf },
    { key: 'deviceReadonly', label: t('users.deviceReadonly'), hint: t('users.deviceReadonlyHint'), type: 'switch', disabled: () => editingSelf },
    { key: 'limitCommands', label: t('users.limitCommands'), hint: t('users.limitCommandsHint'), type: 'switch', disabled: () => editingSelf },
    { key: 'disabled', label: t('users.disabled'), hint: t('users.disabledHint'), type: 'switch', disabled: () => editingSelf },
    { key: 'serverAdmin', label: t('users.serverAdmin'), hint: t('users.serverAdminHint'), type: 'switch', visible: () => isServerAdmin.value, disabled: () => editingSelf },
    { key: 'deviceLimit', label: t('users.deviceLimit'), hint: t('users.deviceLimitHint'), type: 'number', step: 1, min: -1, visible: () => isAdmin.value },
    { key: 'userLimit', label: t('users.userLimit'), hint: t('users.userLimitHint'), type: 'number', step: 1, min: -1, visible: (f) => isAdmin.value && f.role === 'manager' },
    { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
  ]
}

const defaults = (): FormModel => {
  prefilled = quotaDefaults.value ?? FALLBACK_QUOTAS
  return {
    name: '',
    email: '',
    phone: '',
    password: '',
    role: roles.value.includes('operator') ? 'operator' : (roles.value[roles.value.length - 1] ?? 'viewer'),
    readonly: false,
    deviceReadonly: false,
    limitCommands: false,
    disabled: false,
    expirationTime: null,
    // server defaults (-1 = unlimited, 0 = none; upstream userLimit semantics); sent only when changed
    deviceLimit: prefilled.deviceLimit,
    userLimit: prefilled.userLimit,
    serverAdmin: false,
    attributes: {},
  }
}

const page = ref<{ reload: () => Promise<void> | void } | null>(null)

/** Admins and managing managers may reset another user's lost authenticator. */
function canResetTotp(u: User): boolean {
  return canWrite.value && !!u.totpEnabled && u.id !== session.principal?.userId && (!u.serverAdmin || isServerAdmin.value)
}

async function resetTotp(u: User) {
  const name = u.name || u.email
  const ok = await confirm({
    title: t('users.totpResetTitle'),
    message: t('users.totpResetMessage', { name }),
    confirmLabel: t('users.totpReset'),
    danger: true,
  })
  if (!ok) return
  try {
    await api.delete(`/users/${encodeURIComponent(u.id)}/totp`)
    toast.success(t('users.totpResetDone', { name }))
    void page.value?.reload()
  } catch (e) {
    toast.fromError(e)
  }
}

function extraActions(u: User): MenuAction[] {
  return [
    {
      label: t('users.connections'),
      icon: Link2,
      onSelect: () => {
        linkUser.value = u
        linksOpen.value = true
      },
    },
    { label: t('users.totpReset'), icon: ShieldOff, danger: true, hidden: !canResetTotp(u), onSelect: () => void resetTotp(u) },
  ]
}

function isExpired(u: User) {
  return !!u.expirationTime && new Date(u.expirationTime).getTime() <= Date.now()
}
function asUser(r: unknown): User {
  return r as User
}
</script>

<template>
  <div>
    <ResourcePage
      ref="page"
      path="/users"
      :title="t('users.title')"
      :columns="columns"
      :fields="fields"
      :item-name="(u: User) => u.name || u.email"
      :create-label="t('users.create')"
      :can-write="canWrite && quotaReady"
      :can-delete="canWrite"
      :defaults="defaults"
      :from-item="userToForm"
      :to-payload="toPayload"
      :search-keys="['name', 'email', 'role']"
      lookup="users"
      :extra-actions="extraActions"
      :empty-title="t('users.empty')"
      :empty-hint="t('users.emptyHint')"
      dialog-size="xl"
    >
      <template #cell-role="{ row }">
        <Badge :tone="asUser(row).role === 'admin' ? 'primary' : 'neutral'">{{ t(`user.roles.${asUser(row).role}`) }}</Badge>
      </template>
      <template #cell-flags="{ row }">
        <span class="flex flex-wrap gap-1">
          <Badge v-if="asUser(row).readonly">{{ t('users.readonly') }}</Badge>
          <Badge v-if="asUser(row).deviceReadonly">{{ t('users.deviceReadonly') }}</Badge>
          <Badge v-if="asUser(row).limitCommands">{{ t('users.limitCommands') }}</Badge>
          <Badge v-if="asUser(row).totpEnabled" tone="success">{{ t('users.totpBadge') }}</Badge>
          <span v-if="!asUser(row).readonly && !asUser(row).deviceReadonly && !asUser(row).limitCommands && !asUser(row).totpEnabled" class="text-muted">–</span>
        </span>
      </template>
      <template #cell-status="{ row }">
        <Badge v-if="asUser(row).disabled" tone="danger">{{ t('users.disabled') }}</Badge>
        <Badge v-else-if="isExpired(asUser(row))" tone="warning" :title="fmt.dateTime(asUser(row).expirationTime)">{{ t('users.expired') }}</Badge>
        <Badge v-else tone="success">{{ t('users.active') }}</Badge>
      </template>
    </ResourcePage>
    <LinksDialog
      v-if="linkUser"
      v-model:open="linksOpen"
      owner-type="user"
      :owner-id="linkUser.id"
      :owner-name="linkUser.name || linkUser.email"
      :properties="PROPS"
      :readonly="!canWrite"
    />
  </div>
</template>
