<script setup lang="ts">
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from 'reka-ui'

/** Accessible tabs (arrow-key navigation, roving focus) from Reka UI. */
const model = defineModel<string>({ required: true })
defineProps<{ tabs: { value: string; label: string; count?: number; disabled?: boolean }[]; label: string }>()
</script>

<template>
  <TabsRoot v-model="model" class="flex min-h-0 flex-col">
    <TabsList :aria-label="label" class="flex shrink-0 gap-5 overflow-x-auto border-b border-border tc-scroll">
      <TabsTrigger
        v-for="tab in tabs"
        :key="tab.value"
        :value="tab.value"
        :disabled="tab.disabled"
        class="group -mb-px inline-flex items-center gap-1.5 border-b-2 border-transparent px-0.5 py-2.5 text-[13px] font-medium whitespace-nowrap text-muted transition-colors hover:border-border-strong hover:text-fg data-[state=active]:border-primary data-[state=active]:text-fg disabled:opacity-50"
      >
        {{ tab.label }}
        <span
          v-if="tab.count !== undefined"
          class="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-neutral-soft px-1.5 text-[11px] font-semibold text-neutral-text tabular-nums group-data-[state=active]:bg-primary-soft group-data-[state=active]:text-primary-text"
          >{{ tab.count }}</span
        >
      </TabsTrigger>
    </TabsList>
    <TabsContent v-for="tab in tabs" :key="tab.value" :value="tab.value" class="min-h-0 flex-1 pt-4 focus-visible:outline-none">
      <slot :name="tab.value" />
    </TabsContent>
  </TabsRoot>
</template>
