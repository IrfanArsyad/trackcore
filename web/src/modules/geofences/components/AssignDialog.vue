<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'

/** Assigns a geofence to devices / groups (owners listed by property, saved in bulk). */
const open = defineModel<boolean>('open', { default: false })
defineProps<{ geofenceId: string; geofenceName: string; readonly?: boolean }>()
const { t } = useI18n()
</script>

<template>
  <AssignOwnersDialog
    v-model:open="open"
    property-type="geofence"
    :property-id="geofenceId"
    :title="t('geofences.assignTitle', { name: geofenceName })"
    :description="t('geofences.assignHint')"
    :readonly="readonly"
  />
</template>
