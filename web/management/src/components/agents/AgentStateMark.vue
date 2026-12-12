<script setup lang="ts">
import type { AgentTone } from "@/lib/agentsPresentation";

withDefaults(defineProps<{
  tone: AgentTone;
  label: string;
  strong?: boolean;
}>(), { strong: false });
</script>

<template>
  <span class="agents-state" :class="[`agents-state--${tone}`, { 'agents-state--strong': strong }]">
    <i aria-hidden="true" />
    <span class="agents-state__label">{{ label }}</span>
  </span>
</template>
