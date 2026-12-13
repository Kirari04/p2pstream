<script setup lang="ts">
import { ChevronRight as ChevronIcon } from "@lucide/vue";

/** Secondary, on-demand detail: educational copy, raw payloads, history. */
defineProps<{
  summary: string;
  description?: string;
}>();
</script>

<template>
  <details class="disclosure">
    <summary>
      <ChevronIcon class="disclosure__chevron" aria-hidden="true" />
      <span class="disclosure__summary">{{ summary }}</span>
      <span v-if="description" class="disclosure__description">{{ description }}</span>
    </summary>
    <div class="disclosure__body">
      <slot />
    </div>
  </details>
</template>

<style scoped>
.disclosure {
  border: 1px solid var(--app-border-subtle);
  border-radius: 6px;
  background: var(--app-panel);
}

.disclosure summary {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  border-radius: 6px;
  padding: 0.625rem 0.75rem;
  color: var(--app-text);
  cursor: pointer;
  font-size: 0.8125rem;
  font-weight: 500;
  list-style: none;
  user-select: none;
}

.disclosure summary::-webkit-details-marker {
  display: none;
}

.disclosure summary:hover {
  background: var(--app-hover);
}

.disclosure summary:focus-visible {
  outline: 3px solid var(--app-focus);
  outline-offset: 1px;
}

.disclosure__chevron {
  width: 0.875rem;
  height: 0.875rem;
  flex: 0 0 auto;
  color: var(--app-text-muted);
  transition: transform 160ms ease-out;
}

.disclosure[open] .disclosure__chevron {
  transform: rotate(90deg);
}

.disclosure__summary {
  min-width: 0;
}

.disclosure__description {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 400;
}

.disclosure__body {
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.875rem 0.75rem;
}

@media (pointer: coarse) {
  .disclosure summary {
    min-height: 2.75rem;
  }
}
</style>
