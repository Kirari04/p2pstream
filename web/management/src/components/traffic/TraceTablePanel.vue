<script setup lang="ts">
import { computed, h, ref } from "vue";
import { NButton, NDataTable, NInput } from "naive-ui";
import type { DataTableColumns } from "naive-ui";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import { isTerminalStage } from "@/lib/trafficTraceStore";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import {
  isProblemTraceRequest,
  traceMatchesNodeFilter,
  traceRequestOutcome,
  type TrafficFlowNodeFilter,
} from "@/lib/trafficFlowSummary";
import type { TraceRenderStats, TraceRequest, TraceRequestView } from "@/types/trafficTrace";
import type { TrafficRequestPathCacheEntry } from "@/lib/trafficFlowLayout";

const props = defineProps<{
  requests: readonly TraceRequestView[];
  renderStats: TraceRenderStats;
  nodeFilter: TrafficFlowNodeFilter | null;
  idleReason: string;
  /** Bumps whenever the trace store publishes a snapshot, for re-filtering. */
  snapshotVersion: number;
  resolveRequest: (requestId: string) => TraceRequest | null | undefined;
  requestPath: (request: TraceRequest) => TrafficRequestPathCacheEntry;
}>();

const emit = defineEmits<{
  (event: "open-details", requestId: string): void;
  (event: "clear-node-filter"): void;
  (event: "clear-traces"): void;
}>();

const traceSearch = ref("");
const traceFilter = ref<"all" | "problems" | "in-flight" | "completed">("all");
const regionElement = ref<HTMLElement | null>(null);

const traceFilterOptions = [
  { label: "All traces", value: "all" },
  { label: "Problems", value: "problems" },
  { label: "In flight", value: "in-flight" },
  { label: "Completed", value: "completed" },
];

const filteredRequests = computed(() => {
  props.snapshotVersion;
  const query = traceSearch.value.trim().toLocaleLowerCase();
  const activeNodeFilter = props.nodeFilter;
  return props.requests.filter((view) => {
    const request = props.resolveRequest(view.requestId);
    if (activeNodeFilter && (!request || !traceMatchesNodeFilter(request, props.requestPath(request), activeNodeFilter))) return false;
    if (traceFilter.value === "problems" && !isProblemTraceRequest(request)) return false;
    if (traceFilter.value === "in-flight" && (!request || isTerminalStage(request.stage))) return false;
    if (traceFilter.value === "completed" && (!request || !isTerminalStage(request.stage))) return false;
    if (!query) return true;
    return [view.methodLabel, view.pathLabel, view.requestIdLabel, view.flowLabel, view.stageLabel, view.statusLabel]
      .some((value) => value.toLocaleLowerCase().includes(query));
  });
});

const tableSummary = computed(() => {
  const stats = props.renderStats;
  if (stats.sampledEvents || stats.sampledRequests) {
    return `Sampled under load: ${numberLabel(stats.sampledEvents)} events / ${numberLabel(stats.sampledRequests)} requests omitted from rendering.`;
  }
  if (!stats.retainedRequests) return "";
  const retained = numberLabel(stats.retainedRequests);
  if (stats.renderedTableRows === stats.retainedRequests) return `${retained} retained`;
  return `${numberLabel(stats.renderedTableRows)} of ${retained} retained`;
});

const nodeFilterDescription = computed(() => {
  if (!props.nodeFilter) return "";
  return props.nodeFilter.mode === "stopped" ? "Problem traces that stopped at" : "Traces that reached";
});

const traceColumns = computed<DataTableColumns<TraceRequestView>>(() => [
  {
    title: "Status",
    key: "status",
    width: 96,
    render: (request) => h("span", { class: ["mono-text copy-xs weight-semibold trace-status-cell", request.statusClass] }, request.statusLabel),
  },
  {
    title: "Request",
    key: "request",
    minWidth: 260,
    render: (request) => h("div", [
      h("div", { class: "layout-row align-center space-sm" }, [
        h("bdi", { class: "round-sm framed frame-standard pad-x-xs pad-y-2xs mono-text copy-2xs base-text trace-hostile-value", dir: "ltr" }, diagnosticExcerpt(request.methodLabel, 18).text),
        h("bdi", { class: "max-token-width clip-text mono-text copy-xs base-text trace-hostile-value", dir: "ltr" }, diagnosticExcerpt(request.pathLabel).text),
      ]),
      h("bdi", { class: "margin-top-xs max-trace-width clip-text mono-text copy-2xs muted-text trace-hostile-value", dir: "ltr" }, diagnosticExcerpt(request.requestIdLabel).text),
    ]),
  },
  {
    title: "Flow",
    key: "flow",
    minWidth: 260,
    render: (request) => h("div", [
      h("bdi", { class: "copy-xs base-text trace-hostile-value trace-flow-label", dir: "ltr" }, diagnosticExcerpt(request.flowLabel, 112).text),
      h("p", { class: "margin-top-xs copy-2xs muted-text" }, `${request.stageLabel}${request.sampledEventCount ? ` / sampled ${numberLabel(request.sampledEventCount)}` : ""}`),
    ]),
  },
  {
    title: "Duration",
    key: "duration",
    width: 120,
    align: "right",
    render: (request) => h("span", { class: "mono-text copy-xs muted-text tabular-value" }, request.durationLabel),
  },
]);

function numberLabel(value: number): string {
  return new Intl.NumberFormat().format(value);
}

function traceRowKey(request: TraceRequestView): string {
  return request.requestId;
}

