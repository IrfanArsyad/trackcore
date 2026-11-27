<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Clock, LinkIcon, LoaderCircle } from '@lucide/vue'
import { api, isApiError } from '@/shared/api/client'
import type { SharePublicDevice } from '@/shared/api/types'
import { useFormat } from '@/shared/composables/useFormat'
import { useNow } from '@/shared/composables/dom'
import { errorRequestId } from '@/shared/composables/errors'
import { isStale, markerStateOf, motionOf } from '@/shared/status/status'
import MapView from '@/shared/map/MapView.vue'
import MotionBadge from '@/shared/ui/MotionBadge.vue'
import ConnectionBadge from '@/shared/ui/ConnectionBadge.vue'
import DirectionIcon from '@/modules/tracking/components/DirectionIcon.vue'
import PublicShareMap from '../components/PublicShareMap.vue'

/**
 * Public live-location page for share tokens (`/share/:token`, TC-24).
 * No session; polls `GET /public/share/{token}` every 15 s while visible.
 * 403/404/410 mean the link expired or was revoked.
 */
const POLL_MS = 15_000
const { t } = useI18n()
const route = useRoute()
const fmt = useFormat()
const now = useNow(10_000)

const token = computed(() => String(route.params.token ?? ''))
const items = shallowRef<SharePublicDevice[]>([])
const loading = ref(true)
const error = shallowRef<unknown>(null)
const expired = ref(false)
const refreshedAt = ref<number | null>(null)
let timer: ReturnType<typeof setInterval> | null = null
let inflight = false

function normalize(raw: unknown): SharePublicDevice[] {
  if (Array.isArray(raw)) return raw as SharePublicDevice[]
  if (raw && typeof raw === 'object') {
    const r = raw as { items?: SharePublicDevice[]; devices?: SharePublicDevice[]; latitude?: number }
    if (Array.isArray(r.items)) return r.items
    if (Array.isArray(r.devices)) return r.devices
    if (typeof r.latitude === 'number') return [raw as SharePublicDevice]
  }
  return []
}

async function refresh() {
  if (inflight || expired.value || !token.value) return
  inflight = true
  try {
    const res = await api.get<unknown>(`/public/share/${encodeURIComponent(token.value)}`, undefined, { skipAuthRedirect: true })
    items.value = normalize(res)
    error.value = null
    refreshedAt.value = Date.now()
  } catch (e) {
    if (isApiError(e) && [401, 403, 404, 410].includes(e.status)) {
      expired.value = true
      stop()
    }
    error.value = e
  } finally {
    inflight = false
    loading.value = false
  }
}

function stop() {
  if (timer) clearInterval(timer)
  timer = null
}
function onVisibility() {
  if (document.visibilityState === 'visible') void refresh()
}

onMounted(() => {
  void refresh()
  timer = setInterval(() => {
    if (document.visibilityState !== 'hidden') void refresh()
  }, POLL_MS)
  document.addEventListener('visibilitychange', onVisibility)
})
onBeforeUnmount(() => {
  stop()
  document.removeEventListener('visibilitychange', onVisibility)
})

const connection = (s: string) => (s === 'online' || s === 'offline' ? s : 'unknown')
/** Offline device or outdated fix: show the last position, but not as "moving". */
const stale = (d: SharePublicDevice) => isStale(d.status, d.fixTime, now.value)
</script>

