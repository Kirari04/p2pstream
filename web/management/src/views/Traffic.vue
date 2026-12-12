<script setup lang="ts">
import { computed, inject, nextTick, ref, watch } from "vue";
import { ChevronDown, Pause, Play } from "@lucide/vue";
import { NAlert, NButton, NCheckbox } from "naive-ui";
import { dashboardKey, publicProxyConfigKey, selectedEnvironmentBlockedKey, selectedEnvironmentIdKey } from "@/composables/managementContextKeys";
import { useManagementClient } from "@/composables/useManagementClient";
import { useTrafficTraceSession } from "@/composables/useTrafficTraceSession";
import DisabledHint from "@/components/DisabledHint.vue";
import PublicProxyEditorHost from "@/components/editors/PublicProxyEditorHost.vue";
import TrafficFlowEditTargetChooser from "@/components/editors/TrafficFlowEditTargetChooser.vue";
import TrafficFlowDiagram from "@/components/TrafficFlowDiagram.vue";
import TraceTablePanel from "@/components/traffic/TraceTablePanel.vue";
import TrafficTraceDetailsModal from "@/components/TrafficTraceDetailsModal.vue";
import StatusDot, { type StatusTone } from "@/components/kit/StatusDot.vue";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import { TrafficRequestPathCache, createTrafficFlowConfigIndex, type TrafficFlowDetail } from "@/lib/trafficFlowLayout";
import { summarizeTrafficFlow, type TrafficFlowNodeFilter } from "@/lib/trafficFlowSummary";
import type { TrafficFlowEditRequest, TrafficFlowEditTarget } from "@/types/trafficFlowEdit";
import type { TraceRequest, TraceRequestView } from "@/types/trafficTrace";
import { TrafficTraceLevel } from "@/gen/proto/p2pstream/v1/management_pb";
import { diagnosticInspectionText } from "@/lib/diagnosticText";

const managementClient = useManagementClient();

const dashboard = inject(dashboardKey, computed(() => null));
const publicProxyConfig = inject(publicProxyConfigKey, computed(() => null));
const selectedEnvironmentId = inject(selectedEnvironmentIdKey, computed(() => "0"));
const selectedEnvironmentBlocked = inject(selectedEnvironmentBlockedKey, computed(() => ""));

const config = computed(() => publicProxyConfig?.value ?? null);

const session = useTrafficTraceSession({ managementClient, selectedEnvironmentId, selectedEnvironmentBlocked });
const {
  traceStore,
  traceSettings,
  selectedTraceLevel,
  traceSettingsState,
  isPaused,
  streamState,
  streamError,
  tableRequests,
  diagramRequests,
  renderStats,
  traceSnapshotVersion,
  tracingEnabled,
  traceControlsDisabledReason,
  pauseDisabledReason,
  retryTraceSettings,
  setTracingEnabled,
  setTraceLevel,
  togglePause,
} = session;

const selectedRequestId = ref<string | null>(null);
const selectedRequest = computed(() => {
  traceSnapshotVersion.value;
  return selectedRequestId.value ? traceStore.get(selectedRequestId.value) : null;
});
const isDetailsOpen = ref(false);
const renderedTokenCount = ref(0);
const editorHost = ref<InstanceType<typeof PublicProxyEditorHost> | null>(null);
const tracePanel = ref<InstanceType<typeof TraceTablePanel> | null>(null);
const pendingEditRequest = ref<TrafficFlowEditRequest | null>(null);
const isEditChooserOpen = ref(false);
const showCaptureStats = ref(false);
const nodeFilter = ref<TrafficFlowNodeFilter | null>(null);
const flowConfigIndex = computed(() => createTrafficFlowConfigIndex(config.value));
const flowPathCache = new TrafficRequestPathCache();
const detailStorageKey = "p2pstream:traffic-flow-detail";
const flowDetail = ref<TrafficFlowDetail>(loadFlowDetail());

