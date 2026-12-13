<script setup lang="ts">
defineProps<{
  title: string;
  description?: string;
}>();
</script>

<template>
  <header class="page-header">
    <div class="page-header__bar">
      <div class="page-header__copy">
        <h1>{{ title }}</h1>
        <p v-if="description">
          {{ description }}
        </p>
        <slot />
      </div>
      <div v-if="$slots.actions" class="page-header__actions">
        <slot name="actions" />
      </div>
    </div>
    <div v-if="$slots.tabs" class="page-header__tabs">
      <slot name="tabs" />
    </div>
  </header>
</template>

<style scoped>
.page-header {
  margin-bottom: 1.25rem;
}

.page-header__bar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1.5rem;
}

.page-header__copy {
  min-width: 0;
}

.page-header h1 {
  margin: 0;
  color: var(--app-text);
  font-size: 1.1875rem;
  font-weight: 600;
  letter-spacing: -0.015em;
  line-height: 1.3;
  text-wrap: balance;
}

.page-header p {
  max-width: 70ch;
  margin: 0.25rem 0 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.55;
  text-wrap: pretty;
}

.page-header__actions {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 0.5rem;
}

.page-header__tabs {
  margin-top: 0.875rem;
}

@media (max-width: 639px) {
  .page-header__bar {
    align-items: stretch;
    flex-direction: column;
    gap: 1rem;
  }

  .page-header__actions {
    justify-content: stretch;
  }
}
</style>
