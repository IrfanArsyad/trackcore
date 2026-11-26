<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Trash2 } from '@lucide/vue'
import type { Attributes } from '@/shared/api/types'
import Button from './Button.vue'

/**
 * Key/value editor for custom `attributes` maps with typed values
 * (string / number / boolean). Emits only when the set is valid.
 */
const model = defineModel<Attributes>({ default: () => ({}) })
defineProps<{ disabled?: boolean; label?: string }>()
const emit = defineEmits<{ valid: [ok: boolean] }>()
const { t } = useI18n()

type Kind = 'string' | 'number' | 'boolean'
interface Row {
  id: number
  key: string
  kind: Kind
  value: string
}
let seq = 0
const kindOf = (v: unknown): Kind => (typeof v === 'number' ? 'number' : typeof v === 'boolean' ? 'boolean' : 'string')

function fromModel(a: Attributes): Row[] {
  return Object.entries(a ?? {}).map(([key, v]) => ({
    id: ++seq,
    key,
    kind: kindOf(v),
    value: typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v ?? ''),
  }))
}

const rows = ref<Row[]>(fromModel(model.value))
let internal = false
watch(model, (v) => {
  if (internal) return
  rows.value = fromModel(v)
})

const errors = computed(() => {
  const seen = new Set<string>()
  const out: Record<number, string> = {}
  for (const r of rows.value) {
    const k = r.key.trim()
    if (!k) continue
    if (seen.has(k)) out[r.id] = t('attributesEditor.duplicate')
    seen.add(k)
    if (r.kind === 'number' && (r.value.trim() === '' || Number.isNaN(Number(r.value)))) out[r.id] = t('attributesEditor.invalidNumber')
  }
  return out
})

watch(
  rows,
  (rs) => {
    const ok = Object.keys(errors.value).length === 0
    emit('valid', ok)
    if (!ok) return
    const out: Attributes = {}
    for (const r of rs) {
      const k = r.key.trim()
      if (!k) continue
      out[k] = r.kind === 'number' ? Number(r.value) : r.kind === 'boolean' ? r.value === 'true' : r.value
    }
    internal = true
    model.value = out
    queueMicrotask(() => (internal = false))
  },
  { deep: true },
)

function add() {
  rows.value.push({ id: ++seq, key: '', kind: 'string', value: '' })
}
function removeRow(id: number) {
  rows.value = rows.value.filter((r) => r.id !== id)
}
</script>

<template>
  <fieldset class="min-w-0" :disabled="disabled">
    <legend class="tc-label">{{ label ?? t('attributesEditor.title') }}</legend>
    <p v-if="!rows.length" class="text-[13px] text-muted">{{ t('attributesEditor.empty') }}</p>
    <ul class="space-y-2" data-testid="attributes-editor">
      <li v-for="(r, i) in rows" :key="r.id" class="grid grid-cols-[1fr_7rem_1fr_auto] items-start gap-2 max-sm:grid-cols-[1fr_auto] max-sm:rounded-md max-sm:border max-sm:border-border max-sm:p-2">
        <input
          v-model="r.key"
          class="tc-input font-mono"
          :aria-label="`${t('common.key')} ${i + 1}`"
          :placeholder="t('attributesEditor.keyPlaceholder')"
          :aria-invalid="errors[r.id] ? 'true' : undefined"
        />
        <select v-model="r.kind" class="tc-input max-sm:order-3" :aria-label="`${t('common.type')} ${i + 1}`">
          <option value="string">{{ t('attributesEditor.typeString') }}</option>
          <option value="number">{{ t('attributesEditor.typeNumber') }}</option>
          <option value="boolean">{{ t('attributesEditor.typeBoolean') }}</option>
        </select>
        <select v-if="r.kind === 'boolean'" v-model="r.value" class="tc-input max-sm:order-4" :aria-label="`${t('common.value')} ${i + 1}`">
          <option value="true">{{ t('common.true') }}</option>
          <option value="false">{{ t('common.false') }}</option>
        </select>
        <input
          v-else
          v-model="r.value"
          class="tc-input max-sm:order-4"
          :inputmode="r.kind === 'number' ? 'decimal' : undefined"
          :aria-label="`${t('common.value')} ${i + 1}`"
          :placeholder="t('attributesEditor.valuePlaceholder')"
          :aria-invalid="errors[r.id] ? 'true' : undefined"
        />
        <button
          type="button"
          class="inline-flex size-9 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-danger max-sm:order-2"
          :aria-label="t('common.removeAttribute', { key: r.key || i + 1 })"
          @click="removeRow(r.id)"
        >
          <Trash2 class="size-4" aria-hidden="true" />
        </button>
        <p v-if="errors[r.id]" class="col-span-full text-xs text-danger" role="alert">{{ errors[r.id] }}</p>
      </li>
    </ul>
    <Button size="sm" variant="ghost" class="mt-2" :icon="Plus" @click="add">{{ t('common.addAttribute') }}</Button>
  </fieldset>
</template>
