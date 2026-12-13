<script setup lang="ts">
import { computed, h } from "vue";
import { NButton, NDataTable } from "naive-ui";
import type { DataTableColumns } from "naive-ui";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import EmptyState from "@/components/kit/EmptyState.vue";
import {
  DIMENSION_TITLES,
  filterDiagnosticSamples,
  formatSampleTime,
  retrySampleLabel,
  sampleFacets,
  sampleRowClass,
  sampleStatusLabel,
  type DiagnosticDimensionFilter,
  type DiagnosticDimensionKey,
} from "@/lib/diagnosticsWorkbench";
import { formatBytes, formatDuration, statusTone } from "@/lib/dashboardStats";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import type { DashboardDiagnosticsSample } from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  samples: readonly DashboardDiagnosticsSample[];
  selectedDimension: DiagnosticDimensionFilter | null;
  sampleLimit: number;
  sampleOptions: readonly number[];
}>();

const emit = defineEmits<{
  (event: "update:sampleLimit", value: number): void;
  (event: "update:selectedDimension", value: DiagnosticDimensionFilter | null): void;
  (event: "inspect", key: DiagnosticDimensionKey, label: string, title: string): void;
  (event: "open-details", sample: DashboardDiagnosticsSample): void;
}>();

const sampleSelectOptions = computed(() => props.sampleOptions.map((option) => ({
  label: `${option.toString()} samples`,
  value: option,
})));

const filteredSamples = computed(() => filterDiagnosticSamples([...props.samples], props.selectedDimension));
const sampleFilterSummary = computed(() => {
  if (!props.selectedDimension) return `${props.samples.length.toString()} loaded samples`;
  return `${filteredSamples.value.length.toString()} of ${props.samples.length.toString()} loaded samples`;
});
const errorKindFacets = computed(() => sampleFacets([...props.samples], "error"));

const rowKeys = computed(() => {
  const keys = new WeakMap<DashboardDiagnosticsSample, string>();
  const seen = new Map<string, number>();
  for (const sample of props.samples) {
    const baseKey = sampleRowBaseKey(sample);
    const occurrence = seen.get(baseKey) ?? 0;
    seen.set(baseKey, occurrence + 1);
    keys.set(sample, `${baseKey}-${occurrence.toString()}`);
  }
  return keys;
});

const sampleColumns = computed<DataTableColumns<DashboardDiagnosticsSample>>(() => [
  {
    title: "Time",
    key: "time",
    width: 128,
    render: (sample) => h("span", { class: "dx-mono dx-muted" }, formatSampleTime(sample.occurredAtUnixMillis)),
  },
  {
    title: "Outcome",
    key: "outcome",
    width: 188,
    render: (sample) => h("span", { class: "diagnostic-outcome-cell" }, [
      h("span", { class: ["status-chip", `tone-${statusTone(sample.statusCode)}`] }, sampleStatusLabel(sample)),
      sample.errorKind ? attackerCell(sample.errorKind, 40, "diagnostic-error-kind") : h("span", { class: "dx-muted" }, "no proxy error"),
      sample.retryRuleId > 0n && (sample.retryCount > 0n || Boolean(sample.retryOutcome))
        ? h("span", { class: "diagnostic-retry-outcome" }, retrySampleLabel(sample))
        : null,
    ]),
  },
  {
    title: "Request",
    key: "request",
    width: 244,
    render: (sample) => {
      const method = diagnosticExcerpt(sample.method, 16);
      const host = diagnosticExcerpt(sample.host);
      const path = diagnosticExcerpt(sample.pathPrefix);
      return h("span", { class: "diagnostic-request-stack" }, [
        h("span", { class: "diagnostic-request-excerpt" }, [
          h("bdi", { class: "diagnostic-request-method", dir: "ltr" }, method.text),
          h("bdi", { class: "diagnostic-attacker-excerpt", dir: "ltr", title: inspectionValue(sample.host) }, host.text),
        ]),
        h("bdi", { class: "diagnostic-attacker-excerpt diagnostic-request-path", dir: "ltr", title: inspectionValue(sample.pathPrefix) }, path.text),
      ]);
    },
  },
  {
    title: "Resolved flow",
    key: "flow",
    width: 268,
    render: (sample) => h("span", { class: "diagnostic-flow-cell" }, [
      flowLine("Listener", sample.listenerLabel),
      flowLine("Route", sample.routeLabel),
      flowLine("Target", sample.routeTargetLabel),
      flowLine("Agent", sample.agentLabel),
    ]),
  },
  {
    title: "Duration",
    key: "duration",
    width: 84,
    align: "right",
    render: (sample) => h("span", { class: "dx-mono" }, formatDuration(sample.durationMs)),
  },
  {
    title: "Transfer",
    key: "transfer",
    width: 108,
    align: "right",
    render: (sample) => h("span", { class: "diagnostic-transfer" }, [
      h("span", `↓ ${formatBytes(sample.responseBytes)}`),
      h("span", `↑ ${formatBytes(sample.requestBytes)}`),
    ]),
  },
  {
    title: "Details",
    key: "details",
    width: 76,
    fixed: "right",
    render: (sample) => h(
      NButton,
      {
        quaternary: true,
        size: "small",
        "aria-label": `View diagnostic sample from ${formatSampleTime(sample.occurredAtUnixMillis)}`,
        onClick: () => emit("open-details", sample),
      },
      { default: () => "View" },
    ),
  },
]);

