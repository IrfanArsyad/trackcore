<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { FlaskConical, Wand2 } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { errorMessage, errorRequestId } from '@/shared/composables/errors'
import EntitySelect from '@/shared/ui/EntitySelect.vue'
import TextareaField from '@/shared/ui/TextareaField.vue'
import Button from '@/shared/ui/Button.vue'
import { displayValue, expressionErrors, normalizeConvertResult, normalizeTestResult, type ConvertOutcome, type TestOutcome } from '../expressionTools'

/**
 * In-form tools: test the expression against a device
 * (`POST /attributes/computed/test`) and convert JEXL to CEL
 * (`POST /attributes/computed/convert-jexl`).
 */
const props = defineProps<{ expression: string; type: string; attribute?: string; disabled?: boolean }>()
const emit = defineEmits<{ apply: [expression: string] }>()
const { t } = useI18n()

const deviceId = ref<string | null>(null)
const testing = ref(false)
const test = ref<TestOutcome | null>(null)
const testErr = ref<unknown>(null)
const hint = ref<string | null>(null)

const jexl = ref('')
const converting = ref(false)
const conv = ref<ConvertOutcome | null>(null)
const convErr = ref<unknown>(null)

async function runTest() {
  hint.value = null
  test.value = null
  testErr.value = null
  if (!deviceId.value || !props.expression?.trim()) {
    hint.value = t('attributes.testNeedsDevice')
    return
  }
  testing.value = true
  try {
    test.value = normalizeTestResult(await api.post('/attributes/computed/test', { deviceId: deviceId.value, expression: props.expression, type: props.type || 'number' }))
  } catch (e) {
    testErr.value = e
  } finally {
    testing.value = false
  }
}

async function runConvert() {
  conv.value = null
  convErr.value = null
  if (!jexl.value.trim()) return
  converting.value = true
  try {
    conv.value = normalizeConvertResult(await api.post('/attributes/computed/convert-jexl', { expression: jexl.value, attribute: props.attribute || undefined }))
  } catch (e) {
    convErr.value = e
  } finally {
    converting.value = false
  }
}
</script>

<template>
  <div class="space-y-4 rounded-lg border border-border bg-surface-muted p-3 md:col-span-2" data-testid="expression-tools">
    <h3 class="text-[13px] font-semibold">{{ t('attributes.tools') }}</h3>
    <div>
      <div class="flex flex-wrap items-end gap-2">
        <EntitySelect v-model="deviceId" class="min-w-48 flex-1" kind="devices" :label="t('attributes.testDevice')" :placeholder="t('common.select')" />
        <Button :icon="FlaskConical" :loading="testing" @click="runTest">{{ t('attributes.test') }}</Button>
      </div>
      <p class="mt-1 text-xs text-muted">{{ t('attributes.testHint') }}</p>
      <div aria-live="polite" class="mt-2 text-[13px]">
        <p v-if="hint" class="text-warning">{{ hint }}</p>
        <div v-else-if="test && test.ok" data-testid="attribute-test-result">
          <p>
            {{ t('attributes.testResult') }}: <code class="rounded bg-surface px-1 font-mono">{{ displayValue(test.value) || t('attributes.resultNull') }}</code>
          </p>
          <p v-if="test.outputType || test.costUsed !== undefined" class="mt-0.5 text-xs text-muted">
            {{ t('attributes.testMeta', { type: test.outputType ?? '–', cost: test.costUsed ?? '–', ms: test.durationMs ?? '–', position: test.positionId ?? '–' }) }}
          </p>
        </div>
        <p v-else-if="test" class="text-danger" role="alert">{{ test.error }}</p>
        <div v-else-if="testErr" class="text-danger" role="alert">
          <ul v-if="expressionErrors(testErr).length" class="list-disc pl-5 font-mono text-xs" data-testid="expression-errors">
            <li v-for="(m, i) in expressionErrors(testErr)" :key="i">{{ m }}</li>
          </ul>
          <p v-else>
            {{ errorMessage(testErr) }} <span v-if="errorRequestId(testErr)" class="font-mono text-[11px]">({{ errorRequestId(testErr) }})</span>
          </p>
        </div>
      </div>
    </div>
    <div class="border-t border-border pt-3">
      <TextareaField v-model="jexl" :label="t('attributes.jexlInput')" :hint="t('attributes.jexlHint')" mono :rows="2" :disabled="disabled" />
      <Button class="mt-2" size="sm" :icon="Wand2" :loading="converting" :disabled="disabled || !jexl.trim()" @click="runConvert">{{ t('attributes.convert') }}</Button>
      <div v-if="conv" class="mt-2 space-y-2 text-[13px]" aria-live="polite" data-testid="jexl-result">
        <p class="font-medium">{{ t('attributes.converted') }}</p>
        <p v-if="!conv.supported" class="text-xs text-danger" role="alert">{{ t('attributes.unsupported') }}</p>
        <pre v-if="conv.expression" class="overflow-x-auto rounded bg-surface p-2 font-mono text-xs whitespace-pre-wrap">{{ conv.expression }}</pre>
        <div>
          <p class="text-xs font-medium text-muted">{{ t('attributes.diagnostics') }}</p>
          <ul v-if="conv.diagnostics.length" class="list-disc pl-5 text-xs">
            <li v-for="(d, i) in conv.diagnostics" :key="i" :class="d.severity === 'error' ? 'text-danger' : d.severity === 'warning' ? 'text-warning' : 'text-muted'">
              <span class="font-semibold">{{ t(`attributes.severity.${d.severity}`) }}</span
              ><template v-if="d.position !== undefined"> ({{ t('attributes.position', { n: d.position }) }})</template>: {{ d.message }}
            </li>
          </ul>
          <p v-else class="text-xs text-muted">{{ t('attributes.noDiagnostics') }}</p>
        </div>
        <Button size="sm" variant="primary" :disabled="disabled || !conv.expression || !conv.supported" @click="emit('apply', conv.expression)">{{ t('attributes.apply') }}</Button>
      </div>
      <p v-else-if="convErr" class="mt-2 text-[13px] text-danger" role="alert">{{ errorMessage(convErr) }}</p>
    </div>
  </div>
</template>
