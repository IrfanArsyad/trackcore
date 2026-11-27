<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Link2, Send, ShieldAlert, TriangleAlert } from '@lucide/vue'
import { api, isApiError, itemsOf } from '@/shared/api/client'
import type { Attributes, CommandRecord, CommandType, SavedCommand } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import { toast } from '@/shared/composables/toast'
import { useTracking } from '@/modules/tracking/store'
import Dialog from '@/shared/ui/Dialog.vue'
import Button from '@/shared/ui/Button.vue'
import SelectField from '@/shared/ui/SelectField.vue'
import TextField from '@/shared/ui/TextField.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import AttributesEditor from '@/shared/ui/AttributesEditor.vue'
import States from '@/shared/ui/States.vue'
import Badge from '@/shared/ui/Badge.vue'
import { classifySendError, confirmMatches, describeUnsafeReason, IdempotencyKeys, isAwaitingApproval, normalizeTypes, paramAttributes, stateTone, unsafeReasonDetails, type CommandParam, type SendCommandBody, type SendErrorKind } from '../sendCommand'
import { commandParamLabel, commandStateLabel, commandTypeLabel } from '../labels'
import { useFormat } from '@/shared/composables/useFormat'

/**
 * Send-command dialog (TC-16): supported types per device, saved commands,
 * typed parameters, channel selection, idempotent dispatch (one
 * `Idempotency-Key` per dialog session, reused on retry), risky-command
 * confirmation and approval, safe-state errors and live result updates.
 *
 * Interface: v-model:open, props deviceId (empty string → device picker),
 * deviceName?, emits sent(command).
 */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ deviceId: string; deviceName?: string }>()
const emit = defineEmits<{ sent: [command: CommandRecord] }>()

const { t, te } = useI18n()
const fmt = useFormat()
const session = useSession()
const lookups = useLookups()
const tracking = useTracking()

/**
 * `limitCommands` accounts may still send saved commands linked to the device
 * (commands WIRING, upstream CommandResource parity); viewers/read-only never.
 */
const savedOnly = computed(() => !session.can('commands') && !!session.principal?.limitCommands && session.can('write'))
const canSend = computed(() => session.can('commands') || savedOnly.value)
const deviceSel = ref<string | null>(props.deviceId || null)
const types = ref<CommandType[]>([])
const typesLoading = ref(false)
const typesError = ref<unknown>(null)
const source = ref<'type' | 'saved'>('type')
const typeSel = ref<string | null>(null)
const savedSel = ref<string | null>(null)
const channel = ref<'auto' | 'tcp' | 'sms'>('auto')
const paramValues = ref<Record<string, string>>({})
const attrs = ref<Attributes>({})
const attrsValid = ref(true)
const customData = ref('')
const step = ref<'compose' | 'confirm' | 'result'>('compose')
const confirmText = ref('')
const sending = ref(false)
const error = shallowRef<unknown>(null)
const errorKind = ref<SendErrorKind | null>(null)
const result = ref<CommandRecord | null>(null)
const fieldError = ref<string | undefined>()
let keys = new IdempotencyKeys()

/** `GET /commands/saved?deviceId=`: saved commands linked to the device and supported by its protocol. */
const deviceSaved = ref<SavedCommand[] | null>(null)
const savedCommands = computed(() => deviceSaved.value ?? lookups.list<SavedCommand>('savedCommands'))
const savedObj = computed(() => savedCommands.value.find((s) => s.id === savedSel.value))
const effectiveType = computed(() => (source.value === 'saved' ? savedObj.value?.type : typeSel.value) ?? null)
const typeObj = computed(() => types.value.find((x) => x.type === effectiveType.value))
const risky = computed(() => !!typeObj.value?.risky)
const params = computed(() => (source.value === 'type' ? (typeObj.value?.parameters ?? []) : []))
function paramSpec(p: { key: string }): CommandParam {
  return p as CommandParam
}
const deviceLabel = computed(() => props.deviceName || lookups.name('devices', deviceSel.value) || deviceSel.value || '')

