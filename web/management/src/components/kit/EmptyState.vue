<script setup lang="ts">
import { Plus as PlusIcon } from "@lucide/vue";
import { NButton } from "naive-ui";

defineProps<{
  title: string;
  description?: string;
  actionLabel?: string;
  compact?: boolean;
}>();

defineEmits<{
  (event: "action"): void;
}>();
</script>

<template>
  <div class="empty-state" :class="{ 'empty-state--compact': compact }" role="status">
    <p class="empty-state__title">{{ title }}</p>
    <p v-if="description" class="empty-state__description">{{ description }}</p>
    <NButton
      v-if="actionLabel"
      secondary
      size="small"
      class="empty-state__action"
      @click="$emit('action')"
    >
      <template #icon><PlusIcon class="icon-sm" /></template>
      {{ actionLabel }}
    </NButton>
  </div>
</template>

<style scoped>
.empty-state {
  display: grid;
  justify-items: center;
  gap: 0.375rem;
  padding: 2.5rem 1.25rem;
  text-align: center;
}

.empty-state__title {
  margin: 0;
  color: var(--app-text);
  font-size: 0.875rem;
  font-weight: 600;
}

.empty-state__description {
  max-width: 26rem;
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.5;
  text-wrap: pretty;
}

.empty-state--compact {
  justify-items: start;
  gap: 0.125rem;
  padding: 0.75rem 1rem;
  text-align: start;
}

.empty-state--compact .empty-state__description {
  max-width: 65ch;
}

.empty-state__action {
  margin-top: 0.5rem;
}
</style>
