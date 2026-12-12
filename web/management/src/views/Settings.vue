<script setup lang="ts">
import { RouterView } from "vue-router";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";

const settingsSections: PageTabSection[] = [
  { key: "environments", label: "Environments", path: "/settings/environments" },
  { key: "api-tokens", label: "API Tokens", path: "/settings/api-tokens" },
  { key: "management-tls", label: "Management TLS", path: "/settings/management-tls" },
];
</script>

<template>
  <div class="settings-page">
    <PageTabs class="settings-page__tabs" :sections="settingsSections" label="Settings sections" />
    <RouterView />
  </div>
</template>

<style scoped>
.settings-page {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 1rem;
  min-width: 0;
}

@media (min-width: 1100px) {
  :global(.app-shell--authenticated:not(.app-shell--sidebar-collapsed) .settings-page__tabs) {
    display: none;
  }
}
</style>
