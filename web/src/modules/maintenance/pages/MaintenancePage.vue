<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'
import { useAssign } from '@/shared/crud/useAssign'
import { CircleCheckBig, History } from '@lucide/vue'
import type { Maintenance } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { usePreferences } from '@/shared/session/preferences'
import { distanceLabel } from '@/shared/format/units'
import { intlLocale } from '@/shared/i18n'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import Tabs from '@/shared/ui/Tabs.vue'
import type { Column, MenuAction } from '@/shared/ui/types'
import { fromApi, kindOf, STANDARD_TYPES, toApi, type MaintenanceKind } from '../units'
import { useMaintenanceFormat } from '../useMaintenanceFormat'
import CompleteDialog from '../components/CompleteDialog.vue'
import HistoryDialog from '../components/HistoryDialog.vue'
import StatusPanel from '../components/StatusPanel.vue'

/** Maintenance items, completion and per-device status (TC-18). */
const { t } = useI18n()
const { assignTarget, assignOpen, assignReadonly, assignAction } = useAssign()
const session = useSession()
const prefs = usePreferences()
const mf = useMaintenanceFormat()
const tab = ref('items')

const KINDS: MaintenanceKind[] = [...STANDARD_TYPES, 'custom']
const unitText = computed(() => ({
  totalDistance: distanceLabel(prefs.distanceUnit, intlLocale(prefs.locale)),
  hours: t('maintenance.unitHours'),
  date: t('maintenance.unitDays'),
  custom: '',
}))

function label(base: string, k: MaintenanceKind) {
  const u = unitText.value[k]
  return u ? `${base} (${u})` : base
}

const fields = computed<FieldDef[]>(() => {
  const f: FieldDef[] = [
    { key: 'name', label: t('common.name'), type: 'text', required: true },
    { key: 'kind', label: t('common.type'), type: 'select', required: true, options: KINDS.map((k) => ({ value: k, label: t(`maintenance.types.${k}`) })) },
    {
      key: 'customType',
      label: t('maintenance.attributeKey'),
      type: 'text',
      required: true,
      hint: t('maintenance.attributeKeyHint'),
      visible: (form) => form.kind === 'custom',
      validate: (v) => (/^[A-Za-z][\w.]*$/.test(String(v ?? '')) ? undefined : t('maintenance.attributeKeyInvalid')),
    },
  ]
  for (const k of KINDS) {
    const vis = (form: FormModel) => form.kind === k
    if (k === 'date') f.push({ key: 'start_date', label: t('maintenance.startDate'), type: 'datetime', required: true, visible: vis })
    else f.push({ key: `start_${k}`, label: label(t('maintenance.start'), k), type: 'number', required: true, min: 0, visible: vis, hint: t('maintenance.startHint') })
    f.push({ key: `period_${k}`, label: label(t('maintenance.period'), k), type: 'number', required: true, min: 0.000001, visible: vis, hint: t('maintenance.periodHint') })
  }
  f.push({ key: 'attributes', label: t('common.attributes'), type: 'attributes' })
  return f
})

function defaults(): FormModel {
  return { name: '', kind: 'totalDistance', customType: '' }
}

function fromItem(m: Maintenance): FormModel {
  const k = kindOf(m.type)
  return {
    name: m.name,
    kind: k,
    customType: k === 'custom' ? m.type : '',
    [k === 'date' ? 'start_date' : `start_${k}`]: fromApi(k, 'start', m.start, prefs.distanceUnit),
    [`period_${k}`]: fromApi(k, 'period', m.period, prefs.distanceUnit),
    attributes: { ...(m.attributes ?? {}) },
  }
}

function toPayload(f: FormModel) {
  const k = f.kind as MaintenanceKind
  return {
    name: String(f.name ?? '').trim(),
    type: k === 'custom' ? String(f.customType ?? '').trim() : k,
    start: toApi(k, 'start', f[k === 'date' ? 'start_date' : `start_${k}`], prefs.distanceUnit),
    period: toApi(k, 'period', f[`period_${k}`], prefs.distanceUnit),
    attributes: f.attributes ?? {},
  }
}

const columns = computed<Column<Maintenance>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'type', label: t('common.type'), sortable: true, format: (m) => mf.typeLabel(m.type) },
  { key: 'start', label: t('maintenance.start'), align: 'right', format: (m) => mf.value(m.type, 'start', m.start), hideOnMobile: true },
  { key: 'period', label: t('maintenance.period'), align: 'right', format: (m) => mf.value(m.type, 'period', m.period) },
])

const completeOpen = ref(false)
const historyOpen = ref(false)
const current = ref<Maintenance | null>(null)
function extraActions(m: Maintenance): MenuAction[] {
  return [
    assignAction(m.id, m.name),
    {
      label: t('maintenance.markComplete'),
      icon: CircleCheckBig,
      hidden: !session.can('write'),
      onSelect: () => {
        current.value = m
        completeOpen.value = true
      },
    },
    {
      label: t('common.history'),
      icon: History,
      onSelect: () => {
        current.value = m
        historyOpen.value = true
      },
    },
  ]
}
const itemName = (m: Maintenance) => m.name
const tabs = computed(() => [
  { value: 'items', label: t('maintenance.tabItems') },
  { value: 'status', label: t('maintenance.tabStatus') },
])
</script>

<template>
  <Tabs v-model="tab" :tabs="tabs" :label="t('nav.maintenance')">
    <template #items>
      <ResourcePage
        path="/maintenance"
        :title="t('nav.maintenance')"
        :columns="columns"
        :fields="fields"
        :item-name="itemName"
        :create-label="t('maintenance.create')"
        :can-write="session.can('write')"
        :defaults="defaults"
        :from-item="fromItem"
        :to-payload="toPayload"
        :extra-actions="extraActions"
        lookup="maintenance"
        :search-keys="['name', 'type']"
        :empty-title="t('maintenance.empty')"
        :empty-hint="t('maintenance.emptyHint')"
      />
  <AssignOwnersDialog
    v-if="assignTarget"
    v-model:open="assignOpen"
    property-type="maintenance"
    :property-id="assignTarget.id"
    :title="t('assign.title', { name: assignTarget.name })"
    :readonly="assignReadonly"
  />
      <CompleteDialog v-model:open="completeOpen" :item="current" />
      <HistoryDialog v-model:open="historyOpen" :item="current" />
    </template>
    <template #status>
      <StatusPanel />
    </template>
  </Tabs>
</template>
