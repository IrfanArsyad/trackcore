<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, CircleCheck, CircleDashed, TriangleAlert } from '@lucide/vue'
import { toneOf, type Tone } from '../helpers'
import { humanize } from '../settingsSchema'

/** Status rendered as icon + text (never colour alone). */
const props = defineProps<{ status: string | null | undefined; tone?: Tone; label?: string }>()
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
      ok: { icon: CircleCheck, cls: 'text-success' },
      warn: { icon: TriangleAlert, cls: 'text-warning' },
      bad: { icon: CircleAlert, cls: 'text-danger' },
      neutral: { icon: CircleDashed, cls: 'text-muted' },
    })[tone.value],
)
</script>

<template>
  <span class="inline-flex items-center gap-1 text-[13px] font-medium" :class="view.cls" :data-tone="tone">
    <component :is="view.icon" class="size-3.5 shrink-0" aria-hidden="true" />
    <span>{{ label }}</span>
  </span>
</template>