const typeOptions = computed(() => types.value.map((x) => ({ value: x.type, label: commandTypeLabel(x.type) })))
const savedOptions = computed(() =>
  savedCommands.value
    .filter((s) => !types.value.length || types.value.some((x) => x.type === s.type))
    .map((s) => ({ value: s.id, label: s.description || commandTypeLabel(s.type) })),
)
const channelOptions = computed(() => {
  const allowed = typeObj.value?.channels
  return (['auto', 'tcp', 'sms'] as const)
    .filter((c) => c === 'auto' || !allowed?.length || allowed.includes(c))
    .map((c) => ({ value: c, label: t(`commands.channels.${c}`) }))
})
const sourceOptions = computed(() => [
  { value: 'type', label: t('commands.sourceType') },
  { value: 'saved', label: t('commands.sourceSaved') },
])

const body = computed<SendCommandBody | null>(() => {
  if (!deviceSel.value || !effectiveType.value) return null
  let attributes: Attributes
  if (source.value === 'saved') attributes = { ...(savedObj.value?.attributes ?? {}) }
  else if (params.value.length) attributes = paramAttributes(params.value, paramValues.value)
  else if (effectiveType.value === 'custom') attributes = { data: customData.value }
  else attributes = { ...attrs.value }
  const b: SendCommandBody = { deviceId: deviceSel.value, type: effectiveType.value, attributes, channel: channel.value }
  if (source.value === 'saved' && savedSel.value) b.savedCommandId = savedSel.value
  if (source.value === 'saved' && savedObj.value?.textChannel && channel.value === 'auto') b.channel = 'sms'
  return b
})

async function loadTypes() {
  types.value = []
  typesError.value = null
  if (!deviceSel.value) return
  typesLoading.value = true
  try {
    const [ty, saved] = await Promise.all([
      api.get('/commands/types', { deviceId: deviceSel.value }),
      api.get<{ items?: SavedCommand[] } | SavedCommand[]>('/commands/saved', { deviceId: deviceSel.value }).catch(() => null),
    ])
    types.value = normalizeTypes(ty)
    deviceSaved.value = saved ? itemsOf(saved) : null
    if (typeSel.value && !types.value.some((x) => x.type === typeSel.value)) typeSel.value = null
  } catch (e) {
    typesError.value = e
  } finally {
    typesLoading.value = false
  }
}

function reset() {
  keys = new IdempotencyKeys()
  deviceSel.value = props.deviceId || null
  source.value = savedOnly.value ? 'saved' : 'type'
  deviceSaved.value = null
  typeSel.value = null
  savedSel.value = null
  channel.value = 'auto'
  paramValues.value = {}
  attrs.value = {}
  customData.value = ''
  step.value = 'compose'
  confirmText.value = ''
  error.value = null
  errorKind.value = null
  result.value = null
  fieldError.value = undefined
}

watch(open, (o) => {
  if (!o) return
  reset()
  void loadTypes()
  void lookups.ensure('savedCommands').catch(() => undefined)
})
watch(deviceSel, (n, o) => {
  if (open.value && n !== o) void loadTypes()
})
watch([effectiveType, source], () => {
  paramValues.value = {}
  if (step.value === 'confirm') step.value = 'compose'
})

const offCommand = tracking.onCommand((c) => {
  if (result.value && c.commandId === result.value.id) {
    result.value = { ...result.value, state: c.state, result: c.result ?? result.value.result }
  }
})
onBeforeUnmount(() => offCommand())

async function submit() {
  fieldError.value = undefined
  if (!canSend.value || sending.value) return
  if (!body.value) {
    fieldError.value = t('validation.required')
    return
  }
  if (!attrsValid.value) return
  if (risky.value && step.value === 'compose') {
    step.value = 'confirm'
    confirmText.value = ''
    return
  }
  if (risky.value && !confirmOk.value) return
  sending.value = true
  error.value = null
  errorKind.value = null
  try {
    const res = await api.post<CommandRecord>('/commands/send', body.value, { idempotencyKey: keys.keyFor(body.value) })
    const rec: CommandRecord = res && typeof res === 'object' ? res : { id: '', deviceId: body.value.deviceId, type: body.value.type, state: 'pending' }
    result.value = rec
    step.value = 'result'
    keys.reset()
    toast.success(t('commands.sentToast'))
    emit('sent', rec)
  } catch (e) {
    error.value = e
    errorKind.value = classifySendError(e)
  } finally {
    sending.value = false
  }
}

function sendAnother() {
  const dev = deviceSel.value
  reset()
  deviceSel.value = dev
}

