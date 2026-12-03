<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import {
  CalendarCell,
  CalendarCellTrigger,
  CalendarGrid,
  CalendarGridBody,
  CalendarGridHead,
  CalendarGridRow,
  CalendarHeadCell,
  CalendarHeader,
  CalendarHeading,
  CalendarNext,
  CalendarPrev,
  CalendarRoot,
} from 'reka-ui'
import { getLocalTimeZone, now, parseDate, today, type DateValue } from '@internationalized/date'
import { usePreferences } from '@/shared/session/preferences'
import type { DateInputKind } from '@/shared/format/dateInput'
import Button from './Button.vue'

/**
 * Popover body of `DateTimeInput` in the shadcn/ui style: a month calendar
 * (reka-ui Calendar) and, for times, hour/minute columns. Works on the
 * native wire formats (`YYYY-MM-DD`, `HH:mm`, `YYYY-MM-DDTHH:mm`) as wall
 * time in the user's timezone preference ("today"/"now").
 */
const props = defineProps<{
  value: string
  type: DateInputKind
  locale: string
  min?: string
  max?: string
  required?: boolean
}>()
const emit = defineEmits<{ select: [value: string]; close: [] }>()
const { t } = useI18n()
const prefs = usePreferences()

const tz = computed(() => prefs.timeZone || getLocalTimeZone())
const hasDate = computed(() => props.type !== 'time')
const hasTime = computed(() => props.type !== 'date')

function safeDate(s: string | undefined): DateValue | undefined {
  if (!s || !/^\d{4}-\d{2}-\d{2}/.test(s)) return undefined
  try {
    return parseDate(s.slice(0, 10))
  } catch {
    return undefined
  }
}

const datePart = computed(() => (hasDate.value ? props.value.slice(0, 10) : ''))
const timePart = computed(() => {
  const s = props.type === 'time' ? props.value : props.value.slice(11, 16)
  return /^\d{2}:\d{2}$/.test(s) ? s : ''
})
const selected = computed(() => safeDate(datePart.value))
const hour = computed(() => (timePart.value ? Number(timePart.value.slice(0, 2)) : null))
const minute = computed(() => (timePart.value ? Number(timePart.value.slice(3, 5)) : null))

// month shown; follows the selected date
const placeholder = shallowRef<DateValue>(selected.value ?? today(tz.value))
watch(selected, (d) => {
  if (d) placeholder.value = d
})

/** First day of the week from the locale's CLDR week data (0 = Sunday). */
const weekStartsOn = computed(() => {
  try {
    const loc = new Intl.Locale(props.locale) as Intl.Locale & { getWeekInfo?: () => { firstDay: number }; weekInfo?: { firstDay: number } }
    const first = loc.getWeekInfo?.().firstDay ?? loc.weekInfo?.firstDay
    if (first) return (first % 7) as 0 | 1 | 2 | 3 | 4 | 5 | 6
  } catch {
    /* unsupported: fall through */
  }
  return 1
})

const pad = (n: number) => String(n).padStart(2, '0')
const hours = Array.from({ length: 24 }, (_, i) => i)
const minutes = Array.from({ length: 60 }, (_, i) => i)

function compose(date: string, time: string) {
  if (props.type === 'date') return date
  if (props.type === 'time') return time
  return `${date}T${time}`
}

function onDay(d: DateValue | undefined) {
  if (!d) return
  emit('select', compose(d.toString(), timePart.value || '00:00'))
  if (props.type === 'date') emit('close')
}

function setTime(h: number | null, m: number | null) {
  const time = `${pad(h ?? 0)}:${pad(m ?? 0)}`
  emit('select', compose(datePart.value || today(tz.value).toString(), time))
}

function setNow() {
  const n = now(tz.value)
  emit('select', compose(today(tz.value).toString(), `${pad(n.hour)}:${pad(n.minute)}`))
  if (props.type === 'date') emit('close')
}

// keep the selected hour/minute visible in their columns
const hourCol = ref<HTMLElement | null>(null)
const minuteCol = ref<HTMLElement | null>(null)
function reveal() {
  for (const col of [hourCol.value, minuteCol.value]) {
    const el = col?.querySelector<HTMLElement>('[data-selected]')
    if (el && col) col.scrollTop = el.offsetTop - col.clientHeight / 2 + el.clientHeight / 2
  }
}
onMounted(() => void nextTick(reveal))
watch(timePart, () => void nextTick(reveal))

const optionCls =
  'w-full rounded-md px-2.5 py-1 text-center text-sm tabular-nums transition-colors hover:bg-bg-hover focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus data-[selected]:bg-primary data-[selected]:text-on-primary data-[selected]:hover:bg-primary-hover'
</script>

