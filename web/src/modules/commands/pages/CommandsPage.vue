<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'
import { useAssign } from '@/shared/crud/useAssign'
import { Send } from '@lucide/vue'
import { api } from '@/shared/api/client'
import type { CommandRecord, CommandType, SavedCommand } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import Tabs from '@/shared/ui/Tabs.vue'
import Button from '@/shared/ui/Button.vue'
import SendCommandDialog from '../components/SendCommandDialog.vue'
import CommandHistory from '../components/CommandHistory.vue'
import { normalizeTypes } from '../sendCommand'
import { commandTypeLabel } from '../labels'

/** Commands settings (TC-16): saved commands, history (approve/cancel), send. */
const { t } = useI18n()
const { assignTarget, assignOpen, assignReadonly, assignAction } = useAssign()
const session = useSession()
const tab = ref('saved')
const sendOpen = ref(false)
const history = ref<InstanceType<typeof CommandHistory> | null>(null)
const types = ref<CommandType[]>([])
const canWrite = computed(() => session.can('write'))
// limitCommands accounts can still send linked saved commands (saved-only mode in the dialog).
const canSend = computed(() => session.can('commands') || (!!session.principal?.limitCommands && session.can('write')))

onMounted(async () => {
  try {
    types.value = normalizeTypes(await api.get('/commands/types'))
  } catch {
    types.value = []
  }
})

const tabs = computed(() => [
  { value: 'saved', label: t('commands.saved') },
  { value: 'history', label: t('commands.history') },
])

const columns = computed<Column<SavedCommand>[]>(() => [
  { key: 'description', label: t('commands.description'), sortable: true },
  { key: 'type', label: t('commands.type'), sortable: true, format: (r) => commandTypeLabel(r.type) },
  { key: 'textChannel', label: t('commands.textChannel'), hideOnMobile: true },
])

const fields = computed<FieldDef[]>(() => [
  { key: 'description', label: t('commands.description'), type: 'text', required: true },
  {
    key: 'type',
    label: t('commands.type'),
    type: 'select',
    required: true,
    options: () => {
      const opts = types.value.map((x) => ({ value: x.type, label: commandTypeLabel(x.type) }))
      return opts.length ? opts : [{ value: 'custom', label: commandTypeLabel('custom') }]
    },
  },
  { key: 'textChannel', label: t('commands.textChannel'), hint: t('commands.textChannelHint'), type: 'switch' },
  { key: 'attributes', label: t('commands.parameters'), type: 'attributes' },
])

const defaults = (): FormModel => ({ description: '', type: null, textChannel: false, attributes: {} })

function onSent(c: CommandRecord) {
  history.value?.add(c)
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <Teleport defer to="#page-actions">
      <Button
        :variant="tab === 'history' ? 'primary' : 'secondary'"
        :icon="Send"
        :disabled="!canSend"
        :title="canSend ? undefined : t('commands.noPermission')"
        data-testid="open-send-command"
        @click="sendOpen = true"
      >
        {{ t('commands.send') }}
      </Button>
    </Teleport>
    <p v-if="!canSend" class="text-[13px] text-muted" role="note" data-testid="commands-no-permission">{{ t('commands.noPermission') }}</p>
    <Tabs v-model="tab" :tabs="tabs" :label="t('settingsNav.commands')">
      <template #saved>
        <p class="mb-3 text-[13px] text-muted" role="note" data-testid="commands-saved-link-note">{{ t('commands.savedLinkHint') }}</p>
        <ResourcePage
          :extra-actions="(x: SavedCommand) => [assignAction(x.id, x.description || commandTypeLabel(x.type))]"
          path="/commands/saved"
          :title="t('commands.saved')"
          :columns="columns"
          :fields="fields"
          :item-name="(c: SavedCommand) => c.description || commandTypeLabel(c.type)"
          :create-label="t('commands.newSaved')"
          :can-write="canWrite"
          :defaults="defaults"
          :search-keys="['description', 'type']"
          lookup="savedCommands"
          :empty-title="t('commands.savedEmpty')"
          :empty-hint="t('commands.savedEmptyHint')"
        />
  <AssignOwnersDialog
    v-if="assignTarget"
    v-model:open="assignOpen"
    property-type="command"
    :property-id="assignTarget.id"
    :title="t('assign.title', { name: assignTarget.name })"
    :readonly="assignReadonly"
  />
      </template>
      <template #history>
        <CommandHistory ref="history" />
      </template>
    </Tabs>
    <SendCommandDialog v-model:open="sendOpen" device-id="" @sent="onSent" />
  </div>
</template>
