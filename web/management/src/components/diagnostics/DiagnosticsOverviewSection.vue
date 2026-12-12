<script setup lang="ts">
import { computed } from "vue";
import { NButton } from "naive-ui";
import DisclosureSection from "@/components/kit/DisclosureSection.vue";
import { admissionCapacitySignal } from "@/lib/admissionCapacity";
import {
  DIMENSION_NOUNS,
  DIMENSION_TITLES,
  capacityConstraintLabel,
  capacityMeter,
  diagnosticVerdict,
  filterDiagnosticSamples,
  formatSampleTime,
  leadingSignal,
  type DiagnosticDimensionKey,
  type LeadingSignal,
} from "@/lib/diagnosticsWorkbench";
import { formatBytes, formatDuration, formatNumber, formatPercent, statusTone } from "@/lib/dashboardStats";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import type {
  DashboardStatusCodeSummary,
  GetDashboardDiagnosticsResponse,
} from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  diagnostics: GetDashboardDiagnosticsResponse;
  isLoading: boolean;
}>();

const emit = defineEmits<{
  (event: "inspect", key: DiagnosticDimensionKey, label: string, title: string): void;
}>();

const dimensionNouns = DIMENSION_NOUNS;
const outcome = computed(() => props.diagnostics.outcome);
const verdict = computed(() => diagnosticVerdict(outcome.value));
const streamCapacity = computed(() => props.diagnostics.agentStreamCapacity);
const capacitySignal = computed(() => streamCapacity.value ? admissionCapacitySignal(streamCapacity.value) : null);
const statusCodes = computed(() => props.diagnostics.statusCodes ?? []);
const statusTotal = computed(() => statusCodes.value.reduce((sum, row) => sum + row.requests, 0n));
const maxStatusRequests = computed(() => Math.max(1, ...statusCodes.value.map((row) => toNumber(row.requests))));

const leadingSignals = computed<LeadingSignal[]>(() => {
  const snapshot = props.diagnostics;
  return [
    leadingSignal("error", DIMENSION_TITLES.error, snapshot.errorKinds),
    leadingSignal("listener", DIMENSION_TITLES.listener, snapshot.problemListeners),
    leadingSignal("route", DIMENSION_TITLES.route, snapshot.problemRoutes),
    leadingSignal("target", DIMENSION_TITLES.target, snapshot.problemRouteTargets),
    leadingSignal("agent", DIMENSION_TITLES.agent, snapshot.problemAgents),
  ].filter((signal): signal is LeadingSignal => signal !== null);
});
const primarySignal = computed(() => leadingSignals.value.find((signal) => signal.key === "error") ?? leadingSignals.value[0] ?? null);
const primarySignalSampleCount = computed(() => {
  const signal = primarySignal.value;
  if (!signal) return 0;
  return filterDiagnosticSamples(props.diagnostics.recentSamples ?? [], { key: signal.key, label: signal.label, title: signal.title }).length;
});

const capacityConstraintRows = computed(() => Object.entries(streamCapacity.value?.admissionMissesByConstraint ?? {})
  .filter(([, count]) => count > 0n)
  .sort((left, right) => left[1] === right[1] ? left[0].localeCompare(right[0]) : left[1] > right[1] ? -1 : 1)
  .map(([constraint, count]) => ({
    constraint,
    label: capacityConstraintLabel(constraint),
    count,
    waiting: streamCapacity.value?.waitersByConstraint[constraint] ?? 0n,
  })));

