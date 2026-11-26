<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'
import { useAssign } from '@/shared/crud/useAssign'
import { History } from '@lucide/vue'
import type { DriverRow as Driver } from '../types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import DriverHistoryDialog from '../components/DriverHistoryDialog.vue'
import { MAX_IDENTIFIERS, parseIdentifiers } from '../history'

/** Drivers with RFID / iButton identifiers and vehicle history (TC-17). */
const { t } = useI18n()
const { assignTarget, assignOpen, assignReadonly, assignAction } = useAssign()
const session = useSession()

const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('common.name'), type: 'text', required: true, autocomplete: 'off' },
  {
    key: 'uniqueId',
    label: t('drivers.uniqueId'),
    type: 'text',
    required: true,
    hint: t('drivers.uniqueIdHint'),
    autocomplete: 'off',
    validate: (v) => (/\s/.test(String(v ?? '')) ? t('drivers.noWhitespace') : undefined),
  },
  {
    key: 'identifiers',
    label: t('drivers.identifiers'),
    type: 'textarea',
    rows: 2,
    hint: t('drivers.identifiersHint'),
    validate: (v) => {
      const list = parseIdentifiers(v)
      if (list.length > MAX_IDENTIFIERS) return t('drivers.tooManyIdentifiers', { max: MAX_IDENTIFIERS })
      return undefined
    },
  },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

const defaults = (): FormModel => ({ name: '', uniqueId: '', identifiers: '' })
const fromItem = (d: Driver): FormModel => ({
  name: d.name,
  uniqueId: d.uniqueId,
  identifiers: (d.identifiers ?? []).join(', '),
  attributes: { ...(d.attributes ?? {}) },
})
const toPayload = (f: FormModel) => ({
  name: String(f.name ?? '').trim(),
  uniqueId: String(f.uniqueId ?? '').trim(),
  identifiers: parseIdentifiers(f.identifiers),
  attributes: f.attributes ?? {},
})

const columns = computed<Column<Driver>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'uniqueId', label: t('drivers.uniqueId'), sortable: true },
  { key: 'identifiers', label: t('drivers.identifiers'), hideOnMobile: true, format: (d) => (d.identifiers ?? []).join(', ') || '–' },
  { key: 'attributes', label: t('common.attributes'), hideOnMobile: true, format: (d) => Object.keys(d.attributes ?? {}).join(', ') || '–' },
])

const historyOpen = ref(false)
const current = ref<Driver | null>(null)
function extraActions(d: Driver): MenuAction[] {
  return [
    assignAction(d.id, d.name),
    {
      label: t('drivers.history'),
      icon: History,
      onSelect: () => {
        current.value = d
        historyOpen.value = true
      },
    },
  ]
}
const itemName = (d: Driver) => d.name
</script>

<template>
  <div>
    <ResourcePage
      path="/drivers"
      :title="t('nav.drivers')"
      :columns="columns"
      :fields="fields"
      :item-name="itemName"
      :create-label="t('drivers.create')"
      :can-write="session.can('write')"
      :defaults="defaults"
      :from-item="fromItem"
      :to-payload="toPayload"
      :extra-actions="extraActions"
      lookup="drivers"
      :search-keys="['name', 'uniqueId', 'identifiers']"
      :empty-title="t('drivers.empty')"
      :empty-hint="t('drivers.emptyHint')"
      dialog-size="md"
    />
  <AssignOwnersDialog
    v-if="assignTarget"
    v-model:open="assignOpen"
    property-type="driver"
    :property-id="assignTarget.id"
    :title="t('assign.title', { name: assignTarget.name })"
    :readonly="assignReadonly"
  />
    <DriverHistoryDialog v-model:open="historyOpen" :driver="current" />
  </div>
</template>
