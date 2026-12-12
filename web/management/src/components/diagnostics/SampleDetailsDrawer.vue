<script setup lang="ts">
import { computed } from "vue";
import { NButton, NDrawer, NDrawerContent } from "naive-ui";
import {
  DIMENSION_TITLES,
  formatSampleTime,
  sampleRowClass,
  sampleStatusLabel,
  type DiagnosticDimensionKey,
} from "@/lib/diagnosticsWorkbench";
import { formatBytes, formatDuration, statusTone } from "@/lib/dashboardStats";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import { editorDrawerWidth } from "@/lib/naiveUi";
import type { DashboardDiagnosticsSample } from "@/gen/proto/p2pstream/v1/management_pb";

type DetailFilter = Readonly<{ key: DiagnosticDimensionKey; label: string; title: string }>;
type DetailField = Readonly<{
  label: string;
  value: string;
  filter?: DetailFilter;
}>;

const props = defineProps<{
  show: boolean;
  sample: DashboardDiagnosticsSample | null;
}>();

const emit = defineEmits<{
  (event: "update:show", show: boolean): void;
  (event: "filter", filter: DetailFilter): void;
}>();

const groups = computed(() => {
  const sample = props.sample;
  if (!sample) return [];
  const result: Array<{ title: string; fields: DetailField[] }> = [
    {
      title: "Request",
      fields: [
        {
          label: "Occurred",
          value: `${formatSampleTime(sample.occurredAtUnixMillis)} · ${sample.occurredAtUnixMillis.toString()} ms since epoch`,
        },
        { label: "Method", value: inspectionValue(sample.method) },
        { label: "Host", value: inspectionValue(sample.host) },
        { label: "Path prefix", value: inspectionValue(sample.pathPrefix) },
      ],
    },
    {
      title: "Outcome",
      fields: [
        { label: "Status", value: sampleStatusLabel(sample) },
        { label: "Error kind", value: inspectionValue(sample.errorKind), filter: filterFor("error", sample.errorKind) },
        { label: "Duration", value: formatDuration(sample.durationMs) },
        { label: "Downloaded", value: formatBytes(sample.responseBytes) },
        { label: "Uploaded", value: formatBytes(sample.requestBytes) },
      ],
    },
    {
      title: "Resolved flow",
      fields: [
        { label: "Listener", value: inspectionValue(sample.listenerLabel), filter: filterFor("listener", sample.listenerLabel) },
        { label: "Route", value: inspectionValue(sample.routeLabel), filter: filterFor("route", sample.routeLabel) },
        { label: "Target", value: inspectionValue(sample.routeTargetLabel), filter: filterFor("target", sample.routeTargetLabel) },
        { label: "Agent", value: inspectionValue(sample.agentLabel), filter: filterFor("agent", sample.agentLabel) },
      ],
    },
    {
      title: "Retry",
      fields: [
        { label: "Retry rule", value: sample.retryRuleId > 0n ? `#${sample.retryRuleId.toString()}` : "(none)" },
        { label: "Retry attempts", value: sample.retryCount.toString() },
        { label: "Retry outcome", value: inspectionValue(sample.retryOutcome) },
        { label: "First retry error", value: inspectionValue(sample.retryErrorKind), filter: filterFor("retry-error", sample.retryErrorKind) },
        { label: "First failed agent", value: inspectionValue(sample.retryFailedAgentLabel), filter: filterFor("retry-agent", sample.retryFailedAgentLabel) },
      ],
    },
  ];
  return result;
});

function filterFor(key: DiagnosticDimensionKey, label: string): DetailFilter | undefined {
  return label ? { key, label, title: DIMENSION_TITLES[key] } : undefined;
}

function inspectionValue(value: string): string {
  return value ? diagnosticInspectionText(value) : "(empty)";
}
</script>

