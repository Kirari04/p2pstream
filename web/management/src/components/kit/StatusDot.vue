<script setup lang="ts">
export type StatusTone = "neutral" | "success" | "warning" | "error" | "info" | "accent";

withDefaults(defineProps<{
  tone: StatusTone;
  label: string;
  /** Emphasize the label (e.g. a primary health readout). */
  strong?: boolean;
}>(), { strong: false });
</script>

<template>
  <span class="status-dot" :class="[`status-dot--${tone}`, { 'status-dot--strong': strong }]">
    <i aria-hidden="true" />
    <span class="status-dot__label">{{ label }}</span>
  </span>
</template>

<style scoped>
.status-dot {
  display: inline-flex;
  align-items: center;
  gap: 0.4375rem;
  min-width: 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.status-dot i {
  width: 0.4375rem;
  height: 0.4375rem;
  flex: 0 0 auto;
  border-radius: 50%;
  background: currentColor;
}

.status-dot--neutral i {
  background: var(--app-text-muted);
}

.status-dot--success i {
  background: var(--app-success);
}

.status-dot--warning i {
  background: var(--app-warning);
}

.status-dot--error i {
  background: var(--app-error);
}

.status-dot--info i {
  background: var(--app-info);
}

.status-dot--accent i {
  background: var(--app-accent);
}

.status-dot__label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.status-dot--strong .status-dot__label {
  color: var(--app-text);
  font-weight: 500;
}
</style>