<template>
  <div class="flex h-dvh flex-col bg-bg">
    <header class="flex h-[60px] shrink-0 items-center gap-3 border-b border-border bg-surface px-4">
      <svg viewBox="0 0 32 32" class="size-7 shrink-0" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="var(--tc-primary)" /><path d="M10 22 16 8l6 14-6-3.5z" fill="#202124" /></svg>
      <div class="min-w-0">
        <h1 id="page-title" class="truncate text-base font-semibold">{{ t('tracking.publicShare.title') }}</h1>
        <p class="truncate text-xs text-muted">{{ t('tracking.publicShare.subtitle') }}</p>
      </div>
      <p v-if="refreshedAt && !expired" class="ml-auto hidden items-center gap-1.5 text-xs text-muted sm:flex" :title="t('tracking.publicShare.autoRefresh')">
        <Clock class="size-3.5" aria-hidden="true" />{{ t('tracking.publicShare.lastRefresh', { time: fmt.relative(refreshedAt, now) }) }}
      </p>
    </header>

    <main id="main" class="flex min-h-0 flex-1 max-md:flex-col">
      <div v-if="loading" class="flex flex-1 items-center justify-center gap-2 text-muted" role="status">
        <LoaderCircle class="size-5 animate-spin" aria-hidden="true" /><span class="text-[13px]">{{ t('states.loading') }}</span>
      </div>
      <div v-else-if="expired" class="flex flex-1 flex-col items-center justify-center p-6 text-center" role="alert" data-testid="share-expired">
        <LinkIcon class="mb-3 size-9 text-muted" aria-hidden="true" />
        <h2 class="text-lg font-semibold">{{ t('tracking.publicShare.expired') }}</h2>
        <p class="mt-1 text-[13px] text-muted">{{ t('tracking.publicShare.expiredHint') }}</p>
      </div>
      <div v-else-if="error && !items.length" class="flex flex-1 flex-col items-center justify-center p-6 text-center" role="alert" data-testid="share-error">
        <h2 class="font-semibold">{{ t('tracking.publicShare.error') }}</h2>
        <p v-if="errorRequestId(error)" class="mt-1 font-mono text-[11px] text-muted">{{ t('states.requestId', { id: errorRequestId(error) }) }}</p>
        <button type="button" class="mt-4 rounded-md border border-border px-3 py-1.5 text-[13px] hover:bg-bg-hover" @click="refresh">{{ t('common.retry') }}</button>
      </div>
      <template v-else>
        <section class="tc-scroll shrink-0 overflow-y-auto border-border bg-surface md:w-[340px] md:border-r max-md:order-2 max-md:max-h-[45vh] max-md:border-t" :aria-label="t('tracking.publicShare.vehicles')">
          <p v-if="!items.length" class="p-6 text-center text-[13px] text-muted" data-testid="share-empty">{{ t('tracking.publicShare.empty') }}</p>
          <ul v-else class="divide-y divide-border" data-testid="share-list">
            <li v-for="(d, i) in items" :key="`${d.name}-${i}`" class="flex gap-3 px-4 py-3">
              <DirectionIcon :state="markerStateOf({ status: d.status }, { speed: d.speed, attributes: {} }, stale(d))" :course="d.course" />
              <div class="min-w-0 flex-1">
                <p class="truncate text-[13px] font-semibold">{{ d.name }}</p>
                <p class="mt-0.5 flex flex-wrap items-center gap-2 text-xs">
                  <MotionBadge :motion="stale(d) ? null : motionOf({ speed: d.speed, attributes: {} })" :stale="stale(d)" />
                  <span v-if="stale(d)" class="text-muted tabular-nums" data-testid="share-speed"
                    >{{ t('tracking.lastKnownSpeed') }}: <span class="font-medium">{{ fmt.speed(d.speed) }}</span></span
                  >
                  <span v-else class="font-medium tabular-nums" data-testid="share-speed">{{ fmt.speed(d.speed) }}</span>
                  <ConnectionBadge :status="connection(d.status)" />
                </p>
                <p class="mt-0.5 text-xs text-muted">{{ t('tracking.updated', { time: fmt.relative(d.fixTime, now) }) }}</p>
              </div>
            </li>
          </ul>
          <p class="px-4 py-3 text-[11px] text-muted">{{ t('tracking.publicShare.autoRefresh') }} · {{ t('tracking.publicShare.poweredBy') }}</p>
        </section>
        <div class="relative min-h-[50vh] flex-1 max-md:order-1">
          <MapView :controls="true" marker-style-control>
            <PublicShareMap :items="items" />
          </MapView>
        </div>
      </template>
    </main>
  </div>
</template>