function loadFlowDetail(): TrafficFlowDetail {
  try {
    return window.localStorage.getItem(detailStorageKey) === "routes" ? "routes" : "sites";
  } catch {
    return "sites";
  }
}

watch(flowDetail, (value) => {
  nodeFilter.value = null;
  try {
    window.localStorage.setItem(detailStorageKey, value);
  } catch {
    // The preference still applies for this session when storage is unavailable.
  }
});

const traceLevelOptions = [
  { label: "Basic", value: TrafficTraceLevel.BASIC },
  { label: "Detailed", value: TrafficTraceLevel.DETAILED },
  { label: "Headers", value: TrafficTraceLevel.HEADERS },
  { label: "Debug", value: TrafficTraceLevel.DEBUG },
];

const windowRequests = computed<TraceRequest[]>(() => {
  traceSnapshotVersion.value;
  return tableRequests.value
    .map((view: TraceRequestView) => traceStore.get(view.requestId))
    .filter((request: TraceRequest | null | undefined): request is TraceRequest => request !== null && request !== undefined);
});
const flowSummary = computed(() => summarizeTrafficFlow(windowRequests.value, flowRequestPath));
const captureStatus = computed<{ tone: StatusTone; label: string }>(() => {
  if (selectedEnvironmentBlocked.value) return { tone: "neutral", label: "Unavailable" };
  if (traceSettingsState.value === "loading") return { tone: "info", label: "Loading settings" };
  if (traceSettingsState.value === "error") return { tone: "error", label: "Settings unavailable" };
  if (!tracingEnabled.value) return { tone: "neutral", label: "Capture off" };
  if (isPaused.value) return { tone: "warning", label: "Paused" };
  if (streamState.value === "live") return { tone: "success", label: "Live" };
  if (streamState.value === "error") return { tone: "error", label: "Stream unavailable" };
  if (streamState.value === "retrying") return { tone: "warning", label: "Reconnecting" };
  return { tone: "info", label: "Connecting" };
});
const idleReason = computed(() => {
  if (selectedEnvironmentBlocked.value) return "Trace data is unavailable for the selected environment.";
  if (traceSettingsState.value === "loading" || traceSettingsState.value === "blocked") return "Loading trace settings…";
  if (traceSettingsState.value === "error") return "Reload trace settings to capture requests.";
  if (!tracingEnabled.value) return "Enable tracing to capture requests.";
  if (isPaused.value) return "Live updates are paused. Resume to receive new traces.";
  return "Waiting for the next traced request.";
});

function clearTraceRequests() {
  traceStore.clear();
  selectedRequestId.value = null;
  nodeFilter.value = null;
}

function flowRequestPath(request: TraceRequest) {
  return flowPathCache.get(request, flowConfigIndex.value, flowDetail.value);
}

async function applyNodeFilter(filter: TrafficFlowNodeFilter) {
  nodeFilter.value = filter;
  await nextTick();
  tracePanel.value?.focusRegion();
}

function clearNodeFilter() {
  nodeFilter.value = null;
}

function openTraceDetails(request: TraceRequest | TraceRequestView | string) {
  selectedRequestId.value = typeof request === "string" ? request : request.requestId;
  isDetailsOpen.value = true;
}

function handleFlowEditRequest(request: TrafficFlowEditRequest) {
  if (request.targets.length === 1) {
    openEditTarget(request.targets[0]);
    return;
  }
  pendingEditRequest.value = request;
  isEditChooserOpen.value = true;
}

function openEditTarget(target: TrafficFlowEditTarget) {
  isEditChooserOpen.value = false;
  pendingEditRequest.value = null;
  editorHost.value?.openTarget(target);
}

const numberFormat = new Intl.NumberFormat();
function formatCounter(value: number | bigint | undefined) {
  return value === undefined ? "—" : numberFormat.format(value);
}