function attackerCell(value: string, limit = 72, extraClass = "") {
  return h("bdi", {
    class: ["diagnostic-attacker-excerpt", extraClass],
    dir: "ltr",
    title: inspectionValue(value),
  }, diagnosticExcerpt(value, limit).text);
}

function flowLine(label: string, value: string) {
  return h("span", { class: "diagnostic-flow-line" }, [
    h("span", { class: "diagnostic-flow-key" }, label),
    attackerCell(value, 52),
  ]);
}

function inspectionValue(value: string): string {
  return value ? diagnosticInspectionText(value) : "(empty)";
}

function sampleRowBaseKey(sample: DashboardDiagnosticsSample): string {
  return [
    sample.occurredAtUnixMillis.toString(),
    sample.method,
    sample.host,
    sample.pathPrefix,
    sample.statusCode.toString(),
    sample.errorKind,
    sample.retryRuleId.toString(),
    sample.retryCount.toString(),
    sample.retryOutcome,
    sample.retryErrorKind,
    sample.retryFailedAgentLabel,
    sample.listenerLabel,
    sample.routeLabel,
    sample.routeTargetLabel,
    sample.agentLabel,
    sample.durationMs.toString(),
    sample.requestBytes.toString(),
    sample.responseBytes.toString(),
  ].join("|");
}

function sampleRowKey(sample: DashboardDiagnosticsSample): string {
  return rowKeys.value.get(sample) ?? sampleRowBaseKey(sample);
}
</script>

<template>
  <section class="dx-samples" aria-labelledby="request-samples-heading">
    <div class="dx-section-heading diagnostics-samples-heading">
      <div>
        <h2 id="request-samples-heading">Request samples</h2>
      </div>
      <div class="sample-controls">
        <span class="sample-count" :class="{ 'sample-count--filtered': selectedDimension }">{{ sampleFilterSummary }}</span>
        <AccessibleSelect
          :value="sampleLimit"
          accessible-label="Loaded diagnostic sample limit"
          class="sample-select"
          size="small"
          :options="sampleSelectOptions"
          @update:value="(value: number) => emit('update:sampleLimit', value)"
        />
      </div>
    </div>

    <div v-if="selectedDimension" class="sample-filter" role="status">
      <span>Exact filter · {{ selectedDimension.title }}</span>
      <bdi dir="ltr" :title="inspectionValue(selectedDimension.label)">{{ inspectionValue(selectedDimension.label) }}</bdi>
      <NButton secondary size="small" attr-type="button" @click="emit('update:selectedDimension', null)">Show all loaded samples</NButton>
    </div>
    <div v-else-if="errorKindFacets.length" class="sample-facets">
      <span class="sample-facets__label">Error kinds in loaded samples</span>
      <ul>
        <li v-for="facet in errorKindFacets" :key="facet.label">
          <button type="button" class="sample-facet" @click="emit('inspect', 'error', facet.label, DIMENSION_TITLES.error)">
            <bdi dir="ltr" :title="inspectionValue(facet.label)">{{ diagnosticExcerpt(facet.label, 40).text }}</bdi>
            <span>{{ facet.count.toString() }}</span>
          </button>
        </li>
      </ul>
    </div>

    <div v-if="filteredSamples.length" class="diagnostics-table-shell">
      <NDataTable
        :columns="sampleColumns"
        :data="filteredSamples"
        :row-key="sampleRowKey"
        :row-class-name="sampleRowClass"
        :pagination="false"
        :bordered="false"
        :single-line="false"
        :scroll-x="1096"
        size="small"
      />
    </div>
    <EmptyState
      v-else
      compact
      class="diagnostics-table-shell"
      :title="samples.length ? 'No matching samples' : 'No failure or retry samples in this window'"
    />
  </section>
</template>

<style scoped>
.dx-samples {
  display: grid;
  min-width: 0;
  gap: 0.875rem;
}

.sample-controls {
  display: flex;
  flex: none;
  align-items: center;
  gap: 0.75rem;
}

.sample-count {
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  white-space: nowrap;
}

.sample-count--filtered {
  color: var(--app-accent);
  font-weight: 600;
}

.sample-select {
  width: 11rem;
}