const capacityMeters = computed(() => {
  const capacity = streamCapacity.value;
  if (!capacity) return [];
  const totalLimit = capacity.adaptive ? capacity.adaptiveAdmissionLimit : capacity.totalCapacity;
  const publicLimit = capacity.adaptive ? capacity.adaptivePublicAdmissionLimit : capacity.publicCapacity;
  const meters = [
    {
      key: "total",
      label: capacity.adaptive ? "Adaptive allowance" : "Total streams",
      value: `${formatNumber(capacity.totalInUse)} / ${formatNumber(totalLimit)}`,
      detail: `${formatNumber(capacity.opening)} opening · ${formatNumber(capacity.live)} live · ${formatNumber(capacity.closing)} closing${capacity.adaptive ? ` · guard ${formatNumber(capacity.totalCapacity)}` : ""}`,
      meter: capacityMeter(capacity.totalInUse, totalLimit),
    },
    {
      key: "public",
      label: "Public lane",
      value: `${formatNumber(capacity.publicInUse)} / ${formatNumber(publicLimit)}`,
      detail: `${formatNumber(capacity.publicWaiters)} waiting${capacity.adaptive ? ` · structural guard ${formatNumber(capacity.publicCapacity)}` : ""}`,
      meter: capacityMeter(capacity.publicInUse, publicLimit),
    },
    {
      key: "pooled",
      label: "Reusable lane",
      value: `${formatNumber(capacity.pooledInUse)} / ${formatNumber(capacity.pooledCapacity)}`,
      detail: `${formatNumber(capacity.pooledTransportShards)} transport shards`,
      meter: capacityMeter(capacity.pooledInUse, capacity.pooledCapacity),
    },
  ];
  if (capacity.healthCapacity > 0n) {
    meters.push({
      key: "health",
      label: "Health-check lane",
      value: `${formatNumber(capacity.healthInUse)} / ${formatNumber(capacity.healthCapacity)}`,
      detail: `${formatNumber(capacity.healthWaiters)} waiting`,
      meter: capacityMeter(capacity.healthInUse, capacity.healthCapacity),
    });
  }
  if (capacity.adaptive) {
    meters.push({
      key: "memory",
      label: "Measured memory",
      value: capacity.memoryLimitBytes > 0n ? `${formatBytes(capacity.memoryUsedBytes)} / ${formatBytes(capacity.memoryLimitBytes)}` : "Unknown",
      detail: capacity.memoryLimitBytes > 0n
        ? `pressure ${capacity.memoryPressure || "unknown"} · ${capacity.memorySource || "unknown source"}`
        : "No valid memory sample",
      meter: capacity.memoryLimitBytes > 0n
        ? capacityMeter(capacity.memoryUsedBytes, capacity.memoryLimitBytes)
        : { ratio: null, tone: "warning" as const },
    });
    meters.push({
      key: "fd",
      label: "File descriptors",
      value: capacity.fileDescriptorsLimit > 0n
        ? `${formatNumber(capacity.fileDescriptorsUsed)} / ${formatNumber(capacity.fileDescriptorsLimit)}`
        : "Unknown",
      detail: capacity.fileDescriptorsLimit > 0n
        ? capacity.resourcePressureReason ? `limiting signal ${capacity.resourcePressureReason}` : "descriptor headroom"
        : "Descriptor pressure signal unavailable",
      meter: capacity.fileDescriptorsLimit > 0n
        ? capacityMeter(capacity.fileDescriptorsUsed, capacity.fileDescriptorsLimit)
        : { ratio: null, tone: "neutral" as const },
    });
  }
  return meters;
});

function inspectSignal(signal: LeadingSignal) {
  emit("inspect", signal.key, signal.label, signal.title);
}

function signalMeasureLabel(signal: LeadingSignal): string {
  const count = formatNumber(signal.measure === "failures" ? signal.failures : signal.nonSuccess);
  const noun = signal.measure === "failures" ? "failures" : "non-2xx";
  return `${count} ${noun}`;
}

function statusWidth(row: DashboardStatusCodeSummary): string {
  return `${Math.max(1, Math.round((toNumber(row.requests) / maxStatusRequests.value) * 100)).toString()}%`;
}

function statusShare(row: DashboardStatusCodeSummary): string {
  if (statusTotal.value <= 0n || row.requests <= 0n) return formatPercent(0);
  return formatPercent(toNumber(row.requests) / Math.max(1, toNumber(statusTotal.value)));
}

function meterWidth(ratio: number | null): string {
  if (ratio === null || ratio <= 0) return "0%";
  return `${Math.max(1.5, Math.min(100, ratio * 100)).toFixed(1)}%`;
}

