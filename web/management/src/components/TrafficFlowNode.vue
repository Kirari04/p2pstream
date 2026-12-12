<script setup lang="ts">
import { computed } from "vue";
import { Handle, Position } from "@vue-flow/core";
import type { NodeProps } from "@vue-flow/core";
import type { TrafficNodeData } from "@/lib/trafficFlowModel";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";

const props = defineProps<NodeProps<TrafficNodeData>>();

const numberFormat = new Intl.NumberFormat();

const labelText = computed(() => diagnosticExcerpt(props.data.label || "-", 34).text);
const labelExact = computed(() => diagnosticInspectionText(props.data.label || "-"));
const subLabelText = computed(() => diagnosticExcerpt(props.data.subLabel || "-", 38).text);
const subLabelExact = computed(() => diagnosticInspectionText(props.data.subLabel || "-"));
const cacheStatusText = computed(() => diagnosticExcerpt(props.data.cacheStatus?.label || "-", 14).text);
const agentStatusText = computed(() => diagnosticExcerpt(props.data.agentStatus?.label || "-", 18).text);
const cacheStatusExact = computed(() => diagnosticInspectionText(props.data.cacheStatus?.label || "-"));
const agentStatusExact = computed(() => diagnosticInspectionText(props.data.agentStatus?.label || "-"));

const through = computed(() => props.data.traffic?.through ?? 0);
const problems = computed(() => props.data.traffic?.problems ?? 0);
const isIdle = computed(() => props.data.traffic !== undefined && through.value === 0 && problems.value === 0);
const throughTitle = computed(() => `${numberFormat.format(through.value)} ${through.value === 1 ? "trace" : "traces"} reached this step`);
const problemText = computed(() => `${numberFormat.format(problems.value)} ${problems.value === 1 ? "problem" : "problems"}`);
const showCacheStatus = computed(() => props.data.kind === "cache" && Boolean(props.data.cacheStatus));
const showAgentStatus = computed(() => props.data.kind === "agent" && Boolean(props.data.agentStatus));
const hasFooter = computed(() => problems.value > 0 || showCacheStatus.value || showAgentStatus.value);
</script>

<template>
  <div
    class="traffic-flow-node"
    :class="[
      `traffic-flow-node-${data.kind}`,
      data.kind === 'cache' && data.cacheStatus ? `traffic-flow-node-cache-${data.cacheStatus.tone}` : '',
      data.editTargets.length ? 'traffic-flow-node-clickable' : '',
      problems > 0 ? 'traffic-flow-node-problem' : '',
      isIdle ? 'traffic-flow-node-idle' : '',
      data.focused ? 'traffic-flow-node-focused' : '',
    ]"
  >
    <Handle type="target" :position="Position.Left" class="traffic-handle" />
    <button
      v-if="data.editTargets.length"
      type="button"
      class="node-edit"
      :aria-label="`Edit ${labelExact}, ${subLabelExact}`"
      :title="`Edit ${labelExact} · ${subLabelExact}`"
    />
    <div class="node-head">
      <bdi class="node-label" dir="ltr" :title="labelExact">{{ labelText }}</bdi>
      <button
        v-if="through > 0"
        type="button"
        class="node-count"
        data-show-node-traces
        :aria-label="`Show traces through ${labelExact}, ${subLabelExact}`"
        :title="throughTitle"
      >
        {{ numberFormat.format(through) }}
      </button>
    </div>
    <bdi class="node-sub-label" dir="ltr" :title="subLabelExact">{{ subLabelText }}</bdi>
    <div v-if="hasFooter" class="node-foot">
      <span v-if="problems > 0" class="node-problems">{{ problemText }}</span>
      <span
        v-if="showAgentStatus && data.agentStatus"
        class="node-status"
        :class="`node-status-${data.agentStatus.state}`"
        :title="agentStatusExact"
      >
        <span class="node-status-dot" aria-hidden="true" />
        <bdi class="node-status-label" dir="ltr">{{ agentStatusText }}</bdi>
      </span>
      <span
        v-if="showCacheStatus && data.cacheStatus"
        class="node-cache-badge"
        :class="`node-cache-badge-${data.cacheStatus.tone}`"
        :title="cacheStatusExact"
      >
        <bdi dir="ltr">{{ cacheStatusText }}</bdi>
      </span>
    </div>
    <Handle type="source" :position="Position.Right" class="traffic-handle" />
  </div>
