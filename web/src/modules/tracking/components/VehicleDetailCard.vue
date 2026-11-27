<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, Crosshair, History, Send, Share2, Star, X } from '@lucide/vue'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { toast } from '@/shared/composables/toast'
import { useSession } from '@/shared/session/session'
import MotionBadge from '@/shared/ui/MotionBadge.vue'
import ConnectionBadge from '@/shared/ui/ConnectionBadge.vue'
import SendCommandDialog from '@/modules/commands/components/SendCommandDialog.vue'
import CreateShareDialog from '@/modules/sharing/components/CreateShareDialog.vue'
import VehicleIcon from '@/modules/vehicles/VehicleIcon.vue'
import TripProgress from './TripProgress.vue'
import { useTracking } from '../store'
import { buildRow, sensorsOf, type Sensor } from '../fleet'
import { trackedAddress } from '../tracked'

/**
 * Selected vehicle card (TC-28-006, Fleety reference): identity, connection
 * vs motion, trip progress, live sensors, last update and quick actions.
 */
const props = defineProps<{
  deviceId: string
  following: boolean
  mobile?: boolean
}>()
const emit = defineEmits<{ close: []; follow: [on: boolean] }>()
const { t } = useI18n()
const fmt = useFormat()
const tracking = useTracking()
const session = useSession()
const now = useNow(10000)

const device = computed(() => tracking.device(props.deviceId))
const position = computed(() => tracking.position(props.deviceId))
const row = computed(() => (device.value ? buildRow(device.value, position.value, tracking.clock, tracking.driverNames) : null))
const sensors = computed(() => sensorsOf(position.value).filter((s) => s.key !== 'speed'))
const favorite = computed(() => tracking.favorites.has(props.deviceId))
// limitCommands accounts may still send saved commands (the dialog switches to saved-only mode).
const canCommand = computed(() => session.can('commands') || (!!session.principal?.limitCommands && session.can('write')))
const canShare = computed(() => session.can('write'))
const tile =
  'inline-flex h-14 min-w-0 flex-col items-center justify-center gap-1 rounded-lg border border-border bg-surface px-1 text-[11px] font-medium text-fg transition-colors hover:border-border-hover hover:bg-surface-muted disabled:cursor-not-allowed disabled:opacity-50 disabled:hover:bg-surface'
const commandOpen = ref(false)
const shareOpen = ref(false)

function sensorValue(s: Sensor): string {
  const v = s.value
  if (typeof v === 'boolean') return v ? t('common.on') : t('common.off')
  if (typeof v !== 'number') return String(v)
  switch (s.kind) {
    case 'percent':
      return `${fmt.number(v, 0)}%`
    case 'voltage':
      return `${fmt.number(v, 2)} V`
    case 'volume':
      return fmt.volume(v)
    case 'temperature':
      return `${fmt.number(v, 1)} °C`
    case 'distance':
      return fmt.distance(v)
    case 'duration':
      return fmt.duration(v)
    case 'speed':
      return fmt.speed(v)
    default:
      return fmt.number(v, 0)
  }
}

async function toggleFavorite() {
  try {
    await tracking.toggleFavorite(props.deviceId)
  } catch (e) {
    toast.fromError(e)
  }
}
</script>

