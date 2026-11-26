<script setup lang="ts">
import { computed } from 'vue'
import { DropdownMenuContent, DropdownMenuItem, DropdownMenuPortal, DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { EllipsisVertical } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { MenuAction } from './types'

/** Overflow ("⋮") menu with keyboard navigation (Reka DropdownMenu). */
const props = defineProps<{ actions: MenuAction[]; label?: string }>()
const { t } = useI18n()
const visible = computed(() => props.actions.filter((a) => !a.hidden))
</script>

<template>
  <DropdownMenuRoot v-if="visible.length" :modal="false">
    <DropdownMenuTrigger
      class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
      :aria-label="label ?? t('common.more')"
      :title="label ?? t('common.more')"
    >
      <slot name="trigger"><EllipsisVertical class="size-4" aria-hidden="true" /></slot>
    </DropdownMenuTrigger>
    <DropdownMenuPortal>
      <DropdownMenuContent align="end" :side-offset="4" class="z-50 min-w-44 rounded-lg border border-border bg-surface-raised p-1 text-[13px] shadow-pop">
        <DropdownMenuItem
          v-for="a in visible"
          :key="a.label"
          :disabled="a.disabled"
          class="flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 outline-none data-[disabled]:opacity-50 data-[highlighted]:bg-bg-hover"
          :class="a.danger ? 'text-danger' : ''"
          @select="a.onSelect()"
        >
          <component :is="a.icon" v-if="a.icon" class="size-4" aria-hidden="true" />
          {{ a.label }}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>
