<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  BatteryMedium,
  CarFront,
  CircleCheck,
  CircleX,
  Compass,
  ExternalLink,
  Gauge,
  History,
  KeyRound,
  LoaderCircle,
  MapPin,
  Mountain,
  PlugZap,
  Radio,
  RefreshCw,
  Satellite,
  ShieldAlert,
  Signal,
  TriangleAlert,
  Zap,
} from '@lucide/vue'
import { api, itemsOf } from '@/shared/api/client'
import type { Device, Position } from '@/shared/api/types'
import { useFormat } from '@/shared/composables/useFormat'
import { useSession } from '@/shared/session/session'
import { useLookups } from '@/shared/session/lookups'
import { alarmOf, connectionOf, motionOf } from '@/shared/status/status'
import { compass } from '@/shared/format/units'
import ConnectionBadge from '@/shared/ui/ConnectionBadge.vue'
import MotionBadge from '@/shared/ui/MotionBadge.vue'
import Badge from '@/shared/ui/Badge.vue'
import { checkImei, imeiParts } from '../imei'
import { cellInfo, num } from '../deviceInsight'

/**
 * Live details for the identifier typed in the device form: IMEI structure;
 * for a registered device (visible to the user) its status, latest position
 * and telemetry (power, battery, ACC, GPS, GSM signal, odometer), refreshed
 * every 30 s; for server administrators, the connection attempts the gateway
 * recorded for an unregistered identifier (`GET /admin/unknown-devices?uniqueId=`).
 */
interface UnknownDevice {
  uniqueId: string
  protocol: string
  remote: string
  firstSeen: string
  lastSeen: string
  count: number
  quarantined: boolean
}

const REFRESH_MS = 30_000

const props = defineProps<{ uniqueId: unknown; currentId?: string | null }>()
const { t, te } = useI18n()
const fmt = useFormat()
const session = useSession()
const lookups = useLookups()

const value = computed(() => (typeof props.uniqueId === 'string' ? props.uniqueId.trim() : ''))
const parts = computed(() => imeiParts(value.value))
const check = computed(() => checkImei(value.value))
const isAdmin = computed(() => session.can('serverAdmin'))

const loading = ref(false)
const refreshing = ref(false)
const checked = ref('')
const registered = ref<Device | null>(null)
const position = ref<Position | null>(null)
const seen = ref<UnknownDevice[]>([])
let seq = 0
let timer: ReturnType<typeof setTimeout> | undefined
let refreshTimer: ReturnType<typeof setInterval> | undefined

async function latestPosition(deviceId: string): Promise<Position | null> {
  try {
    const list = itemsOf(await api.get<{ items: Position[] } | Position[]>('/positions', { deviceId }))
    return list.find((p) => p.deviceId === deviceId) ?? list[0] ?? null
  } catch {
    return null
  }
}

async function lookup(v: string) {
  const my = ++seq
  loading.value = true
  const [dev, unk] = await Promise.allSettled([
    api.get<{ items: Device[] } | Device[]>('/devices', { uniqueId: v, limit: 1 }),
    isAdmin.value ? api.get<{ items: UnknownDevice[] } | UnknownDevice[]>('/admin/unknown-devices', { uniqueId: v, limit: 10 }) : Promise.resolve([]),
  ])
  if (my !== seq) return // a newer lookup superseded this one
  const d = dev.status === 'fulfilled' ? (itemsOf(dev.value).find((x) => x.uniqueId === v) ?? null) : null
  const pos = d ? await latestPosition(d.id) : null
  if (my !== seq) return
  registered.value = d
  position.value = pos
  seen.value = unk.status === 'fulfilled' ? itemsOf(unk.value).filter((u) => u.uniqueId === v) : []
  checked.value = v
  loading.value = false
}

