<script setup lang="ts">
import { computed } from "vue";
import EmptyState from "@/components/kit/EmptyState.vue";
import {
  DIMENSION_TITLES,
  rankDimensionRows,
  type DiagnosticDimensionFilter,
  type DiagnosticDimensionKey,
} from "@/lib/diagnosticsWorkbench";
import { formatNumber } from "@/lib/dashboardStats";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import type {
  DashboardProxyDimensionSummary,
  GetDashboardDiagnosticsResponse,
} from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  diagnostics: GetDashboardDiagnosticsResponse;
  selectedDimension: DiagnosticDimensionFilter | null;
}>();

const emit = defineEmits<{
  (event: "inspect", key: DiagnosticDimensionKey, label: string, title: string): void;
}>();

const dimensionSections = computed(() => {
  const snapshot = props.diagnostics;
  const sections = [
    { key: "error" as const, rows: snapshot.errorKinds },
    { key: "listener" as const, rows: snapshot.problemListeners },
    { key: "route" as const, rows: snapshot.problemRoutes },
    { key: "target" as const, rows: snapshot.problemRouteTargets },
    { key: "agent" as const, rows: snapshot.problemAgents },
  ];
  return sections.filter((section) => section.rows.length).map((section) => ({
    ...section,
    title: DIMENSION_TITLES[section.key],
    rows: rankDimensionRows(section.rows),
  }));
});

function dimensionNonSuccess(row: DashboardProxyDimensionSummary): bigint {
  return row.clientError + row.serverError;
}

function dimensionSelected(key: DiagnosticDimensionKey, label: string): boolean {
  return props.selectedDimension?.key === key && props.selectedDimension.label === label;
}

function inspectionValue(value: string): string {
  return value ? diagnosticInspectionText(value) : "(empty)";
}
</script>

<template>
  <section class="dx-failures" aria-labelledby="failure-dimensions-heading">
    <div class="dx-section-heading">
      <div>
        <h2 id="failure-dimensions-heading">Failure map</h2>
        <p v-if="dimensionSections.length">Ranked by proxy failures, then 4xx/5xx, then request count.</p>
      </div>
    </div>

    <template v-for="section in dimensionSections" :key="section.key">
      <div class="dx-dimension" :class="{ 'dx-dimension--wide': section.key === 'error' || dimensionSections.length === 1 }">
        <h3>{{ section.title }}</h3>
        <div class="dx-dimension__columns" aria-hidden="true">
          <span>Value</span>
          <span>Failures</span>
          <span>4xx/5xx</span>
          <span>Requests</span>
        </div>
        <ol class="dimension-list">
          <li v-for="row in section.rows" :key="`${section.key}-${row.id.toString()}-${row.label}`">
            <button
              type="button"
              class="dimension-row"
              :class="{ 'dimension-row--selected': dimensionSelected(section.key, row.label) }"
              :aria-pressed="dimensionSelected(section.key, row.label)"
              @click="emit('inspect', section.key, row.label, section.title)"
            >
              <bdi class="dimension-name" dir="ltr" :title="inspectionValue(row.label)">{{ diagnosticExcerpt(row.label, 56).text }}</bdi>
              <span class="dimension-num" :class="{ 'dimension-num--failure': row.internalError > 0n }">
                <span class="dx-sr-only">Proxy failures </span>{{ formatNumber(row.internalError) }}
              </span>
              <span class="dimension-num" :class="{ 'dimension-num--non-success': dimensionNonSuccess(row) > 0n }">
                <span class="dx-sr-only">, non-success </span>{{ formatNumber(dimensionNonSuccess(row)) }}
              </span>
              <span class="dimension-num dimension-num--muted">
                <span class="dx-sr-only">, requests </span>{{ formatNumber(row.requests) }}
              </span>
            </button>
          </li>
        </ol>
      </div>
    </template>
    <EmptyState v-if="!dimensionSections.length" compact title="No failures in this window" class="dx-failures__empty" />
  </section>
</template>

<style scoped>
.dx-failures {
  display: grid;
  min-width: 0;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1rem;
}

.dx-failures > .dx-section-heading,
.dx-dimension--wide,
.dx-failures__empty {
  grid-column: 1 / -1;
}

.dx-dimension {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: 0.375rem;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  padding: 0.75rem 1rem;
}

.dx-failures__empty {
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
}

.dx-dimension h3 {
  margin: 0;
  color: var(--app-text);
  font-size: 0.875rem;
  font-weight: 600;
  padding-bottom: 0.25rem;
}

.dx-dimension__columns,
.dimension-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 4.5rem 4.5rem 4.5rem;
  column-gap: 0.5rem;
}

.dx-dimension__columns {
  padding: 0 0.25rem 0.25rem;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 500;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}

.dx-dimension__columns span:not(:first-child) {
  text-align: right;
}

.dimension-list {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
}

.dimension-row {
  width: 100%;
  min-width: 0;
  align-items: baseline;
  border: 0;
  border-top: 1px solid var(--app-border-subtle);
  background: transparent;
  padding: 0.5rem 0.25rem;
  color: var(--app-text);
  cursor: pointer;
  font: inherit;
  text-align: left;
  transition: background-color 150ms ease-out;
}

.dimension-row:hover {
  background: var(--app-hover, var(--app-panel));
}

.dimension-row--selected {
  background: var(--app-accent-soft);
  box-shadow: inset 3px 0 0 var(--app-accent);
}

.dimension-name {
  min-width: 0;
  overflow: hidden;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.dimension-num {
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.dimension-num--failure {
  color: var(--app-error);
  font-weight: 600;
}

.dimension-num--non-success {
  color: var(--app-warning);
  font-weight: 600;
}

.dimension-num--muted {
  color: var(--app-text-muted);
}

.dimension-row:focus-visible {
  outline: 2px solid var(--app-focus, var(--app-accent));
  outline-offset: -2px;
}

@media (max-width: 960px) {
  .dx-failures {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .dx-dimension {
    padding-inline: 0.75rem;
  }

  .dx-dimension__columns,
  .dimension-row {
    grid-template-columns: minmax(0, 1fr) 3.5rem 3.75rem 3.75rem;
    column-gap: 0.375rem;
  }

  .dx-dimension__columns {
    letter-spacing: 0;
  }

  /* Narrow screens wrap long runtime values to two lines instead of clipping early. */
  .dimension-name {
    display: -webkit-box;
    overflow-wrap: anywhere;
    white-space: normal;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
  }
}

@media (max-width: 420px) {
  .dx-dimension__columns,
  .dimension-row {
    grid-template-columns: minmax(0, 1fr) 3rem 3.5rem 3.25rem;
  }
}

@media (pointer: coarse) {
  .dimension-row {
    min-height: 44px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dimension-row {
    transition: none;
  }
}
</style>