// Drop a selection the bounded store has since evicted.
watch(traceSnapshotVersion, () => {
  if (selectedRequestId.value && !traceStore.get(selectedRequestId.value)) {
    selectedRequestId.value = null;
  }
});

watch([selectedEnvironmentId, selectedEnvironmentBlocked], () => {
  flowPathCache.clear();
  selectedRequestId.value = null;
  nodeFilter.value = null;
});

watch(config, () => flowPathCache.clear());
</script>

<template>
  <div v-if="dashboard" class="traffic-page">
    <header class="traffic-header">
      <div class="traffic-heading">
        <h1>Traffic flow</h1>
        <div class="capture-status">
          <StatusDot role="status" :tone="captureStatus.tone" :label="captureStatus.label" />
          <span v-if="traceSettings?.droppedEvents" class="capture-loss warning-text">
            {{ formatCounter(traceSettings.droppedEvents) }} dropped
          </span>
        </div>
      </div>

      <div class="traffic-capture" role="group" aria-label="Trace capture">
        <DisabledHint :disabled="Boolean(traceControlsDisabledReason)" :reason="traceControlsDisabledReason">
          <NCheckbox
            class="traffic-tracing-toggle"
            :checked="tracingEnabled"
            :indeterminate="traceSettingsState === 'loading'"
            :disabled="Boolean(traceControlsDisabledReason)"
            @update:checked="setTracingEnabled"
          >
            Tracing
          </NCheckbox>
        </DisabledHint>

        <DisabledHint :disabled="Boolean(traceControlsDisabledReason)" :reason="traceControlsDisabledReason">
          <AccessibleSelect
            class="traffic-level"
            :value="selectedTraceLevel === TrafficTraceLevel.UNSPECIFIED ? null : selectedTraceLevel"
            :options="traceLevelOptions"
            :disabled="Boolean(traceControlsDisabledReason)"
            accessible-label="Trace level"
            placeholder="Level"
            size="small"
            @update:value="setTraceLevel"
          />
        </DisabledHint>

        <DisabledHint v-if="tracingEnabled" :disabled="Boolean(pauseDisabledReason)" :reason="pauseDisabledReason">
          <NButton
            quaternary
            size="small"
            attr-type="button"
            :disabled="Boolean(pauseDisabledReason)"
            :aria-label="isPaused ? 'Resume live updates' : 'Pause live updates'"
            @click="togglePause"
          >
            <template #icon><component :is="isPaused ? Play : Pause" class="icon-sm" aria-hidden="true" /></template>
            {{ isPaused ? "Resume" : "Pause" }}
          </NButton>
        </DisabledHint>

        <NButton
          quaternary
          size="small"
          attr-type="button"
          :aria-expanded="showCaptureStats"
          aria-controls="traffic-capture-stats"
          @click="showCaptureStats = !showCaptureStats"
        >
          Stats
          <ChevronDown class="capture-stats-chevron" aria-hidden="true" />
        </NButton>
      </div>
    </header>

    <dl v-show="showCaptureStats" id="traffic-capture-stats" class="capture-stats" aria-label="Capture statistics">
      <div>
        <dt>Emitted</dt>
        <dd>{{ formatCounter(traceSettings?.emittedEvents) }}</dd>
      </div>
      <div>
        <dt>Dropped</dt>
        <dd :class="{ 'warning-text': traceSettings?.droppedEvents }">{{ formatCounter(traceSettings?.droppedEvents) }}</dd>
      </div>
      <div>
        <dt>Subscribers</dt>
        <dd>{{ formatCounter(traceSettings?.subscriberCount) }}</dd>
      </div>
      <div>
        <dt>Sampled events / requests</dt>
        <dd>{{ formatCounter(renderStats.sampledEvents) }} / {{ formatCounter(renderStats.sampledRequests) }}</dd>
      </div>
      <div>
        <dt>Animated requests</dt>
        <dd>{{ formatCounter(renderedTokenCount) }}</dd>
      </div>
    </dl>

    <NAlert v-if="streamError" :type="traceSettingsState === 'error' ? 'error' : 'warning'" :show-icon="false">
      <div class="traffic-alert-content">
        <bdi class="traffic-alert-message" dir="ltr">{{ diagnosticInspectionText(streamError) }}</bdi>
        <NButton v-if="traceSettingsState === 'error'" secondary size="small" attr-type="button" @click="retryTraceSettings">
          Retry settings
        </NButton>
      </div>
    </NAlert>

    <TrafficFlowDiagram
      v-model:detail="flowDetail"
      :config="config"
      :requests="diagramRequests"
      :window-requests="windowRequests"
      :summary="flowSummary"
      :node-filter="nodeFilter"
      :tracing-enabled="tracingEnabled && !isPaused"
      @select="openTraceDetails"
      @active-change="renderedTokenCount = $event"
      @edit-node="handleFlowEditRequest"
      @filter-node="applyNodeFilter"
    />

    <TraceTablePanel
      ref="tracePanel"
      :requests="tableRequests"
      :render-stats="renderStats"
      :node-filter="nodeFilter"
      :idle-reason="idleReason"
      :snapshot-version="traceSnapshotVersion"
      :resolve-request="(id: string) => traceStore.get(id)"
      :request-path="flowRequestPath"
      @open-details="openTraceDetails"
      @clear-node-filter="clearNodeFilter"
      @clear-traces="clearTraceRequests"
    />

    <TrafficTraceDetailsModal
      v-model="isDetailsOpen"
      :request="selectedRequest"
      :level="selectedTraceLevel"
    />
    <PublicProxyEditorHost ref="editorHost" :config="config" />
    <TrafficFlowEditTargetChooser
      v-model="isEditChooserOpen"
      :request="pendingEditRequest"
      @select="openEditTarget"
    />
  </div>
