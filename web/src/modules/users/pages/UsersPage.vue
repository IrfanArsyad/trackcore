<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Link2 } from '@lucide/vue'
import type { User } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import LinksDialog from '@/shared/crud/LinksDialog.vue'
import type { FieldDef, FormModel, PropertyType } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import Badge from '@/shared/ui/Badge.vue'
import { useFormat } from '@/shared/composables/useFormat'
import { assignableRoles, formToUser, roleRank, userToForm } from '../roles'

/** Users (TC-02): CRUD with role, flags, limits and permission connections. */
const { t } = useI18n()
const session = useSession()
const fmt = useFormat()
const canWrite = computed(() => session.can('manager') && session.can('write'))
const roles = computed(() => assignableRoles(session.principal))
const isAdmin = computed(() => session.principal?.role === 'admin')
const isServerAdmin = computed(() => !!session.principal?.serverAdmin)
const minPassword = computed(() => {
  const n = (session.serverInfo as { passwordMinLength?: number } | null)?.passwordMinLength
  return typeof n === 'number' && n > 0 ? n : 8
})
function toPayload(f: FormModel): Record<string, unknown> {
  return formToUser(f, { quotas: isAdmin.value, serverAdmin: isServerAdmin.value })
}

const linksOpen = ref(false)
const linkUser = ref<User | null>(null)
const PROPS: PropertyType[] = ['device', 'group', 'geofence', 'notification', 'calendar', 'attribute', 'driver', 'command', 'maintenance', 'user']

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
      hint: mode === 'create' ? t('users.passwordCreateHint') : t('users.passwordEditHint'),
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
    { key: 'userLimit', label: t('users.userLimit'), hint: t('users.userLimitHint'), type: 'number', step: 1, min: -1, visible: () => isAdmin.value },
    { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
  ]
}

const defaults = (): FormModel => ({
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
  deviceLimit: -1,
  userLimit: 0,
  serverAdmin: false,
  attributes: {},
})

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
      path="/users"
      :title="t('users.title')"
      :columns="columns"
      :fields="fields"
      :item-name="(u: User) => u.name || u.email"
      :create-label="t('users.create')"
      :can-write="canWrite"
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
          <span v-if="!asUser(row).readonly && !asUser(row).deviceReadonly && !asUser(row).limitCommands" class="text-muted">–</span>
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
