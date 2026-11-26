<script setup lang="ts">
/** Card section used by settings pages: heading, description, body, optional actions. */
defineProps<{ title: string; description?: string; headingId?: string }>()
</script>

<template>
  <section class="tc-card p-4 md:p-5" :aria-labelledby="headingId">
    <header class="mb-4 flex flex-wrap items-start justify-between gap-2">
      <div class="min-w-0">
        <h2 :id="headingId" class="text-base font-semibold">{{ title }}</h2>
        <p v-if="description" class="mt-0.5 text-[13px] text-muted">{{ description }}</p>
      </div>
      <div v-if="$slots.actions" class="flex flex-wrap gap-2"><slot name="actions" /></div>
    </header>
    <slot />
  </section>
</template>