const errorTitle = computed(() => {
  switch (errorKind.value) {
    case 'unsafe':
      return t('commands.unsafeTitle')
    case 'offline':
      return t('commands.offlineTitle')
    case 'forbidden':
      return t('states.forbidden')
    default:
      return t('states.error')
  }
})
const confirmOk = computed(() => confirmMatches(confirmText.value, t('commands.riskyWord')))
/** Localised safe-state reasons of the last error (codes from the server). */
const reasonTexts = computed(() =>
  unsafeReasonDetails(error.value).map((r) => describeUnsafeReason(r, { t: (k, n) => t(k, n), te: (k) => te(k), speed: (v) => fmt.speed(v), duration: (v) => fmt.duration(v) })),
)
/**
 * Saved commands exist but none is offered for this device: they are only
 * listed when linked to the device (or its group) and supported by its protocol.
 */
const savedHiddenByLinks = computed(
  () => !!deviceSel.value && !typesLoading.value && types.value.length > 0 && savedOptions.value.length === 0 && (savedOnly.value || lookups.list<SavedCommand>('savedCommands').length > 0),
)
const submitLabel = computed(() => (sending.value ? t('commands.sending') : risky.value && step.value === 'compose' ? t('commands.continue') : t('common.send')))
const isStatusValidation = computed(() => isApiError(error.value) && Object.keys(error.value.fieldErrors).length > 0)
</script>

