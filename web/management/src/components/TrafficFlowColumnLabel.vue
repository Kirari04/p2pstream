<script setup lang="ts">
import type { NodeProps } from "@vue-flow/core";
import type { TrafficColumnLabelData } from "@/lib/trafficFlowModel";

defineProps<NodeProps<TrafficColumnLabelData>>();
</script>

<template>
  <div class="traffic-flow-column-label" aria-hidden="true">{{ data.label }}</div>
</template>

<style scoped>
.traffic-flow-column-label {
  width: 100%;
  height: 100%;
  overflow: hidden;
  border-bottom: 1px solid var(--app-border);
  padding-bottom: 6px;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
  letter-spacing: 0.08em;
  line-height: 1.2;
  text-overflow: ellipsis;
  text-transform: uppercase;
  white-space: nowrap;
  pointer-events: none;
}
</style>
