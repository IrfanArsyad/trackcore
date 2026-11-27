<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { MapPin, Star, Truck, UserRound } from '@lucide/vue'
import { useFormat } from '@/shared/composables/useFormat'
import MotionBadge from '@/shared/ui/MotionBadge.vue'
import ConnectionBadge from '@/shared/ui/ConnectionBadge.vue'
import VehicleIcon from '@/modules/vehicles/VehicleIcon.vue'
import type { FleetRow } from '../fleet'

/**
 * One vehicle in the virtualized fleet list (role="option"; no focusable
 * children — the favourite star is a mouse shortcut, keyboard users press F
 * or use the detail card).
 */
const props = defineProps<{
  row: FleetRow
  domId: string
  selected: boolean
  active: boolean
  favorite: boolean
  now: number
  posinset: number
  setsize: number
}>()
const emit = defineEmits<{
  select: [id: string]
  toggleFavorite: [id: string]
}>()
const { t } = useI18n()
const fmt = useFormat()

const model = computed(() => props.row.device.model || props.row.device.category || '')
const updated = computed(() => (props.row.lastUpdate ? fmt.relative(props.row.lastUpdate, props.now) : t('common.never')))
</script>

<template>
  <div
    :id="domId"
    role="option"
    :aria-selected="selected"
    :aria-posinset="posinset"
    :aria-setsize="setsize"
    class="group relative flex h-[80px] cursor-pointer gap-3 border-b border-border px-3 py-2.5 select-none"
    :class="[selected ? 'bg-primary-soft' : 'hover:bg-bg-hover', active ? 'outline-2 -outline-offset-2 outline-focus' : '']"
    data-testid="vehicle-row"
    :data-device-id="row.id"
    @click="emit('select', row.id)"
  >
    <VehicleIcon :category="row.device.category" :state="row.marker" :course="row.position?.course ?? row.device.course ?? 0" :size="32" />
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2">
        <span class="truncate text-[13px] font-semibold" data-testid="vehicle-name">{{ row.device.name }}</span>
        <MotionBadge :motion="row.motion" :alarm="row.alarm" :stale="row.stale" />
        <!-- a stale fix's speed is history, not a live value: shown on the detail card as "last known speed" -->
        <span v-if="row.position && !row.stale" class="border-l border-border pl-2 text-xs font-medium whitespace-nowrap tabular-nums" data-testid="vehicle-speed">{{
          fmt.speed(row.position.speed)
        }}</span>
        <span class="ml-auto shrink-0 text-[11px] whitespace-nowrap text-muted">{{ updated }}</span>
      </div>
      <div class="mt-1 flex min-w-0 items-center gap-3 text-xs text-muted">
        <span v-if="model" class="inline-flex min-w-0 items-center gap-1"
          ><Truck class="size-3.5 shrink-0" aria-hidden="true" /><span class="truncate">{{ model }}</span></span
        >
        <span v-if="row.driver" class="inline-flex min-w-0 items-center gap-1" data-testid="vehicle-driver"
          ><UserRound class="size-3.5 shrink-0" aria-hidden="true" /><span class="sr-only">{{ t('tracking.driver') }}: </span><span class="truncate">{{ row.driver.name }}</span
          ><span v-if="row.driver.code" class="shrink-[2] truncate text-subtle"
            ><span class="sr-only">, {{ t('tracking.driverCode') }}</span> {{ row.driver.code }}</span
          ></span
        >
        <ConnectionBadge class="ml-auto shrink-0" :status="row.connection" :icon-only="row.connection === 'online'" />
      </div>
      <div class="mt-1 flex min-w-0 items-center gap-1 text-xs text-muted">
        <MapPin class="size-3.5 shrink-0" aria-hidden="true" />
        <span v-if="row.position?.address" class="truncate">{{ row.position.address }}</span>
        <span v-else-if="row.position" class="truncate text-subtle tabular-nums"
          ><span class="sr-only">{{ t('tracking.coordinates') }}: </span>{{ fmt.coords(row.position.latitude, row.position.longitude) }}</span
        >
        <span v-else class="truncate">{{ t('tracking.noPositionYet') }}</span>
      </div>
    </div>
    <span
      class="absolute right-2 bottom-2 inline-flex size-6 items-center justify-center rounded text-subtle hover:bg-bg-active hover:text-fg"
      :class="favorite ? '!text-idle' : 'opacity-0 group-hover:opacity-100'"
      aria-hidden="true"
      :title="favorite ? t('tracking.unfavorite') : t('tracking.favorite')"
      data-testid="row-favorite"
      @click.stop="emit('toggleFavorite', row.id)"
    >
      <Star class="size-3.5" :fill="favorite ? 'currentColor' : 'none'" />
    </span>
    <span v-if="favorite" class="sr-only">, {{ t('tracking.favoriteMarked') }}</span>
  </div>
</template>
