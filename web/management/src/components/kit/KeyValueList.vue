<script setup lang="ts">
export type KeyValueRow = Readonly<{
  key: string;
  label: string;
  value: string;
  /** Render the value in the mono technical voice (ids, addresses, paths). */
  mono?: boolean;
}>;

withDefaults(defineProps<{
  rows: readonly KeyValueRow[];
  /** "columns" lays rows out side by side; "rows" stacks label over value. */
  layout?: "rows" | "columns";
}>(), { layout: "rows" });
</script>

<template>
  <dl class="key-values" :class="`key-values--${layout}`">
    <div v-for="row in rows" :key="row.key" class="key-values__row">
      <dt>{{ row.label }}</dt>
      <dd :class="{ 'key-values__value--mono': row.mono }">{{ row.value }}</dd>
    </div>
  </dl>
</template>

<style scoped>
.key-values {
  display: grid;
  gap: 0.625rem;
  margin: 0;
}

.key-values--columns {
  grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr));
  gap: 1rem;
}

.key-values__row {
  display: grid;
  min-width: 0;
  gap: 0.125rem;
}

.key-values dt {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.key-values dd {
  margin: 0;
  color: var(--app-text);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.key-values__value--mono {
  font-family: var(--font-mono);
  font-size: 0.75rem;
}
</style>
