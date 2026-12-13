<script setup lang="ts">
import { RouterView } from "vue-router";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";

const monitorSections: PageTabSection[] = [
  { key: "traffic", label: "Traffic Flow", path: "/monitor/traffic" },
  {
    key: "diagnostics",
    label: "Diagnostics",
    path: "/monitor/diagnostics/overview",
    activePrefix: "/monitor/diagnostics",
  },
];
</script>

<template>
  <div class="monitor-page">
    <PageTabs :sections="monitorSections" label="Monitor sections" />
    <RouterView />
  </div>
</template>

<style scoped>
.monitor-page {
  display: grid;
  gap: 1.25rem;
  min-width: 0;
}
</style>
