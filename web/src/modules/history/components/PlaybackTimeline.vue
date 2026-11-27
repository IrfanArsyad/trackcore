<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Pause, Play, SkipBack, SkipForward } from '@lucide/vue'
import { useFormat } from '@/shared/composables/useFormat'
import { uid } from '@/shared/composables/dom'
import { BASE_SPEED, RATES, type Rate } from '../playback'

/**
 * Playback timeline (TC-28-008/013): play/pause, step, seek slider and rate.
 * Keyboard (focus anywhere in the group): Space play/pause, ←/→ step,
 * Home/End jump; the slider itself also supports native arrow keys.
 */
const props = defineProps<{
  start: number
  end: number
  time: number
  playing: boolean
  disabled?: boolean
}>()
const rate = defineModel<Rate>('rate', { required: true })
const emit = defineEmits<{
  toggle: []
  seek: [t: number]
  step: [dir: 1 | -1]
}>()
const { t } = useI18n()
const fmt = useFormat()
const id = uid('timeline')

const total = computed(() => Math.max(0, Math.round((props.end - props.start) / 1000)))
const pos = computed(() => Math.max(0, Math.round((props.time - props.start) / 1000)))
const pct = computed(() => (total.value ? (pos.value / total.value) * 100 : 0))
const label = computed(() => (props.disabled ? '–' : fmt.dateTime(props.time)))

function onKey(e: KeyboardEvent) {
  if (props.disabled) return
  const target = e.target as HTMLElement
  const isRange = target instanceof HTMLInputElement && target.type === 'range'
  const isSelect = target.tagName === 'SELECT'
  if (e.key === ' ' && !isSelect && target.tagName !== 'BUTTON') {
    e.preventDefault()
    emit('toggle')
  } else if (!isRange && !isSelect && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) {
    e.preventDefault()
    emit('step', e.key === 'ArrowRight' ? 1 : -1)
  } else if (!isRange && !isSelect && (e.key === 'Home' || e.key === 'End')) {
    e.preventDefault()
    emit('seek', e.key === 'Home' ? props.start : props.end)
  }
}
</script>

<template>
  <div
    class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border bg-surface px-3 py-2"
    role="group"
    :aria-label="t('history.controls')"
    :aria-describedby="`${id}-help`"
    data-testid="playback"
    @keydown="onKey"
  >
    <p :id="`${id}-help`" class="sr-only">{{ t('history.shortcuts') }}</p>
    <div class="flex items-center gap-1">
      <button
        type="button"
        class="inline-flex size-8 items-center justify-center rounded-md hover:bg-bg-hover disabled:opacity-50"
        :aria-label="t('history.stepBack')"
        :title="t('history.stepBack')"
        :disabled="disabled"
        data-testid="step-back"
        @click="emit('step', -1)"
      >
        <SkipBack class="size-4" aria-hidden="true" />
      </button>
      <button
        type="button"
        class="inline-flex size-8 items-center justify-center rounded-full bg-primary text-on-primary hover:bg-primary-hover disabled:opacity-50"
        :aria-label="playing ? t('history.pause') : t('history.play')"
        :title="playing ? t('history.pause') : t('history.play')"
        :disabled="disabled"
        data-testid="play-toggle"
        :data-playing="playing"
        @click="emit('toggle')"
      >
        <Pause v-if="playing" class="size-4" aria-hidden="true" />
        <Play v-else class="size-4" aria-hidden="true" />
      </button>
      <button
        type="button"
        class="inline-flex size-8 items-center justify-center rounded-md hover:bg-bg-hover disabled:opacity-50"
        :aria-label="t('history.stepForward')"
        :title="t('history.stepForward')"
        :disabled="disabled"
        data-testid="step-forward"
        @click="emit('step', 1)"
      >
        <SkipForward class="size-4" aria-hidden="true" />
      </button>
    </div>
    <div class="order-last flex min-w-0 basis-full items-center gap-2 sm:order-none sm:basis-0 sm:flex-1">
      <label :for="`${id}-seek`" class="sr-only">{{ t('history.seek') }}</label>
      <input
        :id="`${id}-seek`"
        type="range"
        class="tc-range w-full"
        :style="{ '--tc-range-pct': `${pct}%` }"
        min="0"
        :max="total"
        step="1"
        :value="pos"
        :disabled="disabled"
        :aria-valuetext="label"
        data-testid="seek"
        @input="emit('seek', start + Number(($event.target as HTMLInputElement).value) * 1000)"
      />
    </div>
    <output class="min-w-36 text-xs font-medium tabular-nums" :aria-label="t('history.currentTime')" data-testid="playback-time" aria-live="off">{{ label }}</output>
    <div>
      <label :for="`${id}-rate`" class="sr-only">{{ t('history.rate') }}</label>
      <select :id="`${id}-rate`" v-model.number="rate" class="tc-input !min-h-8 !w-auto !py-1 text-xs" :disabled="disabled" data-testid="rate">
        <option v-for="r in RATES" :key="r" :value="r">{{ r }}×</option>
      </select>
      <span class="sr-only">{{ t('history.rateOption', { rate, minutes: (rate * BASE_SPEED) / 60 }) }}</span>
    </div>
  </div>
</template>