/** Re-reads the registered device and its latest position (manual or every 30 s). */
async function refresh() {
  const d = registered.value
  if (!d || refreshing.value) return
  const my = seq
  refreshing.value = true
  try {
    const [dev, pos] = await Promise.all([api.get<Device>(`/devices/${d.id}`).catch(() => d), latestPosition(d.id)])
    if (my !== seq) return
    registered.value = dev
    if (pos) position.value = pos
  } finally {
    refreshing.value = false
  }
}

watch(
  value,
  (v) => {
    clearTimeout(timer)
    seq++
    registered.value = null
    position.value = null
    seen.value = []
    checked.value = ''
    loading.value = false
    if (!v || /\s/.test(v) || v.length > 128) return
    loading.value = true
    timer = setTimeout(() => void lookup(v), 400)
  },
  { immediate: true },
)
watch(registered, (d) => {
  clearInterval(refreshTimer)
  if (d) refreshTimer = setInterval(() => void refresh(), REFRESH_MS)
})
onBeforeUnmount(() => {
  clearTimeout(timer)
  clearInterval(refreshTimer)
})

const self = computed(() => !!registered.value && registered.value.id === props.currentId)
const done = computed(() => !loading.value && checked.value === value.value)

// ---- telemetry of the latest position
const attrs = computed(() => position.value?.attributes ?? {})
const motion = computed(() => motionOf(position.value))
const alarm = computed(() => alarmOf(position.value))
const cell = computed(() => cellInfo(position.value?.network))
const power = computed(() => num(attrs.value.power))
const battery = computed(() => num(attrs.value.battery))
const batteryLevel = computed(() => num(attrs.value.batteryLevel))
const ignition = computed(() => (typeof attrs.value.ignition === 'boolean' ? attrs.value.ignition : null))
const door = computed(() => (typeof attrs.value.door === 'boolean' ? attrs.value.door : null))
const satellites = computed(() => num(attrs.value.sat))
const hdop = computed(() => num(attrs.value.hdop))
const odometer = computed(() => num(attrs.value.odometer) ?? num(position.value?.totalDistance))
const hours = computed(() => num(attrs.value.hours))
const coords = computed(() => (position.value && !position.value.outdated ? { lat: position.value.latitude, lon: position.value.longitude } : null))
const mapsUrl = computed(() => (coords.value ? `https://www.google.com/maps?q=${coords.value.lat},${coords.value.lon}` : ''))

function alarmLabel(a: string) {
  return te(`alarms.${a}`) ? t(`alarms.${a}`) : a
}
function volts(v: number) {
  return `${fmt.number(v, 2)} V`
}
function groupName(id?: string | null) {
  return id ? lookups.name('groups', id) : ''
}
</script>