<template>
  <div class="flex flex-col" data-testid="date-picker-panel">
    <div class="flex flex-col sm:flex-row">
      <CalendarRoot
        v-if="hasDate"
        v-slot="{ weekDays, grid }"
        v-model:placeholder="placeholder"
        :model-value="selected"
        :locale="locale"
        :week-starts-on="weekStartsOn"
        :min-value="safeDate(min)"
        :max-value="safeDate(max)"
        :prevent-deselect="true"
        weekday-format="short"
        fixed-weeks
        class="p-3"
        @update:model-value="onDay($event as DateValue | undefined)"
      >
        <CalendarHeader class="relative flex w-full items-center justify-between">
          <CalendarPrev
            class="inline-flex size-7 items-center justify-center rounded-md border border-border text-muted transition-colors hover:bg-bg-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus disabled:opacity-40"
            :aria-label="t('inputs.date.prevMonth')"
            data-testid="calendar-prev"
          >
            <ChevronLeft class="size-4" aria-hidden="true" />
          </CalendarPrev>
          <CalendarHeading class="text-sm font-medium capitalize" data-testid="calendar-heading" />
          <CalendarNext
            class="inline-flex size-7 items-center justify-center rounded-md border border-border text-muted transition-colors hover:bg-bg-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus disabled:opacity-40"
            :aria-label="t('inputs.date.nextMonth')"
            data-testid="calendar-next"
          >
            <ChevronRight class="size-4" aria-hidden="true" />
          </CalendarNext>
        </CalendarHeader>
        <CalendarGrid v-for="month in grid" :key="month.value.toString()" class="mt-3 w-full border-collapse select-none">
          <CalendarGridHead>
            <CalendarGridRow class="flex">
              <CalendarHeadCell v-for="day in weekDays" :key="day" class="w-9 text-[0.75rem] font-normal text-muted capitalize">
                {{ day }}
              </CalendarHeadCell>
            </CalendarGridRow>
          </CalendarGridHead>
          <CalendarGridBody>
            <CalendarGridRow v-for="(week, i) in month.rows" :key="`week-${i}`" class="mt-1 flex w-full">
              <CalendarCell v-for="d in week" :key="d.toString()" :date="d" class="relative p-0 text-center text-sm">
                <CalendarCellTrigger
                  :day="d"
                  :month="month.value"
                  class="inline-flex size-9 items-center justify-center rounded-md text-sm tabular-nums transition-colors hover:bg-bg-hover focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus data-[disabled]:pointer-events-none data-[disabled]:opacity-35 data-[outside-view]:text-muted data-[outside-view]:opacity-60 data-[selected]:bg-primary data-[selected]:font-medium data-[selected]:text-on-primary data-[selected]:opacity-100 data-[selected]:hover:bg-primary-hover data-[today]:ring-1 data-[today]:ring-primary-border data-[today]:ring-inset"
                />
              </CalendarCell>
            </CalendarGridRow>
          </CalendarGridBody>
        </CalendarGrid>
      </CalendarRoot>

      <div v-if="hasTime" class="flex border-border" :class="hasDate ? 'border-t sm:border-t-0 sm:border-l' : ''" data-testid="time-columns">
        <div class="flex w-16 flex-col">
          <p class="px-2 pt-3 pb-1 text-center text-[0.75rem] text-muted">{{ t('inputs.date.hourLabel') }}</p>
          <div ref="hourCol" class="tc-scroll relative max-h-56 overflow-y-auto px-1.5 pb-2 sm:max-h-[15.5rem]" role="listbox" :aria-label="t('inputs.date.hourLabel')">
            <button
              v-for="h in hours"
              :key="h"
              type="button"
              role="option"
              :class="optionCls"
              :data-selected="h === hour ? '' : undefined"
              :aria-selected="h === hour"
              :data-testid="`hour-${pad(h)}`"
              @click="setTime(h, minute)"
            >
              {{ pad(h) }}
            </button>
          </div>
        </div>
        <div class="flex w-16 flex-col border-l border-border">
          <p class="px-2 pt-3 pb-1 text-center text-[0.75rem] text-muted">{{ t('inputs.date.minuteLabel') }}</p>
          <div ref="minuteCol" class="tc-scroll relative max-h-56 overflow-y-auto px-1.5 pb-2 sm:max-h-[15.5rem]" role="listbox" :aria-label="t('inputs.date.minuteLabel')">
            <button
              v-for="m in minutes"
              :key="m"
              type="button"
              role="option"
              :class="optionCls"
              :data-selected="m === minute ? '' : undefined"
              :aria-selected="m === minute"
              :data-testid="`minute-${pad(m)}`"
              @click="setTime(hour, m)"
            >
              {{ pad(m) }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <footer class="flex items-center gap-2 border-t border-border px-3 py-2">
      <Button size="xs" variant="ghost" data-testid="picker-now" @click="setNow">
        {{ type === 'date' ? t('inputs.date.today') : t('inputs.date.now') }}
      </Button>
      <Button v-if="!required && value" size="xs" variant="ghost" data-testid="picker-clear" @click="emit('select', ''), emit('close')">
        {{ t('inputs.date.clear') }}
      </Button>
      <Button v-if="hasTime" size="xs" variant="primary" class="ml-auto" data-testid="picker-done" @click="emit('close')">
        {{ t('inputs.date.done') }}
      </Button>
    </footer>
  </div>
</template>
