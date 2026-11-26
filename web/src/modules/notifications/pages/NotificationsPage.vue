<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'
import { useAssign } from '@/shared/crud/useAssign'
import { FlaskConical } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import Tabs from '@/shared/ui/Tabs.vue'
import Button from '@/shared/ui/Button.vue'
import TemplatesPanel from '../components/TemplatesPanel.vue'
import DeliveriesPanel from '../components/DeliveriesPanel.vue'
import PushSubscribe from '../components/PushSubscribe.vue'
import TestNotificationDialog from '../components/TestNotificationDialog.vue'
import { ALARM_TYPES, formToRule, isGeofenceType, normalizeChannels, normalizeTypes, ruleToForm, usableChannels, type ChannelInfo, type Rule, type TypeInfo, webhookSecretValid } from '../normalize'
import { alarmLabel, channelLabel, eventTypeLabel } from '../labels'

/** Notifications (TC-15): rules, templates per language, deliveries, test, browser push. */
const { t } = useI18n()
const { assignTarget, assignOpen, assignReadonly, assignAction } = useAssign()
const session = useSession()
const lookups = useLookups()
void lookups.ensure('geofences').catch(() => undefined)
const canWrite = computed(() => session.can('write'))
const tab = ref('rules')
const typeInfos = ref<TypeInfo[]>([])
const types = computed(() => typeInfos.value.map((x) => x.type))
const channels = ref<ChannelInfo[]>([])
const testOpen = ref(false)

onMounted(async () => {
  const [ty, ch] = await Promise.allSettled([api.get('/notifications/types'), api.get('/notifications/channels')])
  if (ty.status === 'fulfilled') typeInfos.value = normalizeTypes(ty.value)
  if (ch.status === 'fulfilled') channels.value = normalizeChannels(ch.value)
})

const channelNames = computed(() => usableChannels(channels.value))
const alarmOptions = computed(() => {
  const fromServer = typeInfos.value.find((x) => x.type === 'alarm')?.alarms ?? []
  return (fromServer.length ? fromServer : [...ALARM_TYPES]).map((a) => ({ value: a, label: alarmLabel(a) }))
})
/** Only usable channels (enabled + configured on the server) can be selected. */
const channelOptions = computed(() => channelNames.value.map((c) => ({ value: c, label: channelLabel(c) })))
const channelsHint = computed(() => {
  const off = channels.value.filter((c) => !(c.enabled && c.configured)).map((c) => channelLabel(c.channel))
  return off.length ? `${t('notifications.channelsHint')} ${t('notifications.unavailableChannels', { list: off.join(', ') })}` : t('notifications.channelsHint')
})
const tabs = computed(() => [
  { value: 'rules', label: t('notifications.rules') },
  { value: 'templates', label: t('notifications.templates') },
  { value: 'deliveries', label: t('notifications.deliveries') },
])

const columns = computed<Column<Rule>[]>(() => [
  { key: 'type', label: t('notifications.type'), sortable: true, sortValue: (r) => eventTypeLabel(r.type), format: (r) => eventTypeLabel(r.type) },
  { key: 'description', label: t('common.description'), hideOnMobile: true },
  { key: 'channels', label: t('notifications.notificators'), format: (r) => (Array.isArray(r.channels) && r.channels.length ? r.channels.map(channelLabel).join(', ') : '–') },
  { key: 'always', label: t('notifications.always'), hideOnMobile: true },
])

const fields = computed<FieldDef[]>(() => [
  {
    key: 'type',
    label: t('notifications.type'),
    type: 'select',
    required: true,
    options: () => types.value.map((x) => ({ value: x, label: eventTypeLabel(x) })),
  },
  { key: 'description', label: t('common.description'), type: 'text' },
  {
    key: 'channels',
    label: t('notifications.notificators'),
    type: 'multiselect',
    required: true,
    hint: channelsHint.value,
    options: () => channelOptions.value,
  },
  {
    key: 'webhookUrl',
    label: t('notifications.webhookUrl'),
    type: 'text',
    required: true,
    placeholder: 'https://',
    visible: (f) => Array.isArray(f.channels) && (f.channels as string[]).includes('webhook'),
  },
  {
    key: 'webhookSecret',
    label: t('notifications.webhookSecret'),
    type: 'password',
    autocomplete: 'new-password',
    hint: t('notifications.webhookSecretHint'),
    visible: (f) => Array.isArray(f.channels) && (f.channels as string[]).includes('webhook'),
    validate: (v) => (webhookSecretValid(v) ? undefined : t('notifications.webhookSecretLength')),
  },
  {
    key: 'alarms',
    label: t('notifications.alarms'),
    type: 'multiselect',
    required: true,
    hint: t('notifications.alarmsHint'),
    visible: (f) => f.type === 'alarm',
    options: () => alarmOptions.value,
  },
  {
    key: 'geofenceIds',
    label: t('notifications.geofences'),
    type: 'multiselect',
    hint: t('notifications.geofencesHint'),
    visible: (f) => isGeofenceType(f.type),
    options: () => lookups.list<{ id: string; name: string }>('geofences').map((g) => ({ value: g.id, label: g.name })),
  },
  { key: 'always', label: t('notifications.always'), hint: t('notifications.alwaysHint'), type: 'switch' },
  { key: 'calendarId', label: t('common.calendar'), type: 'entity', entity: 'calendars' },
  {
    key: 'commandId',
    label: t('notifications.command'),
    hint: t('notifications.commandHint'),
    type: 'entity',
    entity: 'savedCommands',
    visible: (f) => Array.isArray(f.channels) && (f.channels as string[]).includes('command'),
  },
  { key: 'attributes', label: t('common.attributes'), type: 'attributes' },
])

const defaults = (): FormModel => ({
  type: null,
  description: '',
  always: false,
  // web is the default channel (channels may still be loading on ?create=1)
  channels: !channels.value.length || channelNames.value.includes('web') ? ['web'] : [],
  alarms: [],
  geofenceIds: [],
  webhookUrl: '',
  webhookSecret: '',
  calendarId: null,
  commandId: null,
  attributes: {},
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button :icon="FlaskConical" :disabled="!canWrite" data-testid="open-test-notification" @click="testOpen = true">{{ t('notifications.test') }}</Button>
    </Teleport>
    <Tabs v-model="tab" :tabs="tabs" :label="t('settingsNav.notifications')">
      <template #rules>
        <ResourcePage
          :extra-actions="(x: Rule) => [assignAction(x.id, x.description || eventTypeLabel(x.type))]"
          path="/notifications"
          :title="t('notifications.rules')"
          :columns="columns"
          :fields="fields"
          :item-name="(r: Rule) => r.description || eventTypeLabel(r.type)"
          :create-label="t('notifications.create')"
          :can-write="canWrite"
          :defaults="defaults"
          :from-item="ruleToForm"
          :to-payload="formToRule"
          :search-keys="['type', 'description']"
          lookup="notifications"
          :empty-title="t('notifications.empty')"
          :empty-hint="t('notifications.emptyHint')"
        />
  <AssignOwnersDialog
    v-if="assignTarget"
    v-model:open="assignOpen"
    property-type="notification"
    :property-id="assignTarget.id"
    :title="t('assign.title', { name: assignTarget.name })"
    :readonly="assignReadonly"
  />
        <PushSubscribe class="mt-6" :channels="channels" />
      </template>
      <template #templates>
        <TemplatesPanel :can-write="session.can('admin')" />
      </template>
      <template #deliveries>
        <DeliveriesPanel />
      </template>
    </Tabs>
    <TestNotificationDialog v-model:open="testOpen" :channels="channels" />
  </div>
</template>