<template>
  <NDrawer
    :show="show"
    placement="right"
    :width="editorDrawerWidth('36rem')"
    aria-label="Diagnostic sample details"
    class="editor-drawer diagnostic-sample-drawer"
    @update:show="(value: boolean) => emit('update:show', value)"
  >
    <NDrawerContent title="Diagnostic sample details" closable>
      <div v-if="sample" class="diagnostic-sample-details">
        <div class="diagnostic-sample-summary" :class="sampleRowClass(sample)">
          <span class="status-chip" :class="`tone-${statusTone(sample.statusCode)}`">{{ sampleStatusLabel(sample) }}</span>
          <bdi dir="ltr" class="diagnostic-sample-summary__error">{{ sample.errorKind ? diagnosticExcerpt(sample.errorKind, 48).text : "no proxy error" }}</bdi>
          <span class="dx-mono dx-muted">{{ formatSampleTime(sample.occurredAtUnixMillis) }} · {{ formatDuration(sample.durationMs) }}</span>
        </div>
        <p class="diagnostic-sample-details__note">
          Values are complete. Backslashes and invisible control or formatting characters are shown in a reversible escaped form.
        </p>
        <section v-for="group in groups" :key="group.title" class="diagnostic-detail-group">
          <h5>{{ group.title }}</h5>
          <dl>
            <div v-for="field in group.fields" :key="field.label">
              <dt>{{ field.label }}</dt>
              <dd>
                <bdi dir="ltr">{{ field.value }}</bdi>
                <NButton
                  v-if="field.filter"
                  quaternary
                  size="tiny"
                  attr-type="button"
                  class="diagnostic-detail-filter"
                  :aria-label="`Filter samples by this ${field.label.toLowerCase()}`"
                  @click="emit('filter', field.filter)"
                >
                  Filter
                </NButton>
              </dd>
            </div>
          </dl>
        </section>
      </div>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.diagnostic-sample-details {
  display: grid;
  gap: 1rem;
}

.diagnostic-sample-details :is(h5, p) {
  margin: 0;
}

.diagnostic-sample-summary {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  gap: 0.375rem 0.75rem;
  align-items: center;
  border: 1px solid var(--app-border);
  border-left: 3px solid var(--app-border);
  border-radius: 6px;
  padding: 0.75rem;
}

.diagnostic-sample-summary.dx-sample-row--failure { border-left-color: var(--app-error); }
.diagnostic-sample-summary.dx-sample-row--server { border-left-color: color-mix(in srgb, var(--app-error) 55%, transparent); }
.diagnostic-sample-summary.dx-sample-row--client { border-left-color: var(--app-warning); }

.diagnostic-sample-summary__error {
  min-width: 0;
  overflow: hidden;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.diagnostic-sample-summary > .dx-mono {
  grid-column: 1 / -1;
  font-size: 0.75rem;
}

.diagnostic-sample-details__note {
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.55;
}

.diagnostic-detail-group {
  display: grid;
  gap: 0.25rem;
}

.diagnostic-detail-group h5 {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 600;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}

.diagnostic-sample-details dl {
  display: grid;
  margin: 0;
}

.diagnostic-sample-details dl > div {
  display: grid;
  min-width: 0;
  grid-template-columns: 8.5rem minmax(0, 1fr);
  gap: 0.25rem 0.75rem;
  border-top: 1px solid var(--app-border-subtle);
  padding-block: 0.5rem;
}

.diagnostic-sample-details dt {
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  font-weight: 500;
}

.diagnostic-sample-details dd {
  display: flex;
  min-width: 0;
  align-items: flex-start;
  gap: 0.5rem;
  margin: 0;
}

.diagnostic-sample-details dd bdi {
  display: block;
  min-width: 0;
  max-height: 12rem;
  flex: 1;
  overflow: auto;
  color: var(--app-text);
  direction: ltr;
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  line-height: 1.55;
  overflow-wrap: anywhere;
  unicode-bidi: isolate;
  white-space: pre-wrap;
}

.diagnostic-detail-filter {
  flex: none;
}

@media (max-width: 640px) {
  .diagnostic-sample-details dl > div {
    grid-template-columns: 1fr;
  }
}

@media (pointer: coarse) {
  .diagnostic-detail-filter {
    min-height: 44px;
  }
}
</style>
