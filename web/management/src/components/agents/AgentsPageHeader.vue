<script setup lang="ts">
import AgentStateMark from "@/components/agents/AgentStateMark.vue";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";
import type { AgentTone } from "@/lib/agentsPresentation";

export type AgentsSectionKey = "fleet" | "activity" | "updates";

defineProps<{
  section: AgentsSectionKey;
  status?: { tone: AgentTone; label: string } | null;
}>();

const sections: PageTabSection[] = [
  { key: "fleet", label: "Fleet", path: "/agent" },
  { key: "activity", label: "Activity", path: "/agent/activity" },
  { key: "updates", label: "Updates", path: "/agent/updates" },
];
</script>

<template>
  <header class="agents-header">
    <div class="agents-header__top">
      <div class="agents-header__title">
        <h1>Agents</h1>
        <AgentStateMark v-if="status" :tone="status.tone" :label="status.label" />
      </div>
      <div v-if="$slots.actions" class="agents-header__actions">
        <slot name="actions" />
      </div>
    </div>
    <PageTabs :sections="sections" :selected-key="section" label="Agents sections" />
  </header>
</template>
