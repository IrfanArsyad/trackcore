<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from './Dialog.vue'
import Button from './Button.vue'
import TextField from './TextField.vue'
import { pendingConfirm } from '@/shared/composables/confirm'

const { t } = useI18n()
const typed = ref('')
const open = computed({
  get: () => !!pendingConfirm.value,
  set: (v) => {
    if (!v) pendingConfirm.value?.resolve(false)
  },
})
watch(pendingConfirm, () => (typed.value = ''))
const canConfirm = computed(() => !pendingConfirm.value?.typeToConfirm || typed.value === pendingConfirm.value.typeToConfirm)
</script>

<template>
  <Dialog v-if="pendingConfirm" v-model:open="open" :title="pendingConfirm.title" size="sm">
    <p class="text-[13px] whitespace-pre-line" data-testid="confirm-message">{{ pendingConfirm.message }}</p>
    <TextField
      v-if="pendingConfirm.typeToConfirm"
      v-model="typed"
      class="mt-3"
      :label="t('confirm.typeToConfirm', { text: pendingConfirm.typeToConfirm })"
      autocomplete="off"
    />
    <template #footer>
      <Button @click="pendingConfirm.resolve(false)">{{ pendingConfirm.cancelLabel ?? t('common.cancel') }}</Button>
      <Button
        :variant="pendingConfirm.danger ? 'danger' : 'primary'"
        :disabled="!canConfirm"
        data-testid="confirm-ok"
        @click="pendingConfirm.resolve(true)"
      >
        {{ pendingConfirm.confirmLabel ?? t('common.confirm') }}
      </Button>
    </template>
  </Dialog>
</template>
