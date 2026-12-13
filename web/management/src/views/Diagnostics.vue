<script setup lang="ts">
import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { RefreshCw } from "@lucide/vue";
import { NAlert, NButton, NButtonGroup, NSkeleton } from "naive-ui";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";
import StatusDot, { type StatusTone } from "@/components/kit/StatusDot.vue";
import RetryHealthPanel from "@/components/RetryHealthPanel.vue";
import DiagnosticsOverviewSection from "@/components/diagnostics/DiagnosticsOverviewSection.vue";
import FailureMapSection from "@/components/diagnostics/FailureMapSection.vue";
import SampleDetailsDrawer from "@/components/diagnostics/SampleDetailsDrawer.vue";
import SampleExplorerSection from "@/components/diagnostics/SampleExplorerSection.vue";
import "@/components/diagnostics/diagnostics.css";
import { useManagementClient } from "@/composables/useManagementClient";
import {
  selectedEnvironmentIdKey,
  selectedEnvironmentLabelKey,
} from "@/composables/managementContextKeys";
import type {
  DashboardDiagnosticsSample,
  GetDashboardDiagnosticsResponse,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { diagnosticInspectionText } from "@/lib/diagnosticText";
import {
  DIAGNOSTICS_SECTIONS,
  diagnosticsFreshness,
  formatClockTime,
  formatSampleTime,
  normalizeDiagnosticsSection,
  type DiagnosticDimensionFilter,
  type DiagnosticDimensionKey,
  type DiagnosticsSectionKey,
} from "@/lib/diagnosticsWorkbench";

type WindowLabel = "5m" | "1h" | "24h" | "30d";

const managementClient = useManagementClient();
const route = useRoute();
const router = useRouter();
const selectedEnvironmentId = inject(selectedEnvironmentIdKey, computed(() => "0"));
const selectedEnvironmentLabel = inject(selectedEnvironmentLabelKey, computed(() => "Local"));
const windowLabels: WindowLabel[] = ["5m", "1h", "24h", "30d"];
const diagnosticsTabSections: PageTabSection[] = DIAGNOSTICS_SECTIONS.map((section) => ({
  key: section.key,
  label: section.label,
  path: section.path,
}));
const sampleOptions = [25, 50, 100];

const selectedWindowLabel = ref<WindowLabel>("1h");
const sampleLimit = ref(25);
const diagnostics = ref<GetDashboardDiagnosticsResponse | null>(null);
const isLoading = ref(false);
const error = ref("");
const selectedSample = ref<DashboardDiagnosticsSample | null>(null);
const isSampleDetailsOpen = ref(false);
const selectedDimension = ref<DiagnosticDimensionFilter | null>(null);
const nowMillis = ref(Date.now());
let requestSequence = 0;
let clockTimer: ReturnType<typeof setInterval> | undefined;

const activeDiagnosticsSection = computed<DiagnosticsSectionKey>(() => normalizeDiagnosticsSection(route.params.section));
const recentSamples = computed(() => diagnostics.value?.recentSamples ?? []);
const isInitialLoading = computed(() => isLoading.value && !diagnostics.value);
const generatedAtLabel = computed(() => diagnostics.value ? formatSampleTime(diagnostics.value.generatedAtUnixMillis) : "Not loaded");
const freshness = computed(() => diagnosticsFreshness(diagnostics.value?.generatedAtUnixMillis, nowMillis.value, selectedWindowLabel.value));
const snapshotStatus = computed<{ tone: StatusTone; label: string }>(() => {
  if (isLoading.value) return { tone: "info", label: diagnostics.value ? "Refreshing" : "Loading" };
  if (error.value) return { tone: "error", label: "Refresh failed" };
  if (!diagnostics.value) return { tone: "neutral", label: "Awaiting snapshot" };
  if (freshness.value.stale) return { tone: "warning", label: `Stale · generated ${freshness.value.ageLabel}` };
  return { tone: "neutral", label: `Generated ${freshness.value.ageLabel}` };
});
const windowRangeLabel = computed(() => {
  const snapshot = diagnostics.value;
  if (!snapshot) return "";
  const withDate = selectedWindowLabel.value === "24h" || selectedWindowLabel.value === "30d";
  return `${formatClockTime(snapshot.sinceUnixMillis, withDate)} → ${formatClockTime(snapshot.generatedAtUnixMillis, withDate)}`;
});

async function loadDiagnostics(clearCurrent = false) {
  const sequence = ++requestSequence;
  if (clearCurrent) diagnostics.value = null;
  isLoading.value = true;
  error.value = "";
  try {
    const resp = await managementClient.getDashboardDiagnostics({
      windowLabel: selectedWindowLabel.value,
      sampleLimit: BigInt(sampleLimit.value),
    });
    if (sequence !== requestSequence) return;
    diagnostics.value = resp;
    nowMillis.value = Date.now();
  } catch (err) {
    if (sequence !== requestSequence) return;
    error.value = err instanceof Error ? err.message : String(err);
  } finally {
    if (sequence === requestSequence) {
      isLoading.value = false;
    }
  }
}

watch(selectedWindowLabel, () => {
  selectedDimension.value = null;
  void loadDiagnostics(true);
});

watch(sampleLimit, () => {
  void loadDiagnostics(true);
});

// Diagnostics are environment-scoped: a snapshot from one environment must not
// remain on screen as if it described another.
watch(selectedEnvironmentId, () => {
  selectedDimension.value = null;
  isSampleDetailsOpen.value = false;
  selectedSample.value = null;
  void loadDiagnostics(true);
});

onMounted(() => {
  void loadDiagnostics();
  clockTimer = setInterval(() => {
    nowMillis.value = Date.now();
  }, 5000);
});

onBeforeUnmount(() => {
  if (clockTimer) clearInterval(clockTimer);
});

function openSampleDetails(sample: DashboardDiagnosticsSample) {
  selectedSample.value = sample;
  isSampleDetailsOpen.value = true;
}

async function inspectDimensionLabel(key: DiagnosticDimensionKey, label: string, title: string) {
  selectedDimension.value = { key, label, title };
  if (activeDiagnosticsSection.value !== "samples") {
    await router.push("/monitor/diagnostics/samples");
  }
}

async function filterFromDetail(filter: DiagnosticDimensionFilter) {
  isSampleDetailsOpen.value = false;
  await inspectDimensionLabel(filter.key, filter.label, filter.title);
}
</script>

<template>
  <div class="diagnostics-page">
    <header class="dx-header">
      <div class="dx-heading">
        <h1>Diagnostics</h1>
        <div class="dx-scope" role="group" aria-label="Snapshot scope">
          <bdi v-if="selectedEnvironmentId !== '0'" class="dx-scope__environment" dir="ltr" :title="selectedEnvironmentLabel">{{ selectedEnvironmentLabel }}</bdi>
          <span v-if="diagnostics" class="dx-scope__range">{{ windowRangeLabel }}</span>
          <StatusDot role="status" :tone="snapshotStatus.tone" :label="snapshotStatus.label" />
        </div>
      </div>
      <div class="dx-header__controls">
        <NButtonGroup class="window-tabs" role="group" aria-label="Diagnostics window" size="small">
          <NButton
            v-for="label in windowLabels"
            :key="label"
            attr-type="button"
            :aria-pressed="selectedWindowLabel === label"
            :type="selectedWindowLabel === label ? 'primary' : 'default'"
            @click="selectedWindowLabel = label"
          >
            {{ label }}
          </NButton>
        </NButtonGroup>
        <NButton quaternary size="small" attr-type="button" :loading="isLoading && Boolean(diagnostics)" @click="loadDiagnostics(false)">
          <template #icon><RefreshCw class="icon-sm" aria-hidden="true" /></template>
          Refresh snapshot
        </NButton>
      </div>
    </header>

    <PageTabs
      class="diagnostics-section-tabs"
      :sections="diagnosticsTabSections"
      label="Diagnostics sections"
    />

    <NAlert v-if="error" :type="diagnostics ? 'warning' : 'error'" :show-icon="false">
      <div class="diagnostics-alert">
        <div>
          <strong>{{ diagnostics ? "Refresh failed. Showing the last server snapshot." : "Diagnostics could not be loaded." }}</strong>
          <bdi dir="ltr">{{ diagnosticInspectionText(error) }}</bdi>
          <small v-if="diagnostics">Snapshot generated {{ generatedAtLabel }}.</small>
        </div>
        <NButton secondary size="small" attr-type="button" @click="loadDiagnostics(false)">Retry</NButton>
      </div>
    </NAlert>

    <section v-if="isInitialLoading" class="diagnostics-skeleton" aria-label="Loading diagnostics" aria-busy="true">
      <NSkeleton text width="12rem" :height="19" />
    </section>

    <template v-else-if="diagnostics">
      <DiagnosticsOverviewSection
        v-if="activeDiagnosticsSection === 'overview'"
        :diagnostics="diagnostics"
        :is-loading="isLoading"
        @inspect="inspectDimensionLabel"
      />

      <RetryHealthPanel
        v-if="activeDiagnosticsSection === 'retries'"
        :retry-health="diagnostics.retryHealth"
        :retry-trend="diagnostics.retryTrend"
        :retry-rules="diagnostics.retryRules"
        :retry-failed-agents="diagnostics.retryFailedAgents"
        :retry-error-kinds="diagnostics.retryErrorKinds"
        :generated-at-unix-millis="diagnostics.generatedAtUnixMillis"
        :window-label="selectedWindowLabel"
        :selected-filter="selectedDimension"
        @select-dimension="inspectDimensionLabel"
      />

      <FailureMapSection
        v-if="activeDiagnosticsSection === 'failures'"
        :diagnostics="diagnostics"
        :selected-dimension="selectedDimension"
        @inspect="inspectDimensionLabel"
      />

      <SampleExplorerSection
        v-if="activeDiagnosticsSection === 'samples'"
        v-model:sample-limit="sampleLimit"
        v-model:selected-dimension="selectedDimension"
        :samples="recentSamples"
        :sample-options="sampleOptions"
        @inspect="inspectDimensionLabel"
        @open-details="openSampleDetails"
      />
    </template>

    <SampleDetailsDrawer
      v-model:show="isSampleDetailsOpen"
      :sample="selectedSample"
      @filter="filterFromDetail"
    />
  </div>
</template>

<style scoped>
.diagnostics-page {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-width: 0;
  gap: 1rem;
}

.dx-header,
.dx-heading,
.dx-scope,
.dx-header__controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  min-width: 0;
}