</template>

<style scoped>
.traffic-flow-node {
  position: relative;
  display: flex;
  width: 152px;
  height: 58px;
  flex-direction: column;
  justify-content: center;
  gap: 1px;
  overflow: hidden;
  border: 1px solid var(--app-border);
  border-radius: 6px;
  background: var(--app-panel);
  padding: 5px 10px;
  color: var(--app-text);
  transition: border-color 160ms ease-out, background-color 160ms ease-out;
}

.traffic-flow-node-clickable {
  cursor: pointer;
}

.traffic-flow-node-clickable:hover {
  border-color: var(--app-text-muted);
  background: var(--app-hover);
}

.node-edit {
  position: absolute;
  z-index: 1;
  inset: 0;
  border: 0;
  background: transparent;
  cursor: pointer;
}

.node-edit:focus-visible,
.node-count:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: -2px;
}

/* Steps that no request in the window reached recede; text keeps AA contrast. */
.traffic-flow-node-idle {
  border-color: var(--app-border-subtle);
  background: var(--app-panel-muted);
}

.traffic-flow-node-idle .node-label {
  color: var(--app-text-muted);
  font-weight: 500;
}

.traffic-flow-node-problem {
  border-color: var(--app-error);
  box-shadow: inset 3px 0 0 var(--app-error);
  padding-left: 12px;
}

.traffic-flow-node-focused {
  outline: 2px solid var(--app-accent);
  outline-offset: 2px;
}

.traffic-flow-node-cache-hit,
.traffic-flow-node-cache-stored {
  border-color: var(--app-success);
}

.traffic-flow-node-cache-miss,
.traffic-flow-node-cache-lookup {
  border-color: var(--app-accent);
}

.node-head,
.node-foot {
  display: flex;
  min-width: 0;
  align-items: baseline;
  gap: 6px;
}

.node-foot {
  align-items: center;
  margin-top: 1px;
}

.node-label,
.node-sub-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  direction: ltr;
  unicode-bidi: isolate;
}

.node-label {
  flex: 1 1 auto;
  font-size: 0.8125rem;
  font-weight: 600;
  line-height: 1.25;
}

.node-count {
  position: relative;
  z-index: 2;
  flex: 0 0 auto;
  border: 0;
  border-radius: 3px;
  background: var(--app-panel-muted);
  padding: 2px 4px;
  color: var(--app-accent);
  cursor: pointer;
  font-family: var(--font-mono);
  font-size: 0.6875rem;
  font-variant-numeric: tabular-nums;
  font-weight: 500;
  line-height: 1.25;
}

.node-count:hover {
  background: var(--app-accent-soft);
}

.node-sub-label {
  display: block;
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.6875rem;
  line-height: 1.25;
}

.node-problems {
  flex: 0 0 auto;
  color: var(--app-error);
  font-size: 0.65rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 1.2;
}

.node-status {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 4px;
  overflow: hidden;
  font-size: 0.65rem;
  font-weight: 500;
  line-height: 1.2;
}

.node-status-dot {
  width: 6px;
  height: 6px;
  flex: 0 0 auto;
  border-radius: 999px;
  background: currentColor;
}

.node-status-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  direction: ltr;
  unicode-bidi: isolate;
}

.node-status-connected {
  color: var(--app-success);
}

.node-status-offline {
  color: var(--app-warning);
}

.node-status-disabled,
.node-status-unknown {
  color: var(--app-text-muted);
}

.node-cache-badge {
  min-width: 0;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: 0.625rem;
  font-weight: 600;
  letter-spacing: 0.04em;
  line-height: 1.2;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-cache-badge-hit,
.node-cache-badge-stored {
  color: var(--app-success);
}

.node-cache-badge-miss,
.node-cache-badge-lookup {
  color: var(--app-accent);
}

.node-cache-badge-bypass,
.node-cache-badge-neutral {
  color: var(--app-text-muted);
}

:deep(.traffic-handle) {
  width: 2px;
  height: 18px;
  border: 0;
  border-radius: 999px;
  background: transparent;
  opacity: 0;
  pointer-events: none;
}

@media (prefers-reduced-motion: reduce) {
  .traffic-flow-node {
    transition: none;
  }
}
</style>
