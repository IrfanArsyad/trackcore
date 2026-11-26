<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CoordinateFormat, DistanceUnit, Preferences, SpeedUnit, ThemePref, VolumeUnit } from '@/shared/api/types'
import { usePreferences } from '@/shared/session/preferences'
import { useSession } from '@/shared/session/session'
import { useMapConfig } from '@/shared/map/mapConfig'
import { SUPPORTED_LOCALES } from '@/shared/i18n'
import { isValidTimeZone, supportedTimeZones } from '@/shared/format/time'
import { DISTANCE_UNITS, SPEED_UNITS, VOLUME_UNITS } from '@/shared/format/units'
import { toast } from '@/shared/composables/toast'
import SelectField from '@/shared/ui/SelectField.vue'
import TextField from '@/shared/ui/TextField.vue'
import Button from '@/shared/ui/Button.vue'
import SettingsSection from './SettingsSection.vue'

const { t } = useI18n()
const prefs = usePreferences()
const session = useSession()
const mapCfg = useMapConfig()

const form = reactive({
  language: prefs.locale as string,
  timezone: prefs.timeZone,
  speedUnit: prefs.speedUnit as SpeedUnit,
  distanceUnit: prefs.distanceUnit as DistanceUnit,
  volumeUnit: prefs.volumeUnit as VolumeUnit,
  coordinateFormat: prefs.coordinateFormat as CoordinateFormat,
  theme: prefs.themePref as ThemePref,
  mapLayer: (prefs.mapLayer ?? '') as string,
})
const saving = ref(false)
const zones = supportedTimeZones()
const tzError = computed(() => (isValidTimeZone(form.timezone) ? undefined : t('account.invalidTimezone')))

onMounted(() => void mapCfg.load())

const languageOptions = SUPPORTED_LOCALES.map((l) => ({ value: l as string, label: t(`languages.${l}`) }))
const speedOptions = computed(() => SPEED_UNITS.map((u) => ({ value: u, label: t(`units.${u}`) })))
const distanceOptions = computed(() => DISTANCE_UNITS.map((u) => ({ value: u, label: t(`units.${u}`) })))
const volumeOptions = computed(() => VOLUME_UNITS.map((u) => ({ value: u, label: t(`units.${u}`) })))
const coordOptions = computed(() => (['dd', 'ddm', 'dms'] as const).map((u) => ({ value: u, label: t(`units.${u}`) })))
const themeOptions = computed(() => [
  { value: 'system', label: t('user.themeSystem') },
  { value: 'light', label: t('user.themeLight') },
  { value: 'dark', label: t('user.themeDark') },
])
const layerOptions = computed(() => mapCfg.baseLayers.map((l) => ({ value: l.id, label: l.name })))

async function save() {
  if (tzError.value) return
  saving.value = true
  try {
    const p: Preferences = { ...form, mapLayer: form.mapLayer || undefined }
    await session.updatePreferences(p)
    toast.success(t('common.saved'))
  } catch (e) {
    toast.fromError(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <SettingsSection :title="t('account.preferences')" :description="t('account.preferencesHint')" heading-id="acc-prefs">
    <form class="grid gap-4 md:grid-cols-2" novalidate data-testid="preferences-form" @submit.prevent="save">
      <SelectField v-model="form.language" :label="t('common.language')" :options="languageOptions" name="language" />
      <div>
        <TextField
          v-model="form.timezone"
          :label="t('common.timezone')"
          list="tc-timezones"
          autocomplete="off"
          :hint="t('account.timezoneHint')"
          :error="tzError"
          name="timezone"
        />
        <datalist id="tc-timezones">
          <option v-for="z in zones" :key="z" :value="z" />
        </datalist>
      </div>
      <SelectField v-model="form.speedUnit" :label="t('units.speed')" :options="speedOptions" />
      <SelectField v-model="form.distanceUnit" :label="t('units.distance')" :options="distanceOptions" />
      <SelectField v-model="form.volumeUnit" :label="t('units.volume')" :options="volumeOptions" />
      <SelectField v-model="form.coordinateFormat" :label="t('units.coordinates')" :options="coordOptions" />
      <SelectField v-model="form.theme" :label="t('account.theme')" :options="themeOptions" />
      <SelectField v-model="form.mapLayer" :label="t('account.mapLayer')" :options="layerOptions" :placeholder="t('common.none')" />
      <div class="md:col-span-2">
        <Button type="submit" variant="primary" :loading="saving" data-testid="preferences-save">{{ t('account.savePreferences') }}</Button>
      </div>
    </form>
  </SettingsSection>
</template>