<template>
  <article v-if="device && row" class="flex flex-col gap-3 p-3 md:p-4" :aria-label="`${t('tracking.selected')}: ${device.name}`" data-testid="vehicle-detail">
    <header class="flex items-start gap-3">
      <button
        v-if="mobile"
        type="button"
        class="-ml-1 inline-flex size-8 shrink-0 items-center justify-center rounded-md hover:bg-bg-hover"
        :aria-label="t('tracking.back')"
        data-testid="detail-back"
        @click="emit('close')"
      >
        <ArrowLeft class="size-4" aria-hidden="true" />
      </button>
      <VehicleIcon :category="device.category" :state="row.marker" :course="position?.course ?? device.course ?? 0" :size="36" />
      <div class="min-w-0 flex-1">
        <h2 class="truncate text-base font-semibold" data-testid="detail-name">
          {{ device.name }}
        </h2>
        <p class="truncate text-xs text-muted">
          <span class="sr-only">{{ t('tracking.uniqueId') }}: </span>{{ device.uniqueId }}<template v-if="device.model"> · {{ device.model }}</template>
          <template v-if="row.driver">
            · <span class="sr-only">{{ t('tracking.driver') }}: </span><span data-testid="detail-driver">{{ row.driver.name }}</span
            ><template v-if="row.driver.code"> ({{ row.driver.code }})</template></template
          >
        </p>
      </div>
      <button
        type="button"
        class="-mr-1 inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
        :class="favorite ? '!text-idle' : ''"
        :aria-pressed="favorite"
        :aria-label="favorite ? t('tracking.unfavorite') : t('tracking.favorite')"
        :title="favorite ? t('tracking.unfavorite') : t('tracking.favorite')"
        data-testid="action-favorite"
        @click="toggleFavorite"
      >
        <Star class="size-4" :fill="favorite ? 'currentColor' : 'none'" aria-hidden="true" />
      </button>
      <button
        v-if="!mobile"
        type="button"
        class="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
        :aria-label="t('tracking.closeDetails')"
        data-testid="detail-close"
        @click="emit('close')"
      >
        <X class="size-4" aria-hidden="true" />
      </button>
    </header>

    <dl class="grid grid-cols-2 gap-2 text-xs">
      <div class="rounded-lg bg-surface-muted p-2">
        <dt class="text-muted">{{ t('status.motion') }}</dt>
        <dd class="mt-0.5 flex flex-wrap items-center gap-1.5">
          <MotionBadge :motion="row.motion" :alarm="row.alarm" :stale="row.stale" size="md" />
          <span v-if="position && row.stale" class="basis-full text-muted tabular-nums" data-testid="detail-speed"
            >{{ t('tracking.lastKnownSpeed') }}: <span class="font-medium whitespace-nowrap">{{ fmt.speed(position.speed) }}</span></span
          >
          <span v-else-if="position" class="font-semibold tabular-nums" data-testid="detail-speed">{{ fmt.speed(position.speed) }}</span>
        </dd>
      </div>
      <div class="rounded-lg bg-surface-muted p-2">
        <dt class="text-muted">{{ t('status.connection') }}</dt>
        <dd class="mt-0.5"><ConnectionBadge :status="row.connection" /></dd>
      </div>
      <div class="col-span-2 rounded-lg bg-surface-muted p-2">
        <dt class="text-muted">{{ t('tracking.lastUpdate') }}</dt>
        <dd class="mt-0.5">
          <span class="font-medium">{{ row.lastUpdate ? fmt.relative(row.lastUpdate, now) : t('common.never') }}</span>
          <span v-if="row.lastUpdate" class="text-muted"> · {{ fmt.dateTime(row.lastUpdate) }}</span>
        </dd>
      </div>
    </dl>

    <!-- four equal action tiles (icon over label): always one row, whatever the label lengths -->
    <div class="grid grid-cols-4 gap-1.5" role="group" :aria-label="t('common.actions')">
      <button
        type="button"
        :class="[tile, following ? '!border-transparent bg-primary text-on-primary hover:!bg-primary-hover' : '']"
        :aria-pressed="following"
        :disabled="!position"
        data-testid="action-follow"
        @click="emit('follow', !following)"
      >
        <Crosshair class="size-4" aria-hidden="true" /><span class="max-w-full truncate">{{ following ? t('tracking.actions.following') : t('tracking.actions.follow') }}</span>
      </button>
      <RouterLink :to="{ name: 'history', query: { deviceId } }" :class="tile" data-testid="action-history">
        <History class="size-4" aria-hidden="true" /><span class="max-w-full truncate">{{ t('tracking.actions.history') }}</span>
      </RouterLink>
      <button type="button" :class="tile" :disabled="!canCommand" :title="canCommand ? undefined : t('tracking.actions.commandNotAllowed')" data-testid="action-command" @click="commandOpen = true">
        <Send class="size-4" aria-hidden="true" /><span class="max-w-full truncate">{{ t('tracking.actions.command') }}</span>
      </button>
      <button type="button" :class="tile" :disabled="!canShare" :title="canShare ? undefined : t('tracking.actions.shareNotAllowed')" data-testid="action-share" @click="shareOpen = true">
        <Share2 class="size-4" aria-hidden="true" /><span class="max-w-full truncate">{{ t('tracking.actions.share') }}</span>
      </button>
    </div>

    <TripProgress :device-id="deviceId" :motion="row.motion" :stale="row.stale" :position="position" :now="now" />

    <section :aria-label="t('tracking.sensorsTitle')">
      <h3 class="mb-1.5 text-xs font-semibold text-muted uppercase">
        {{ t('tracking.sensorsTitle') }}
      </h3>
      <p v-if="!sensors.length" class="text-xs text-muted">
        {{ position ? t('tracking.noSensors') : t('tracking.noPositionYet') }}
      </p>
      <dl v-else class="grid grid-cols-2 gap-x-3 gap-y-1.5 text-xs" data-testid="sensors">
        <div v-for="s in sensors" :key="s.key" class="flex justify-between gap-2 border-b border-border pb-1">
          <dt class="truncate text-muted">
            {{ t(`tracking.sensors.${s.key}`) }}
          </dt>
          <dd class="font-medium whitespace-nowrap tabular-nums">
            {{ sensorValue(s) }}
          </dd>
        </div>
      </dl>
    </section>

    <section v-if="position" class="text-xs">
      <p class="text-muted">{{ t('common.address') }}</p>
      <p class="font-medium">
        {{ trackedAddress(device, position) || t('tracking.noAddress') }}
      </p>
      <p class="mt-1 font-mono text-[11px] text-muted select-all">
        <span class="sr-only">{{ t('tracking.coordinates') }}: </span>{{ fmt.coords(position.latitude, position.longitude) }}
      </p>
    </section>

    <SendCommandDialog v-model:open="commandOpen" :device-id="deviceId" :device-name="device.name" />
    <CreateShareDialog v-model:open="shareOpen" :device-id="deviceId" :name="device.name" />
  </article>
</template>
