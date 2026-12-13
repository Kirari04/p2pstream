<script setup lang="ts">
/**
 * One consistent filter/action row above a table or list: filters grow on the
 * left, actions keep to the right, and everything wraps on narrow layouts.
 */
defineProps<{
  /** Accessible name for the toolbar region. */
  label: string;
}>();
</script>

<template>
  <div class="filter-bar" role="group" :aria-label="label">
    <div class="filter-bar__filters">
      <slot />
    </div>
    <div v-if="$slots.actions" class="filter-bar__actions">
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped>
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem 1rem;
}

.filter-bar__filters {
  display: flex;
  min-width: 0;
  flex: 1 1 auto;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

.filter-bar__actions {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

@media (max-width: 639px) {
  .filter-bar__actions {
    width: 100%;
  }

  .filter-bar__actions > :deep(*) {
    flex: 1 1 auto;
  }
}
</style>