function traceRowProps(request: TraceRequestView) {
  const stored = props.resolveRequest(request.requestId);
  const outcome = stored ? traceRequestOutcome(stored) : "in-flight";
  return {
    class: ["interactive-cursor", `trace-row--${outcome}`],
    role: "button",
    tabindex: 0,
    "aria-label": `Open trace details for ${diagnosticInspectionText(request.requestIdLabel)}`,
    onClick: () => emit("open-details", request.requestId),
    onKeydown: (event: KeyboardEvent) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      emit("open-details", request.requestId);
    },
  };
}

function focusRegion() {
  const region = regionElement.value;
  if (!region) return;
  const reduceMotion = typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  region.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth", block: "start" });
  region.focus({ preventScroll: true });
}

function clearTraces() {
  emit("clear-traces");
  regionElement.value?.focus({ preventScroll: true });
}

defineExpose({ focusRegion });
</script>

<template>
  <section
    ref="regionElement"
    class="traffic-traces"
    aria-labelledby="traffic-traces-title"
    tabindex="-1"
  >
    <div class="traffic-table-heading">
      <div class="traffic-table-heading__title">
        <h2 id="traffic-traces-title">Recent traces</h2>
        <span v-if="tableSummary">{{ tableSummary }}</span>
      </div>
      <div class="traffic-table-tools">
        <NInput
          v-model:value="traceSearch"
          clearable
          size="small"
          :input-props="{ 'aria-label': 'Search recent traces' }"
          placeholder="Search request, flow, or status"
        />
        <AccessibleSelect
          v-model:value="traceFilter"
          accessible-label="Filter recent traces"
          class="traffic-filter-select"
          size="small"
          :options="traceFilterOptions"
        />
        <NButton
          v-if="renderStats.retainedRequests"
          quaternary
          size="small"
          attr-type="button"
          @click="clearTraces"
        >
          Clear traces
        </NButton>
      </div>
    </div>

    <div v-if="nodeFilter" class="traffic-node-filter" role="status">
      <span>
        {{ nodeFilterDescription }}
        <bdi dir="ltr" class="traffic-node-filter__label">{{ nodeFilter.nodeLabel }}</bdi>{{ " " }}<span class="traffic-node-filter__count">· {{ numberLabel(filteredRequests.length) }} shown</span>
      </span>
      <NButton text size="small" attr-type="button" type="primary" @click="emit('clear-node-filter')">Show all traces</NButton>
    </div>

    <NDataTable
      v-if="filteredRequests.length"
      :columns="traceColumns"
      :data="filteredRequests"
      :row-key="traceRowKey"
      :row-props="traceRowProps"
      :pagination="false"
      :bordered="false"
      :single-line="false"
      :scroll-x="760"
      size="small"
    />
    <p v-else class="traffic-empty-state" role="status">
      {{ requests.length ? "No matching traces." : idleReason }}
    </p>
  </section>
</template>

<style scoped>
.traffic-traces {
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  scroll-margin-top: calc(var(--topbar-height) + 1rem);
}

.traffic-traces:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: 2px;
}

.traffic-table-heading {
  display: grid;
  gap: 0.5rem 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  padding: 0.5rem 1rem;
}

.traffic-table-heading__title {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.25rem 0.625rem;
  min-width: 0;
}

.traffic-table-heading h2 {
  margin: 0;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
}

.traffic-table-heading__title span {
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.traffic-table-tools {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  min-width: 0;
}

.traffic-filter-select {
  width: 8.5rem;
}

.traffic-table-tools :deep(.n-input) {
  width: min(100%, 15rem);
}

.traffic-node-filter {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  box-shadow: inset 3px 0 0 var(--app-accent);
  background: var(--app-accent-soft);
  padding: 0.625rem 1.25rem;
  color: var(--app-text);
  font-size: 0.875rem;
}

.traffic-node-filter > span {
  min-width: 0;
  overflow-wrap: anywhere;
}

.traffic-node-filter__label {
  font-family: var(--font-mono);
  font-weight: 600;
  direction: ltr;
  unicode-bidi: isolate;
}

.traffic-node-filter__count {
  color: var(--app-text-muted);
  font-variant-numeric: tabular-nums;
}

.traffic-traces :deep(.trace-row--problem td:first-child) {
  box-shadow: inset 3px 0 0 var(--app-error);
}

.traffic-empty-state {
  margin: 0;
  padding: 0.75rem 1rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.traffic-traces :deep(.trace-hostile-value) {
  direction: ltr;
  unicode-bidi: isolate;
}

.traffic-traces :deep(.trace-flow-label) {
  display: block;
  overflow-wrap: anywhere;
}

.traffic-traces :deep(.tabular-value) {
  font-variant-numeric: tabular-nums;
}

@media (min-width: 900px) {
  .traffic-table-heading {
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
  }

  .traffic-table-tools {
    flex-wrap: nowrap;
    align-items: center;
  }

  .traffic-table-tools :deep(.n-input) {
    width: 15rem;
  }
}

@media (max-width: 640px) {
  .traffic-node-filter {
    padding-inline: 1rem;
  }
}

@media (pointer: coarse) {
  .traffic-node-filter :deep(.n-button),
  .traffic-table-tools :deep(.n-button),
  .traffic-table-tools :deep(.n-input),
  .traffic-table-tools :deep(.n-base-selection) {
    min-height: 44px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .traffic-traces {
    scroll-behavior: auto;
  }
}
</style>