.dx-header {
  justify-content: space-between;
  gap: 0.5rem 1rem;
}

.dx-heading {
  gap: 0.375rem 0.875rem;
}

.dx-heading h1 {
  margin: 0;
  color: var(--app-text);
  font-size: 1.1875rem;
  font-weight: 600;
  letter-spacing: -0.015em;
  line-height: 1.3;
}

.dx-header__controls,
.dx-scope {
  gap: 0.375rem 0.75rem;
}

.window-tabs :deep(.n-button) {
  min-width: 2.625rem;
}

.dx-scope {
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.dx-scope__environment {
  max-width: 22ch;
  overflow: hidden;
  color: var(--app-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dx-scope__range {
  font-variant-numeric: tabular-nums;
}

/* ---------- Status messaging ---------- */

.diagnostics-alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
}

.diagnostics-alert > div {
  display: grid;
  min-width: 0;
  gap: 0.25rem;
}

.diagnostics-alert bdi,
.diagnostics-alert small {
  direction: ltr;
  color: inherit;
  font-size: 0.75rem;
  overflow-wrap: anywhere;
  unicode-bidi: isolate;
}

.diagnostics-skeleton {
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  padding: 0.75rem 1rem;
}

@media (pointer: coarse) {
  .dx-header__controls :deep(.n-button) {
    min-height: 44px;
  }
}
</style>