<template>
  <Dialog v-model:open="open" :title="deviceLabel ? t('commands.sendTo', { name: deviceLabel }) : t('commands.send')" :description="t('commands.sendHint')" size="lg" persistent>
    <div v-if="!canSend" class="flex items-start gap-2 rounded-lg border border-border bg-surface-muted px-3 py-2 text-[13px]" role="note" data-testid="commands-no-permission">
      <ShieldAlert class="mt-0.5 size-4 shrink-0 text-muted" aria-hidden="true" />{{ t('commands.noPermission') }}
    </div>

    <div v-else-if="step === 'result' && result" class="space-y-3" data-testid="command-result" role="status" aria-live="polite">
      <p class="text-[13px] font-medium">{{ t('commands.resultTitle') }}</p>
      <div class="flex flex-wrap items-center gap-2 text-[13px]">
        <span>{{ commandTypeLabel(result.type) }}</span>
        <Badge :tone="stateTone(result.state)" data-testid="command-state">{{ commandStateLabel(result.state) }}</Badge>
      </div>
      <p v-if="isAwaitingApproval(result)" class="rounded-lg bg-warning-soft px-3 py-2 text-[13px] text-warning">{{ t('commands.awaitingApproval') }}</p>
      <p v-if="result.result" class="rounded-lg bg-surface-muted px-3 py-2 font-mono text-xs break-words">{{ result.result }}</p>
      <p v-if="result.error" class="text-[13px] text-danger">{{ result.error }}</p>
    </div>

    <form v-else id="send-command-form" class="space-y-4" novalidate @submit.prevent="submit">
      <div v-if="error" class="rounded-lg border border-danger/40 bg-danger-soft px-3 py-2 text-[13px] text-danger" role="alert" data-testid="command-error">
        <p class="font-semibold">{{ errorTitle }}</p>
        <p>{{ errorMessage(error) }}</p>
        <ul v-if="reasonTexts.length" class="mt-1 list-disc pl-5 text-xs" data-testid="unsafe-reasons">
          <li v-for="(r, i) in reasonTexts" :key="i">{{ r }}</li>
        </ul>
        <p v-if="errorKind === 'retryable'" class="mt-1 text-xs">{{ t('commands.retryHint') }}</p>
        <p v-if="errorRequestId(error)" class="mt-0.5 font-mono text-[11px] opacity-80">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
        <ul v-if="isStatusValidation && isApiError(error)" class="mt-1 list-disc pl-5 text-xs">
          <li v-for="(msg, f) in error.fieldErrors" :key="f">{{ f }}: {{ msg }}</li>
        </ul>
      </div>

      <template v-if="step === 'confirm'">
        <div class="flex items-start gap-2 rounded-lg border border-warning/40 bg-warning-soft px-3 py-2 text-[13px] text-warning" role="alert" data-testid="risky-warning">
          <TriangleAlert class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <div>
            <p class="font-semibold">{{ t('commands.risky') }}</p>
            <p>{{ t('commands.riskyWarning', { type: commandTypeLabel(effectiveType ?? '') }) }}</p>
          </div>
        </div>
        <TextField v-model="confirmText" :label="t('commands.riskyConfirm', { word: t('commands.riskyWord') })" autocomplete="off" data-testid="risky-confirm-input" />
      </template>

      <template v-else>
        <EntitySelect v-if="!deviceId" v-model="deviceSel" kind="devices" :label="t('commands.device')" required :placeholder="t('commands.selectDevice')" />
        <States :loading="typesLoading" :error="typesError" compact @retry="loadTypes">
          <template v-if="deviceSel">
            <p v-if="!types.length" class="text-[13px] text-muted">{{ t('commands.noTypes') }}</p>
            <div v-else class="grid gap-4 md:grid-cols-2">
              <p v-if="savedOnly" class="text-[13px] text-muted md:col-span-2" role="note" data-testid="commands-saved-only">{{ t('commands.savedOnly') }}</p>
              <div v-if="savedHiddenByLinks" class="flex items-start gap-2 rounded-lg border border-info-border bg-info-soft px-3 py-2 text-[13px] text-info md:col-span-2" role="note" data-testid="commands-saved-link-hint">
                <Link2 class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                <div>
                  <p class="font-medium">{{ t('commands.savedNoneLinked') }}</p>
                  <p>{{ t('commands.savedLinkHint') }}</p>
                </div>
              </div>
              <SelectField v-else-if="savedOptions.length" v-model="source" :label="t('commands.source')" :options="sourceOptions" />
              <SelectField v-if="source === 'type'" v-model="typeSel" :label="t('commands.type')" :options="typeOptions" required :placeholder="t('common.select')" :error="fieldError" name="commandType" />
              <SelectField v-else v-model="savedSel" :label="t('commands.savedCommand')" :options="savedOptions" required :placeholder="t('common.select')" :error="fieldError" />
              <SelectField v-model="channel" :label="t('commands.channel')" :options="channelOptions" />
              <Badge v-if="risky" tone="warning" class="self-end justify-self-start"><TriangleAlert class="size-3" aria-hidden="true" />{{ t('commands.risky') }}</Badge>
            </div>
            <fieldset v-if="source === 'type' && effectiveType" class="mt-4 min-w-0">
              <legend class="sr-only">{{ t('commands.parameters') }}</legend>
              <div v-if="params.length" class="grid gap-4 md:grid-cols-2">
                <template v-for="p in params" :key="p.key">
                  <SelectField
                    v-if="p.type === 'boolean'"
                    v-model="paramValues[p.key]"
                    :label="commandParamLabel(p.key)"
                    :required="p.required"
                    :options="[
                      { value: 'true', label: t('common.true') },
                      { value: 'false', label: t('common.false') },
                    ]"
                    :placeholder="p.required ? undefined : t('common.none')"
                  />
                  <TextField
                    v-else
                    v-model="paramValues[p.key]"
                    :label="commandParamLabel(p.key)"
                    :required="p.required"
                    :type="p.type === 'number' || p.type === 'integer' ? 'number' : 'text'"
                    :min="paramSpec(p).min"
                    :max="paramSpec(p).max"
                    :step="paramSpec(p).integer ? 1 : undefined"
                    :maxlength="paramSpec(p).maxLength || undefined"
                  />
                </template>
              </div>
              <TextareaField v-else-if="effectiveType === 'custom'" v-model="customData" :label="t('commands.customData')" :hint="t('commands.customDataHint')" mono :rows="3" />
              <AttributesEditor v-else v-model="attrs" :label="t('commands.parameters')" @valid="attrsValid = $event" />
            </fieldset>
          </template>
        </States>
      </template>
    </form>

    <template #footer>
      <template v-if="step === 'result'">
        <Button @click="sendAnother">{{ t('commands.sendAnother') }}</Button>
        <Button variant="primary" @click="open = false">{{ t('common.close') }}</Button>
      </template>
      <template v-else>
        <Button v-if="step === 'confirm'" @click="step = 'compose'">{{ t('common.back') }}</Button>
        <Button v-else @click="open = false">{{ t('common.cancel') }}</Button>
        <Button
          :variant="risky && step === 'confirm' ? 'danger' : 'primary'"
          :icon="Send"
          :loading="sending"
          :disabled="!canSend || !body || (step === 'confirm' && !confirmOk)"
          data-testid="command-submit"
          @click="submit"
        >
          {{ submitLabel }}
        </Button>
      </template>
    </template>
  </Dialog>
</template>