<template>
  <section
    v-if="value"
    class="mt-2 rounded-lg border border-border bg-surface-muted px-3 py-2.5 text-[12.5px]"
    :aria-busy="loading ? 'true' : 'false'"
    data-testid="imei-details"
  >
    <header class="flex items-center gap-2">
      <Radio class="size-3.5 text-muted" aria-hidden="true" />
      <span class="font-medium">{{ t('devices.imeiDetails') }}</span>
      <LoaderCircle v-if="loading" class="ml-auto size-3.5 animate-spin text-muted" :aria-label="t('devices.imeiChecking')" />
    </header>

    <dl v-if="parts" class="mt-2 grid grid-cols-3 gap-2" data-testid="imei-parts">
      <div class="rounded-md border border-border bg-surface px-2 py-1.5" :title="t('devices.imeiTacHint')">
        <dt class="text-[11px] text-muted">{{ t('devices.imeiTac') }}</dt>
        <dd class="font-mono">{{ parts.tac }}</dd>
      </div>
      <div class="rounded-md border border-border bg-surface px-2 py-1.5">
        <dt class="text-[11px] text-muted">{{ t('devices.imeiSerial') }}</dt>
        <dd class="font-mono">{{ parts.serial }}</dd>
      </div>
      <div class="rounded-md border border-border bg-surface px-2 py-1.5">
        <dt class="text-[11px] text-muted">{{ t('devices.imeiCheckDigit') }}</dt>
        <dd class="flex items-center gap-1 font-mono">
          {{ parts.check }}
          <CircleCheck v-if="check?.kind === 'valid'" class="size-3.5 text-success" :aria-label="t('devices.imeiValid')" />
          <CircleX v-else class="size-3.5 text-warning" :aria-label="t('devices.imeiCheckDigitWrong')" />
        </dd>
      </div>
    </dl>

    <template v-if="done">
      <!-- registered with this identifier -->
      <div
        v-if="registered"
        class="mt-2 rounded-md border px-2.5 py-2"
        :class="self ? 'border-border bg-surface' : 'border-warning-border bg-warning-soft'"
        data-testid="imei-registered"
      >
        <div class="flex flex-wrap items-center gap-2">
          <ShieldAlert v-if="!self" class="size-3.5 shrink-0 text-warning" aria-hidden="true" />
          <span class="font-medium" :class="self ? '' : 'text-warning'">
            {{ self ? t('devices.imeiThisDevice') : t('devices.imeiAlreadyRegistered', { name: registered.name }) }}
          </span>
          <ConnectionBadge :status="connectionOf(registered)" variant="pill" />
          <MotionBadge v-if="position" :motion="motion" :alarm="alarm" variant="pill" size="sm" />
          <button
            type="button"
            class="ml-auto inline-flex size-6 items-center justify-center rounded text-muted hover:bg-bg-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-focus"
            :aria-label="t('devices.imeiRefresh')"
            :title="t('devices.imeiRefresh')"
            data-testid="imei-refresh"
            @click="refresh"
          >
            <RefreshCw class="size-3.5" :class="refreshing ? 'animate-spin' : ''" aria-hidden="true" />
          </button>
        </div>

        <p v-if="alarm" class="mt-1.5 flex items-center gap-1.5 rounded border border-danger-border bg-danger-soft px-2 py-1 text-danger" data-testid="imei-alarm">
          <TriangleAlert class="size-3.5 shrink-0" aria-hidden="true" />
          {{ t('devices.imeiAlarm', { alarm: alarmLabel(alarm) }) }}
        </p>

        <!-- latest data tiles -->
        <div v-if="position" class="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-3" data-testid="imei-telemetry">
          <div class="col-span-2 rounded-md border border-border bg-surface-muted px-2 py-1.5 sm:col-span-3">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><MapPin class="size-3" aria-hidden="true" />{{ t('devices.imeiLastPosition') }}</p>
            <p v-if="coords" class="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-1">
              <span class="font-mono" data-testid="imei-coords">{{ fmt.number(coords.lat, 5) }}, {{ fmt.number(coords.lon, 5) }}</span>
              <a :href="mapsUrl" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-primary-text hover:underline">
                {{ t('devices.imeiOpenMaps') }}<ExternalLink class="size-3" aria-hidden="true" />
              </a>
              <RouterLink :to="{ name: 'fleet', query: { device: registered.id } }" class="inline-flex items-center gap-1 text-primary-text hover:underline">
                <MapPin class="size-3" aria-hidden="true" />{{ t('devices.showOnMap') }}
              </RouterLink>
              <RouterLink :to="{ name: 'history', query: { deviceId: registered.id } }" class="inline-flex items-center gap-1 text-primary-text hover:underline">
                <History class="size-3" aria-hidden="true" />{{ t('devices.showHistory') }}
              </RouterLink>
            </p>
            <p v-else class="mt-0.5 text-muted">{{ t('devices.imeiNoFix') }}</p>
            <p v-if="position.address" class="mt-0.5 text-[12px]">{{ position.address }}</p>
            <p class="mt-0.5 text-[11px] text-muted">
              {{ t('devices.imeiLastData') }}: {{ fmt.dateTime(position.fixTime) }} ({{ fmt.relative(position.fixTime) }})
            </p>
          </div>

          <div v-if="power !== null" class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Zap class="size-3" aria-hidden="true" />{{ t('devices.imeiPower') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums" data-testid="imei-power">{{ volts(power) }}</p>
          </div>
          <div v-if="battery !== null || batteryLevel !== null" class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><BatteryMedium class="size-3" aria-hidden="true" />{{ t('devices.imeiBattery') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums" data-testid="imei-battery">
              <template v-if="battery !== null">{{ volts(battery) }}</template>
              <span v-if="batteryLevel !== null" :class="battery !== null ? 'ml-1 text-[12px] font-normal text-muted' : ''">{{ fmt.number(batteryLevel, 0) }}%</span>
            </p>
          </div>
          <div v-if="ignition !== null" class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><KeyRound class="size-3" aria-hidden="true" />{{ t('devices.imeiIgnition') }}</p>
            <p class="mt-0.5" data-testid="imei-ignition">
              <Badge :tone="ignition ? 'success' : 'neutral'" size="sm">{{ ignition ? 'ON' : 'OFF' }}</Badge>
            </p>
          </div>
          <div class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Gauge class="size-3" aria-hidden="true" />{{ t('devices.imeiSpeed') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums">{{ fmt.speed(position.speed) }}</p>
          </div>
          <div class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Compass class="size-3" aria-hidden="true" />{{ t('devices.imeiCourse') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums">{{ Math.round(position.course) }}° {{ compass(position.course) }}</p>
          </div>
          <div class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Satellite class="size-3" aria-hidden="true" />GPS</p>
            <p class="mt-0.5 flex items-center gap-1.5" data-testid="imei-gps">
              <Badge :tone="position.valid ? 'success' : 'warning'" size="sm">{{ position.valid ? t('devices.imeiFixValid') : t('devices.imeiFixInvalid') }}</Badge>
              <span v-if="satellites !== null" class="tabular-nums">{{ t('devices.imeiSatellites', { n: satellites }) }}</span>
            </p>
            <p v-if="hdop !== null" class="text-[11px] text-muted tabular-nums">HDOP {{ fmt.number(hdop, 1) }}</p>
          </div>
          <div v-if="cell" class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Signal class="size-3" aria-hidden="true" />{{ t('devices.imeiSignal') }}</p>
            <p class="mt-0.5 flex items-center gap-1.5" data-testid="imei-signal">
              <span v-if="cell.signal" class="inline-flex items-end gap-0.5" :aria-label="t('devices.imeiBars', { n: cell.signal.bars })">
                <span v-for="b in 4" :key="b" class="w-1 rounded-sm" :class="[b <= cell.signal.bars ? 'bg-success' : 'bg-border-strong']" :style="{ height: `${4 + b * 3}px` }" />
              </span>
              <span class="truncate">{{ cell.operator ?? `${cell.mcc}-${cell.mnc}` }}</span>
            </p>
            <p class="text-[11px] text-muted tabular-nums">
              <template v-if="cell.signal">{{ cell.signal.csq !== null ? `CSQ ${cell.signal.csq}/31 · ` : '' }}≈ {{ cell.signal.dbm }} dBm</template>
            </p>
          </div>
          <div v-if="odometer !== null" class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><CarFront class="size-3" aria-hidden="true" />{{ t('devices.imeiOdometer') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums">{{ fmt.odometer(odometer) }}</p>
            <p v-if="hours !== null" class="text-[11px] text-muted">{{ t('devices.imeiEngineHours') }} {{ fmt.duration(Math.round(hours / 1000)) }}</p>
          </div>
          <div class="rounded-md border border-border bg-surface-muted px-2 py-1.5">
            <p class="flex items-center gap-1.5 text-[11px] text-muted"><Mountain class="size-3" aria-hidden="true" />{{ t('devices.imeiAltitude') }}</p>
            <p class="mt-0.5 text-sm font-medium tabular-nums">{{ fmt.number(position.altitude, 0) }} m</p>
          </div>
        </div>
        <p v-else class="mt-2 text-muted" data-testid="imei-no-position">{{ t('devices.imeiNoPosition') }}</p>

        <!-- device record -->
        <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-0.5 border-t border-border pt-2 text-[12px] sm:grid-cols-[auto_1fr_auto_1fr]">
          <dt class="text-muted">{{ t('devices.protocol') }}</dt>
          <dd class="font-mono">{{ registered.protocol || t('devices.protocolUnknown') }}</dd>
          <dt class="text-muted">{{ t('devices.lastUpdate') }}</dt>
          <dd>{{ registered.lastUpdate ? `${fmt.dateTime(registered.lastUpdate)} (${fmt.relative(registered.lastUpdate)})` : '—' }}</dd>
          <template v-if="registered.model">
            <dt class="text-muted">{{ t('devices.model') }}</dt>
            <dd>{{ registered.model }}</dd>
          </template>
          <template v-if="registered.phone">
            <dt class="text-muted">{{ t('devices.phone') }}</dt>
            <dd>{{ registered.phone }}</dd>
          </template>
          <template v-if="registered.groupId">
            <dt class="text-muted">{{ t('devices.group') }}</dt>
            <dd>{{ groupName(registered.groupId) }}</dd>
          </template>
          <template v-if="cell">
            <dt class="text-muted">{{ t('devices.imeiCell') }}</dt>
            <dd class="font-mono text-[11.5px]">{{ cell.mcc }}-{{ cell.mnc }} · LAC {{ cell.lac }} · CID {{ cell.cid }}</dd>
          </template>
          <template v-if="door !== null">
            <dt class="text-muted">{{ t('devices.imeiDoor') }}</dt>
            <dd>{{ door ? t('devices.imeiDoorOpen') : t('devices.imeiDoorClosed') }}</dd>
          </template>
          <template v-if="registered.createdAt">
            <dt class="text-muted">{{ t('devices.imeiRegisteredAt') }}</dt>
            <dd>{{ fmt.date(registered.createdAt) }}</dd>
          </template>
          <template v-if="registered.expirationTime">
            <dt class="text-muted">{{ t('devices.expirationTime') }}</dt>
            <dd>{{ fmt.date(registered.expirationTime) }}</dd>
          </template>
        </dl>
      </div>

      <!-- unregistered identifier seen by the gateway (server administrators) -->
      <div v-for="u in registered ? [] : seen" :key="u.protocol" class="mt-2 rounded-md border border-info-border bg-info-soft px-2.5 py-2" data-testid="imei-seen">
        <p class="flex items-start gap-2 text-info">
          <PlugZap class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          <span class="flex-1">{{ t('devices.imeiSeen') }}</span>
          <Badge v-if="u.quarantined" tone="warning" size="sm">{{ t('devices.imeiQuarantined') }}</Badge>
        </p>
        <dl class="mt-1.5 grid grid-cols-2 gap-x-4 gap-y-0.5 text-[12px]">
          <dt class="text-muted">{{ t('devices.protocol') }}</dt>
          <dd class="font-mono">{{ u.protocol }}</dd>
          <dt class="text-muted">{{ t('devices.imeiRemote') }}</dt>
          <dd class="font-mono">{{ u.remote || '—' }}</dd>
          <dt class="text-muted">{{ t('devices.imeiFirstSeen') }}</dt>
          <dd>{{ fmt.dateTime(u.firstSeen) }}</dd>
          <dt class="text-muted">{{ t('devices.imeiLastSeen') }}</dt>
          <dd>{{ fmt.dateTime(u.lastSeen) }} ({{ fmt.relative(u.lastSeen) }})</dd>
          <dt class="text-muted">{{ t('devices.imeiAttempts') }}</dt>
          <dd>{{ u.count }}</dd>
        </dl>
      </div>

      <p v-if="!registered && !seen.length" class="mt-2 flex items-center gap-1.5 text-muted" data-testid="imei-free">
        <CircleCheck class="size-3.5 shrink-0 text-success" aria-hidden="true" />
        {{ isAdmin ? t('devices.imeiNeverSeen') : t('devices.imeiNotRegistered') }}
      </p>
    </template>
  </section>
</template>