.sample-filter {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.125rem 0.75rem;
  align-items: center;
  border: 1px solid color-mix(in srgb, var(--app-accent) 40%, var(--app-border));
  border-left: 3px solid var(--app-accent);
  border-radius: 6px;
  background: var(--app-accent-soft);
  padding: 0.5rem 0.75rem;
}

.sample-filter > span {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.sample-filter bdi {
  min-width: 0;
  overflow: hidden;
  direction: ltr;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.sample-filter :deep(.n-button) {
  grid-column: 2;
  grid-row: 1 / span 2;
}

.sample-facets {
  display: grid;
  gap: 0.5rem;
}

.sample-facets__label {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.sample-facets ul {
  display: flex;
  flex-wrap: wrap;
  gap: 0.375rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.sample-facet {
  display: inline-flex;
  max-width: 100%;
  align-items: center;
  gap: 0.5rem;
  border: 1px solid var(--app-border);
  border-radius: 4px;
  background: var(--app-panel);
  padding: 0.25rem 0.5rem;
  color: var(--app-text);
  cursor: pointer;
  font: inherit;
  transition: border-color 150ms ease-out;
}

.sample-facet:hover {
  border-color: var(--app-accent);
}

.sample-facet bdi {
  min-width: 0;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.sample-facet span {
  color: var(--app-error);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  font-weight: 600;
}

.diagnostics-table-shell {
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  overflow-x: auto;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
}

.diagnostics-table-shell :deep(.n-data-table) {
  min-width: 0;
}

.diagnostics-table-shell :deep(.dx-sample-row td:first-child) {
  box-shadow: inset 3px 0 0 transparent;
}

.diagnostics-table-shell :deep(.dx-sample-row--failure td:first-child) {
  box-shadow: inset 3px 0 0 var(--app-error);
}

.diagnostics-table-shell :deep(.dx-sample-row--server td:first-child) {
  box-shadow: inset 3px 0 0 color-mix(in srgb, var(--app-error) 55%, transparent);
}

.diagnostics-table-shell :deep(.dx-sample-row--client td:first-child) {
  box-shadow: inset 3px 0 0 var(--app-warning);
}

.diagnostics-table-shell :deep(.diagnostic-request-stack),
.diagnostics-table-shell :deep(.diagnostic-flow-cell),
.diagnostics-table-shell :deep(.diagnostic-transfer) {
  display: grid;
  min-width: 0;
  gap: 0.25rem;
}

.diagnostics-table-shell :deep(.diagnostic-outcome-cell) {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
  justify-items: start;
  align-items: center;
  gap: 0.25rem 0.5rem;
}

.diagnostics-table-shell :deep(.diagnostic-attacker-excerpt.diagnostic-error-kind) {
  display: -webkit-box;
  max-width: 100%;
  white-space: normal;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  color: var(--app-error);
  font-weight: 600;
}

.diagnostics-table-shell :deep(.diagnostic-request-path) {
  color: var(--app-text-muted);
}

.diagnostics-table-shell :deep(.diagnostic-retry-outcome) {
  grid-column: 1 / -1;
  color: var(--app-accent);
  font-family: var(--font-mono);
  font-size: 0.75rem;
}

.diagnostics-table-shell :deep(.diagnostic-flow-line) {
  display: grid;
  min-width: 0;
  grid-template-columns: 3.5rem minmax(0, 1fr);
  gap: 0.5rem;
  align-items: baseline;
}

.diagnostics-table-shell :deep(.diagnostic-flow-key) {
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.diagnostics-table-shell :deep(.diagnostic-transfer) {
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.75rem;
}

.diagnostics-table-shell :deep(.diagnostic-request-excerpt) {
  display: grid;
  min-width: 0;
  grid-template-columns: max-content minmax(0, 1fr);
  align-items: baseline;
  gap: 0.5rem;
}

.diagnostics-table-shell :deep(.diagnostic-request-method) {
  color: var(--app-text);
  direction: ltr;
  font-family: var(--font-mono);
  font-size: 0.75rem;
  font-weight: 700;
  unicode-bidi: isolate;
}

.diagnostics-table-shell :deep(.dx-mono) {
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
}

.sample-facet:focus-visible {
  outline: 2px solid var(--app-focus, var(--app-accent));
  outline-offset: -2px;
}

@media (max-width: 860px) {
  .diagnostics-samples-heading {
    display: grid;
  }

  .sample-controls {
    display: grid;
    grid-template-columns: 1fr;
    gap: 0.5rem;
    width: 100%;
  }

  .sample-select {
    width: 100%;
  }
}

@media (pointer: coarse) {
  .sample-controls :deep(.n-base-selection),
  .sample-facet,
  .sample-filter :deep(.n-button),
  .diagnostics-table-shell :deep(.n-button) {
    min-height: 44px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .sample-facet {
    transition: none;
  }
}
</style>
