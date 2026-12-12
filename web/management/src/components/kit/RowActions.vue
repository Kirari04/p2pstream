<script setup lang="ts">
import { NButton } from "naive-ui";
import DisabledHint from "@/components/DisabledHint.vue";

export type RowAction = Readonly<{
  key: string;
  label: string;
  /** Destructive actions render as quiet secondary error buttons. */
  danger?: boolean;
  disabled?: boolean;
  disabledReason?: string;
}>;

defineProps<{
  actions: readonly RowAction[];
  /** Names the owning row for screen readers, e.g. `listener 0.0.0.0:443`. */
  subject?: string;
}>();

const emit = defineEmits<{
  (event: "select", key: string): void;
}>();

function handle(action: RowAction) {
  if (action.disabled) return;
  emit("select", action.key);
}
</script>

<template>
  <span class="row-actions">
    <DisabledHint
      v-for="action in actions"
      :key="action.key"
      :disabled="Boolean(action.disabled && action.disabledReason)"
      :reason="action.disabledReason"
    >
      <NButton
        size="tiny"
        quaternary
        :type="action.danger ? 'error' : 'default'"
        :disabled="action.disabled"
        :aria-label="subject ? `${action.label} ${subject}` : undefined"
        @click="handle(action)"
      >
        {{ action.label }}
      </NButton>
    </DisabledHint>
  </span>
</template>

<style scoped>
.row-actions {
  display: inline-flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.25rem;
}
</style>
