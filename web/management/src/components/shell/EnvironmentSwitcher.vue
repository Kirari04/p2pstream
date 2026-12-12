<script setup lang="ts">
import { Globe as GlobeIcon } from "@lucide/vue";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";

type EnvironmentOption = Readonly<{ label: string; value: string; disabled?: boolean }>;

withDefaults(defineProps<{
  value: string;
  options: readonly EnvironmentOption[];
  selectedLabel: string;
  /** Non-empty when the selected environment cannot serve requests. */
  blockedReason?: string;
  testId?: string;
  compact?: boolean;
}>(), {
  blockedReason: "",
  testId: "environment-select",
  compact: false,
});

const emit = defineEmits<{
  (event: "update:value", value: string): void;
}>();

</script>

<template>
  <div
    :data-testid="testId"
    class="env-switcher"
    :class="{ 'env-switcher--compact': compact }"
  >
    <AccessibleSelect
      v-if="options.length > 1"
      :value="value"
      accessible-label="Environment"
      :status="blockedReason ? 'warning' : undefined"
      :options="[...options]"
      :title="`Environment: ${selectedLabel}`"
      size="small"
      @update:value="(next: string) => emit('update:value', next)"
    />
    <span v-else class="env-switcher__value" :title="`Environment: ${selectedLabel}`">
      <GlobeIcon class="env-switcher__icon" aria-hidden="true" />
      <bdi>{{ selectedLabel }}</bdi>
    </span>
  </div>
</template>

<style scoped>
.env-switcher {
  min-width: 0;
}

.env-switcher__value {
  display: flex;
  min-width: 0;
  min-height: 1.875rem;
  align-items: center;
  gap: 0.5rem;
  padding-inline: 0.5rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  font-weight: 500;
}

.env-switcher__icon {
  width: 0.875rem;
  height: 0.875rem;
  flex: 0 0 auto;
  color: var(--app-text-muted);
}

.env-switcher__value bdi {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.env-switcher--compact {
  width: clamp(5.5rem, 15vw, 9.5rem);
}

.env-switcher--compact:has(.env-switcher__value) {
  width: auto;
  max-width: 9.5rem;
}
</style>
