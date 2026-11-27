<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarCheck } from '@lucide/vue'
import type { Calendar } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column, MenuAction } from '@/shared/ui/types'
import CalendarTools from '../components/CalendarTools.vue'
import CheckMomentDialog from '../components/CheckMomentDialog.vue'
import { useFormat } from '@/shared/composables/useFormat'
import { countEvents, MAX_ICS_BYTES, validateICalendar } from '../ical'
import { eventTypeLabel } from '@/modules/notifications/labels'
import { findCalendarReferences, joinNames, REFERENCE_KINDS, referenceCount } from '../references'

/** Calendars (TC-14): iCalendar editor, .ics import, weekly builder, check moment. */
const { t } = useI18n()
const session = useSession()
const fmt = useFormat()
const canWrite = computed(() => session.can('write'))
const checkOpen = ref(false)
const checking = ref<Calendar | null>(null)

const columns = computed<Column<Calendar>[]>(() => [
  { key: 'name', label: t('common.name'), sortable: true },
  { key: 'events', label: t('calendars.events'), align: 'right', format: (r) => String(countEvents(r.data ?? '')) },
])

const fields = computed<FieldDef[]>(() => [
  { key: 'name', label: t('common.name'), type: 'text', required: true, full: true },
  {
    key: 'data',
    label: t('calendars.data'),
    type: 'code',
    rows: 10,
    required: true,
    hint: t('calendars.dataHint'),
    validate: (v) => {
      const e = validateICalendar(String(v ?? ''))
      return e ? t(`calendars.errors.${e}`, { max: fmt.bytes(MAX_ICS_BYTES) }) : undefined
    },
  },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

const defaults = (): FormModel => ({ name: '', data: '', attributes: {} })

/** Warns which objects use the calendar; they become unrestricted ("always active") once it is deleted. */
async function deleteNotice(c: Calendar): Promise<string | null> {
  const refs = await findCalendarReferences(c.id, (n) => n.description || eventTypeLabel(n.type))
  if (!referenceCount(refs)) return null
  const lines = REFERENCE_KINDS.filter((k) => refs[k].length).map((k) =>
    t(`calendars.deleteRefs.${k}`, { n: refs[k].length, names: joinNames(refs[k], (n) => t('calendars.deleteRefs.more', { n })) }),
  )
  return [t('calendars.deleteRefs.intro'), ...lines.map((l) => `• ${l}`), t('calendars.deleteRefs.effect')].join('\n')
}

function extraActions(c: Calendar): MenuAction[] {
  return [
    {
      label: t('calendars.check'),
      icon: CalendarCheck,
      onSelect: () => {
        checking.value = c
        checkOpen.value = true
      },
    },
  ]
}
</script>

<template>
  <div>
    <ResourcePage
      path="/calendars"
      :title="t('calendars.title')"
      :columns="columns"
      :fields="fields"
      :item-name="(c: Calendar) => c.name"
      :create-label="t('calendars.create')"
      :can-write="canWrite"
      :defaults="defaults"
      :search-keys="['name']"
      lookup="calendars"
      :extra-actions="extraActions"
      :delete-notice="deleteNotice"
      :empty-title="t('calendars.empty')"
      :empty-hint="t('calendars.emptyHint')"
      dialog-size="xl"
    >
      <template #form-extra="{ form, set }">
        <CalendarTools :name="String(form.name ?? '')" :disabled="!canWrite" @data="set('data', $event)" />
      </template>
    </ResourcePage>
    <CheckMomentDialog v-model:open="checkOpen" :calendar="checking" />
  </div>
</template>