function inspectionValue(value: string): string {
  return value ? diagnosticInspectionText(value) : "(empty)";
}

function toNumber(value: bigint | number): number {
  if (typeof value === "number") return Number.isFinite(value) ? Math.max(0, value) : 0;
  if (value <= 0n) return 0;
  const max = BigInt(Number.MAX_SAFE_INTEGER);
  return Number(value > max ? max : value);
}
</script>

<template>
  <section class="dx-summary" :aria-busy="isLoading" aria-labelledby="diagnostics-verdict-heading">
    <div class="dx-summary__lead">
      <h2 id="diagnostics-verdict-heading">
        <span class="signal-dot" :class="`signal-${verdict.tone}`" aria-hidden="true" />
        {{ verdict.headline }}
      </h2>
      <p v-if="primarySignal" class="dx-summary__driver">
        Top {{ dimensionNouns[primarySignal.key] }}
        <bdi dir="ltr" class="dx-value" :title="inspectionValue(primarySignal.label)">{{ diagnosticExcerpt(primarySignal.label, 64).text }}</bdi>
      </p>
    </div>
    <dl v-if="verdict.basis !== 'idle'" class="dx-window-metrics" aria-label="Requests in this window">
      <div>
        <dt>Requests</dt>
        <dd>{{ formatNumber(outcome?.requests) }}</dd>
      </div>
      <div>
        <dt>2xx–3xx</dt>
        <dd>{{ formatNumber(outcome?.success) }}</dd>
      </div>
      <div>
        <dt>4xx</dt>
        <dd>{{ formatNumber(outcome?.clientError) }}</dd>
      </div>
      <div>
        <dt>5xx</dt>
        <dd>{{ formatNumber(outcome?.serverError) }}</dd>
      </div>
      <div>
        <dt>Avg latency</dt>
        <dd>{{ formatDuration(outcome?.avgDurationMs) }}</dd>
      </div>
      <div>
        <dt>Max latency</dt>
        <dd>{{ formatDuration(outcome?.maxDurationMs) }}</dd>
      </div>
    </dl>
    <NButton
      v-if="primarySignal"
      type="primary"
      size="small"
      attr-type="button"
      @click="inspectSignal(primarySignal)"
    >
      {{ primarySignalSampleCount > 0 ? `Inspect ${primarySignalSampleCount} matching ${primarySignalSampleCount === 1 ? "sample" : "samples"}` : "Inspect matching samples" }}
    </NButton>
  </section>

  <div v-if="leadingSignals.length || statusCodes.length" class="dx-overview-grid" :class="{ 'dx-overview-grid--split': leadingSignals.length && statusCodes.length }">
    <section v-if="leadingSignals.length" class="dx-panel" aria-labelledby="leading-signals-heading">
      <div class="dx-panel__heading">
        <div>
          <h2 id="leading-signals-heading">Where failures concentrate</h2>
        </div>
      </div>
      <ol class="dx-signal-list">
        <li v-for="signal in leadingSignals" :key="signal.key">
          <button
            type="button"
            class="dx-signal"
            :class="{ 'dx-signal--failure': signal.measure === 'failures' }"
            @click="inspectSignal(signal)"
          >
            <span class="dx-signal__dimension">{{ signal.title }}</span>
            <bdi class="dx-signal__value" dir="ltr" :title="inspectionValue(signal.label)">{{ diagnosticExcerpt(signal.label, 60).text }}</bdi>
            <span class="dx-signal__count">
              <strong>{{ signalMeasureLabel(signal) }}</strong>
              <small>{{ formatPercent(signal.share) }} of {{ signal.measure === "failures" ? "failures" : "4xx/5xx" }}</small>
            </span>
          </button>
        </li>
      </ol>
    </section>

    <section v-if="statusCodes.length" class="dx-panel" aria-labelledby="status-codes-heading">
      <div class="dx-panel__heading">
        <div>
          <h2 id="status-codes-heading">Status Codes</h2>
        </div>
      </div>
      <ol class="dx-status-list">
        <li v-for="row in statusCodes" :key="row.statusCode.toString()" class="dx-status-row">
          <span class="status-chip" :class="`tone-${statusTone(row.statusCode)}`">{{ row.statusCode > 0n ? row.statusCode.toString() : "-" }}</span>
          <span class="dx-status-row__track" aria-hidden="true">
            <span class="dx-status-row__bar" :class="`tone-bar-${statusTone(row.statusCode)}`" :style="{ width: statusWidth(row) }" />
          </span>
          <strong class="dx-status-row__count">{{ formatNumber(row.requests) }}</strong>
          <span class="dx-status-row__share">{{ statusShare(row) }}</span>
          <span class="dx-status-row__meta">
            <span v-if="row.proxyFailure > 0n" class="dx-status-row__failures">{{ formatNumber(row.proxyFailure) }} proxy failures</span>
            <span>avg {{ formatDuration(row.avgDurationMs) }}</span>
            <span>{{ formatBytes(row.responseBytes) }} down</span>
          </span>
        </li>
      </ol>
    </section>
  </div>

  <DisclosureSection
    v-if="streamCapacity && capacitySignal"
    id="diagnostics-capacity"
    summary="Tunnel capacity"
    :description="capacitySignal.label"
    :open="capacitySignal.constrained"
  >
    <div class="dx-capacity-details">
      <p class="dx-panel__empty">At snapshot time</p>
      <ul class="dx-meters">
        <li v-for="meter in capacityMeters" :key="meter.key" class="dx-meter" :class="`dx-meter--${meter.meter.tone}`">
          <span class="dx-meter__label">{{ meter.label }}</span>
          <span class="dx-meter__pct">{{ meter.meter.ratio === null ? "—" : formatPercent(meter.meter.ratio) }}</span>
          <span class="dx-meter__value">{{ meter.value }}</span>
          <span class="dx-meter__track" aria-hidden="true"><span :style="{ width: meterWidth(meter.meter.ratio) }" /></span>
          <span class="dx-meter__detail">{{ meter.detail }}</span>
        </li>
      </ul>

      <dl class="dx-facts dx-facts--quiet">
        <div>
          <dt>Public connections</dt>
          <dd>{{ formatNumber(streamCapacity.publicConnections) }}</dd>
        </div>
        <div>
          <dt>Busiest agent session</dt>
          <dd>{{ formatNumber(streamCapacity.maxSessionPublicInUse) }}</dd>
          <small v-if="streamCapacity.contendedSessionPublicLimit > 0n">shared-pressure limit {{ formatNumber(streamCapacity.contendedSessionPublicLimit) }}</small>
          <small v-else>{{ formatNumber(streamCapacity.registeredSessions) }} registered sessions</small>
        </div>
        <div v-if="streamCapacity.adaptive">
          <dt>Pre-stream reservations</dt>
          <dd>{{ formatBytes(streamCapacity.adaptiveExternalBytes) }}</dd>
          <small>{{ formatNumber(streamCapacity.adaptiveExternalFileDescriptors) }} descriptors · raw allowance {{ formatNumber(streamCapacity.adaptiveRawAdmissionLimit) }}</small>
        </div>
        <div v-if="streamCapacity.resourceSampleError" class="dx-fact--alarm">
          <dt>Resource sensor</dt>
          <dd>Degraded</dd>
          <small>{{ streamCapacity.resourceLastGoodUnixMillis > 0n ? `Last good sample ${formatSampleTime(streamCapacity.resourceLastGoodUnixMillis)}` : "New stream admission is paused until sensing recovers" }}</small>
        </div>
      </dl>

      <div class="dx-since-start">
        <div class="dx-since-start__counters">
          <h5>Since server start</h5>
          <dl class="dx-counter-list">
            <div :class="{ 'dx-counter--alarm': streamCapacity.terminalCapacityFailures > 0n }">
              <dt>Terminal rejections</dt>
              <dd>{{ formatNumber(streamCapacity.terminalCapacityFailures) }}</dd>
            </div>
            <div>
              <dt>Peer/hard socket rejects</dt>
              <dd>{{ formatNumber(streamCapacity.publicConnectionLimitRejected) }}</dd>
            </div>
            <div>
              <dt>Resource rejects</dt>
              <dd>{{ formatNumber(streamCapacity.publicConnectionResourceRejected) }}</dd>
            </div>
            <div>
              <dt>Client request rejects</dt>
              <dd>{{ formatNumber(streamCapacity.publicClientRequestRejected) }}</dd>
            </div>
            <div>
              <dt>Fallback recovered / failed</dt>
              <dd>{{ formatNumber(streamCapacity.fallbackRecovered) }} / {{ formatNumber(streamCapacity.fallbackFailed) }}</dd>
            </div>
          </dl>
        </div>
        <div class="dx-constraints">
          <h5>Admission misses by constraint</h5>
          <p>Cumulative since server start; includes pooled misses recovered by fallback.</p>
          <ol v-if="capacityConstraintRows.length">
            <li v-for="row in capacityConstraintRows" :key="row.constraint">
              <span class="dx-constraints__name">
                <bdi dir="ltr">{{ row.label }}</bdi>
                <code>{{ row.constraint }}</code>
              </span>
              <strong>{{ formatNumber(row.count) }}</strong>
              <small v-if="row.waiting > 0n">{{ formatNumber(row.waiting) }} waiting now</small>
            </li>
          </ol>
          <p v-else class="dx-panel__empty">No capacity admission misses since server start.</p>
        </div>
      </div>
    </div>
  </DisclosureSection>
