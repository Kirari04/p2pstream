<script setup lang="ts">
import { computed } from "vue";

export type AttentionSeverity = "error" | "warning" | "info";

export type AttentionItem = Readonly<{
  key: string;
  severity: AttentionSeverity;
  title: string;
  detail?: string;
  linkLabel?: string;
  linkTo?: string;
}>;

const props = withDefaults(defineProps<{
  items: readonly AttentionItem[];
  /** Quiet single line shown when nothing needs attention. */
  allClearLabel?: string;
  label?: string;
}>(), {
  allClearLabel: "",
  label: "Needs attention",
});

const severityRank: Record<AttentionSeverity, number> = { error: 0, warning: 1, info: 2 };
const ordered = computed(() =>
  [...props.items].sort((a, b) => severityRank[a.severity] - severityRank[b.severity]),
);
</script>

<template>
  <section v-if="ordered.length > 0" class="attention" :aria-label="label">
    <ul>
      <li
        v-for="item in ordered"
        :key="item.key"
        class="attention__row"
        :class="`attention__row--${item.severity}`"
      >
        <i class="attention__mark" aria-hidden="true" />
        <div class="attention__body">
          <p class="attention__title">{{ item.title }}</p>
          <p v-if="item.detail" class="attention__detail">{{ item.detail }}</p>
        </div>
        <router-link v-if="item.linkTo" class="attention__link" :to="item.linkTo">
          {{ item.linkLabel ?? "Review" }}
        </router-link>
      </li>
    </ul>
  </section>
  <p v-else-if="allClearLabel" class="attention-clear" role="status">
    <i aria-hidden="true" />
    {{ allClearLabel }}
  </p>
</template>

<style scoped>
.attention {
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
}

.attention ul {
  margin: 0;
  padding: 0;
  list-style: none;
}

.attention__row {
  display: flex;
  align-items: flex-start;
  gap: 0.625rem;
  padding: 0.75rem 1rem;
}

.attention__row + .attention__row {
  border-top: 1px solid var(--app-border-subtle);
}

.attention__mark {
  width: 0.4375rem;
  height: 0.4375rem;
  flex: 0 0 auto;
  margin-top: 0.4375rem;
  border-radius: 50%;
}

.attention__row--error .attention__mark {
  background: var(--app-error);
}

.attention__row--warning .attention__mark {
  background: var(--app-warning);
}

.attention__row--info .attention__mark {
  background: var(--app-info);
}

.attention__body {
  min-width: 0;
  flex: 1 1 auto;
}

.attention__title {
  margin: 0;
  color: var(--app-text);
  font-size: 0.8125rem;
  font-weight: 500;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.attention__detail {
  margin: 0.125rem 0 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.attention__link {
  flex: 0 0 auto;
  align-self: center;
  border-radius: 6px;
  padding: 0.25rem 0.5rem;
  color: var(--app-accent);
  font-size: 0.8125rem;
  font-weight: 500;
  white-space: nowrap;
}

.attention__link:hover {
  background: var(--app-accent-soft);
}

.attention__link:focus-visible {
  outline: 3px solid var(--app-focus);
  outline-offset: 1px;
}

.attention-clear {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.attention-clear i {
  width: 0.4375rem;
  height: 0.4375rem;
  border-radius: 50%;
  background: var(--app-success);
}
</style>
