<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, CircleCheck, CircleDashed, TriangleAlert } from '@lucide/vue'
import { toneOf, type Tone } from '../helpers'
import { humanize } from '../settingsSchema'

/** Status rendered as icon + text (never colour alone). */
const props = defineProps<{ status: string | null | undefined; tone?: Tone; label?: string; plain?: boolean }>()
const { t, te } = useI18n()

const tone = computed(() => props.tone ?? toneOf(props.status))
const label = computed(() => {
  if (props.label) return props.label
  const s = String(props.status ?? 'unknown')
  const key = `admin.status.${s.toLowerCase().replace(/[_\s-](\w)/g, (_, c: string) => c.toUpperCase())}`
  return te(key) ? t(key) : humanize(s)
})
const view = computed(
  () =>
    ({
      ok: { icon: CircleCheck, cls: 'text-success', pill: 'border-success-border bg-success-soft' },
      warn: { icon: TriangleAlert, cls: 'text-warning', pill: 'border-warning-border bg-warning-soft' },
      bad: { icon: CircleAlert, cls: 'text-danger', pill: 'border-danger-border bg-danger-soft' },
      neutral: { icon: CircleDashed, cls: 'text-neutral-text', pill: 'border-neutral-border bg-neutral-soft' },
    })[tone.value],
)
</script>

<template>
  <span
    class="inline-flex items-center gap-1 font-medium whitespace-nowrap"
    :class="[view.cls, plain ? 'text-[13px]' : ['h-6 rounded-full border pr-2 pl-1.5 text-xs', view.pill]]"
    :data-tone="tone"
  >
    <component :is="view.icon" class="size-3.5 shrink-0" aria-hidden="true" />
    <span>{{ label }}</span>
  </span>
</template>