</template>

<style scoped>
.dx-summary {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem 1.25rem;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  padding: 0.75rem 1rem;
}

.dx-summary__lead {
  min-width: 0;
}

.dx-summary h2,
.dx-panel__heading h2 {
  margin: 0;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
}

.dx-summary h2 {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-variant-numeric: tabular-nums;
}

.dx-summary__driver {
  margin: 0.125rem 0 0;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  overflow-wrap: anywhere;
}

.dx-value {
  margin-inline-start: 0.125rem;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  unicode-bidi: isolate;
}

.dx-window-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: 0.375rem 1rem;
  margin: 0;
  font-variant-numeric: tabular-nums;
}

.dx-window-metrics dt {
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.dx-window-metrics dd {
  margin: 0;
  color: var(--app-text);
  font-size: 0.8125rem;
  font-weight: 600;
}

.dx-overview-grid {
  display: grid;
  min-width: 0;
  gap: 1rem;
  align-items: start;
}

.dx-overview-grid .dx-panel {
  gap: 0.5rem;
  border-color: var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  padding: 0.75rem 1rem;
}

@media (min-width: 1040px) {
  .dx-overview-grid--split {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }
}

.dx-signal-list,
.dx-status-list {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
}

.dx-signal {
  display: grid;
  width: 100%;
  min-width: 0;
  grid-template-columns: 7rem minmax(0, 1fr) auto;
  gap: 0.125rem 0.75rem;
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

.dx-signal:hover {
  background: var(--app-hover, var(--app-panel));
}

.dx-signal__dimension {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.dx-signal__value {
  min-width: 0;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.dx-signal__count {
  display: grid;
  justify-items: end;
  text-align: right;
  white-space: nowrap;
}

.dx-signal__count strong {
  color: var(--app-warning);
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}

.dx-signal--failure .dx-signal__count strong {
  color: var(--app-error);
}

.dx-signal__count small {
  color: var(--app-text-muted);
  font-size: 0.72rem;
}

.dx-status-row {
  display: grid;
  min-width: 0;
  grid-template-columns: 3.25rem minmax(4rem, 1fr) 5.5rem 3.25rem;
  gap: 0.25rem 0.75rem;
  align-items: center;
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.5rem 0;
}

.dx-status-row__track {
  height: 6px;
  overflow: hidden;
  border-radius: 2px;
  background: var(--app-border-subtle);
}

.dx-status-row__bar {
  display: block;
  height: 100%;
}

.tone-bar-success { background: var(--app-success); }
.tone-bar-redirect { background: var(--app-accent); }
.tone-bar-client-error { background: var(--app-warning); }
.tone-bar-server-error { background: var(--app-error); }
.tone-bar-neutral { background: var(--app-text-muted); }

.dx-status-row__count {
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  text-align: right;
}

.dx-status-row__share {
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  text-align: right;
}

.dx-status-row__meta {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  grid-column: 2 / -1;
  gap: 0 0.875rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.dx-status-row__failures {
  color: var(--app-error);
  font-weight: 600;
}

/* ---------- Capacity ---------- */

.dx-capacity-details {
  display: grid;
  gap: 0.75rem;
}

.dx-meters {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
  gap: 1rem 1.5rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.dx-meter {
  --meter-color: var(--app-success);
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas:
    "label pct"
    "value value"
    "track track"
    "detail detail";
  gap: 0.25rem 0.5rem;
  align-content: start;
}

.dx-meter--warning { --meter-color: var(--app-warning); }
.dx-meter--error { --meter-color: var(--app-error); }
.dx-meter--neutral { --meter-color: var(--app-text-muted); }

.dx-meter__label {
  grid-area: label;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.dx-meter__pct {
  grid-area: pct;
  color: var(--meter-color);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  font-weight: 600;
}

.dx-meter__value {
  grid-area: value;
  overflow: hidden;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 1rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dx-meter__track {
  grid-area: track;
  height: 6px;
  overflow: hidden;
  border-radius: 2px;
  background: var(--app-border-subtle);
}

.dx-meter__track > span {
  display: block;
  height: 100%;
  background: var(--meter-color);
  transition: width 200ms ease-out;
}

.dx-meter__detail {
  grid-area: detail;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.dx-since-start {
  display: grid;
  grid-template-columns: minmax(14rem, 0.8fr) minmax(0, 1.2fr);
  gap: 1.5rem;
  border-top: 1px solid var(--app-border-subtle);
  padding-top: 0.875rem;
}

.dx-since-start h5,
.dx-constraints h5 {
  margin: 0;
  color: var(--app-text);
  font-size: 0.8125rem;
  font-weight: 600;
}

.dx-since-start__counters {
  display: grid;
  align-content: start;
  gap: 0.375rem;
}

.dx-counter-list {
  display: grid;
  width: 100%;
  margin: 0;
}

.dx-counter-list > div {
  display: flex;
  min-width: 0;
  align-items: baseline;
  justify-content: space-between;
  gap: 1rem;
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.3rem 0;
}

.dx-counter-list dt {
  color: var(--app-text-muted);
  font-size: 0.8125rem;
}

.dx-counter-list dd {
  margin: 0;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  white-space: nowrap;
}

.dx-counter--alarm dt,
.dx-counter--alarm dd {
  color: var(--app-error);
}

.dx-constraints {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: 0.25rem;
}

.dx-constraints > p {
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.dx-constraints ol {
  display: grid;
  margin: 0.125rem 0 0;
  padding: 0;
  list-style: none;
}

.dx-constraints li {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.125rem 0.75rem;
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.3rem 0;
}

.dx-constraints__name {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.125rem 0.5rem;
  color: var(--app-text);
  font-size: 0.8125rem;
}

.dx-constraints code {
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.75rem;
}

.dx-constraints li > strong {
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
}

.dx-constraints li > small {
  grid-column: 1 / -1;
  color: var(--app-warning);
  font-size: 0.75rem;
  font-weight: 600;
}

.dx-signal:focus-visible {
  outline: 2px solid var(--app-focus, var(--app-accent));
  outline-offset: -2px;
}

@media (max-width: 960px) {
  .dx-since-start {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .dx-signal {
    grid-template-columns: minmax(0, 1fr) auto;
  }

  .dx-signal__dimension {
    grid-column: 1 / -1;
  }

  .dx-signal__value {
    display: -webkit-box;
    overflow-wrap: anywhere;
    white-space: normal;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
  }
}

@media (pointer: coarse) {
  .dx-signal {
    min-height: 44px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dx-signal,
  .dx-meter__track > span {
    transition: none;
  }
}
</style>
