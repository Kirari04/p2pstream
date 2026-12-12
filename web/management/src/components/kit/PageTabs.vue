<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";
import { normalizeManagementPath } from "@/lib/managementNavigation";

export type PageTabSection = Readonly<{
  key: string;
  label: string;
  path: string;
  /** Additional paths that keep this tab active (e.g. nested detail routes). */
  activePrefix?: string;
  /** Short trailing count or state, rendered quietly after the label. */
  badge?: string;
}>;

const props = defineProps<{
  sections: readonly PageTabSection[];
  label: string;
  selectedKey?: string;
}>();

const route = useRoute();

const activeKey = computed(() => {
  if (props.selectedKey) return props.selectedKey;
  const current = normalizeManagementPath(route.path);
  for (const section of props.sections) {
    const prefix = section.activePrefix ? normalizeManagementPath(section.activePrefix) : null;
    if (current === normalizeManagementPath(section.path)) return section.key;
    if (prefix && (current === prefix || current.startsWith(`${prefix}/`))) return section.key;
  }
  return props.sections[0]?.key;
});
</script>

<template>
  <nav class="page-tabs" :aria-label="label">
    <ul>
      <li v-for="section in sections" :key="section.key">
        <router-link
          :to="section.path"
          class="page-tabs__link"
          :class="{ 'page-tabs__link--active': activeKey === section.key }"
          :aria-current="activeKey === section.key ? 'page' : undefined"
        >
          <span>{{ section.label }}</span>
          <span v-if="section.badge" class="page-tabs__badge">{{ section.badge }}</span>
        </router-link>
      </li>
    </ul>
  </nav>
</template>

<style scoped>
.page-tabs {
  border-bottom: 1px solid var(--app-border-subtle);
}

.page-tabs ul {
  display: flex;
  gap: 0.25rem;
  margin: 0;
  padding: 0;
  list-style: none;
  overflow-x: auto;
  scrollbar-width: none;
}

.page-tabs ul::-webkit-scrollbar {
  display: none;
}

.page-tabs__link {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  min-height: 2.25rem;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  border-radius: 6px 6px 0 0;
  padding: 0.375rem 0.625rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  font-weight: 500;
  white-space: nowrap;
  transition: color 160ms ease-out, background-color 160ms ease-out;
}

.page-tabs__link:hover {
  background: var(--app-hover);
  color: var(--app-text);
}

.page-tabs__link--active {
  border-bottom-color: var(--app-accent);
  color: var(--app-text);
  font-weight: 600;
}

.page-tabs__link:focus-visible {
  outline: 3px solid var(--app-focus);
  outline-offset: -2px;
}

.page-tabs__badge {
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-variant-numeric: tabular-nums;
  font-weight: 500;
}

@media (pointer: coarse) {
  .page-tabs__link {
    min-height: 2.75rem;
  }
}
</style>