</template>

<style scoped>
.traffic-page {
  display: grid;
  gap: 1rem;
  min-width: 0;
}

.traffic-header,
.traffic-heading,
.traffic-capture,
.capture-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
}

.traffic-header {
  justify-content: space-between;
  gap: 0.5rem 1rem;
}

.traffic-heading {
  gap: 0.375rem 0.875rem;
  min-width: 0;
}

.traffic-heading h1 {
  margin: 0;
  color: var(--app-text);
  font-size: 1.1875rem;
  font-weight: 600;
  letter-spacing: -0.015em;
  line-height: 1.3;
}

.capture-status {
  gap: 0.375rem 0.75rem;
  font-size: 0.8125rem;
}

.capture-loss,
.capture-stats dd {
  font-variant-numeric: tabular-nums;
}

.traffic-capture {
  gap: 0.375rem;
  min-width: 0;
}

.traffic-tracing-toggle {
  align-items: center;
  min-height: 2rem;
  padding-inline: 0.375rem;
}

.traffic-level {
  width: 7rem;
}

.capture-stats-chevron {
  width: 0.875rem;
  height: 0.875rem;
  margin-inline-start: 0.25rem;
  color: var(--app-text-muted);
}

[aria-expanded="true"] .capture-stats-chevron {
  transform: rotate(180deg);
}

.capture-stats {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem 1.5rem;
  margin: 0;
  border-block: 1px solid var(--app-border-subtle);
  padding-block: 0.625rem;
}

.capture-stats dt {
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.capture-stats dd {
  margin: 0.125rem 0 0;
  font-size: 0.8125rem;
  font-weight: 500;
}

.traffic-alert-content {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
}

.traffic-alert-message {
  min-width: 0;
  overflow-wrap: anywhere;
  direction: ltr;
  unicode-bidi: isolate;
}

@media (pointer: coarse) {
  .traffic-tracing-toggle,
  .traffic-capture :deep(.n-base-selection),
  .traffic-capture :deep(.n-button) {
    min-height: 44px;
  }
}
</style>
