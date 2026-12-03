<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { BellRing } from '@lucide/vue'
import { api } from '@/shared/api/client'
import { toast } from '@/shared/composables/toast'
import Button from '@/shared/ui/Button.vue'
import { pushRegistration } from '@/shared/push/serviceWorker'
import { urlBase64ToUint8Array, type ChannelInfo } from '../normalize'

/**
 * Browser push (`POST /notifications/push/subscribe`). Offered only when the
 * browser supports Push API, a service worker is registered for this origin
 * and the server exposes a VAPID public key on a push/web channel.
 */
const props = defineProps<{ channels: ChannelInfo[] }>()
const { t } = useI18n()
const registration = ref<ServiceWorkerRegistration | null>(null)
const checked = ref(false)
const busy = ref(false)
const denied = ref(false)

const vapidKey = computed(() => props.channels.find((c) => c.publicKey)?.publicKey ?? null)
const supported = computed(() => typeof window !== 'undefined' && 'PushManager' in window && 'serviceWorker' in navigator && 'Notification' in window)
const available = computed(() => supported.value && !!registration.value && !!vapidKey.value)

onMounted(async () => {
  try {
    if (supported.value) registration.value = await pushRegistration()
    denied.value = typeof Notification !== 'undefined' && Notification.permission === 'denied'
  } catch {
    registration.value = null
  } finally {
    checked.value = true
  }
})

async function subscribe() {
  if (!registration.value || !vapidKey.value) return
  busy.value = true
  try {
    const perm = await Notification.requestPermission()
    if (perm !== 'granted') {
      denied.value = perm === 'denied'
      return
    }
    const sub = await registration.value.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: urlBase64ToUint8Array(vapidKey.value) as BufferSource })
    await api.post('/notifications/push/subscribe', sub.toJSON())
    toast.success(t('notifications.pushSubscribed'))
  } catch (e) {
    toast.fromError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="tc-card flex flex-wrap items-start gap-3 p-4" aria-labelledby="push-title">
    <BellRing class="mt-0.5 size-5 text-muted" aria-hidden="true" />
    <div class="min-w-0 flex-1">
      <h2 id="push-title" class="text-sm font-semibold">{{ t('notifications.push') }}</h2>
      <p class="text-[13px] text-muted">{{ t('notifications.pushHint') }}</p>
      <p v-if="checked && denied" class="mt-1 text-[13px] text-warning" role="note">{{ t('notifications.pushDenied') }}</p>
      <p v-else-if="checked && !available" class="mt-1 text-[13px] text-muted" role="note" data-testid="push-unsupported">{{ t('notifications.pushUnsupported') }}</p>
    </div>
    <Button v-if="available && !denied" size="sm" :loading="busy" @click="subscribe">{{ t('notifications.pushSubscribe') }}</Button>
  </section>
</template>
