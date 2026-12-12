<script setup lang="ts">
import { computed } from "vue";
import type {
  DashboardRetryFailureSummary,
  DashboardRetryHealthSummary,
  DashboardRetryRuleSummary,
  DashboardRetryTrendBucket,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { formatDuration, formatNumber, formatPercent } from "@/lib/dashboardStats";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import {
  filledRetryTrendBuckets,
  retryHealthSignal,
  retryRate,
  retryRecoveryRate,
  type RetryTrendBucketLike,
  type RetryWindowLabel,
} from "@/lib/retryHealth";

type RetryDimensionKey = "retry-agent" | "retry-error";

const props = defineProps<{
  retryHealth?: DashboardRetryHealthSummary;
  retryTrend?: DashboardRetryTrendBucket[];
  retryRules?: DashboardRetryRuleSummary[];
  retryFailedAgents?: DashboardRetryFailureSummary[];
  retryErrorKinds?: DashboardRetryFailureSummary[];
  generatedAtUnixMillis: bigint;
  windowLabel: RetryWindowLabel;
  selectedFilter?: Readonly<{ key: string; label: string }> | null;
}>();

const emit = defineEmits<{
  "select-dimension": [key: RetryDimensionKey, label: string, title: string];
}>();

const trend = computed(() => filledRetryTrendBuckets(
  props.retryTrend,
  props.generatedAtUnixMillis,
  props.windowLabel,
));
const triggerRate = computed(() => retryRate(
  props.retryHealth?.retriedRequests ?? 0n,
  props.retryHealth?.matchedRequests ?? 0n,
));
const transportRecoveryRate = computed(() => retryRecoveryRate(props.retryHealth));
const signal = computed(() => retryHealthSignal(props.retryHealth));
const signalDotClass = computed(() => {
  switch (signal.value.tone) {
    case "success": return "signal-success";
    case "watch":
    case "warning": return "signal-warning";
    case "danger": return "signal-error";
    default: return "signal-neutral";
  }
});
const trendScale = computed(() => {
  const peak = Math.max(0, ...trend.value.map((bucket) => retryRate(bucket.retriedRequests, bucket.matchedRequests)));
  return Math.max(0.05, Math.ceil(peak / 0.05) * 0.05);
});
const trendWindowLabel = computed(() => {
  const buckets = trend.value;
  if (!buckets.length) return "No trend window";
  return `${formatBucketTime(buckets[0]?.bucketUnixMillis ?? 0n)} – ${formatBucketTime(buckets[buckets.length - 1]?.bucketUnixMillis ?? 0n)}`;
});
const bucketDurationLabel = computed(() => {
  switch (props.windowLabel) {
    case "5m": return "minute";
    case "1h": return "5-minute";
    case "24h": return "hour";
    case "30d": return "day";
  }
});

const headline = computed(() => {
  const health = props.retryHealth;
  if (!health || health.matchedRequests <= 0n) return "No traffic matched a retry rule";
  if (health.exhaustedRequests > 0n) {
    return `${formatNumber(health.exhaustedRequests)} retried ${health.exhaustedRequests === 1n ? "request" : "requests"} not recovered`;
  }
  if (health.retriedRequests > 0n) return `${formatPercent(triggerRate.value)} of matched traffic needed a retry`;
  return "Matched traffic completed without retries";
});

function ruleTriggerRate(row: DashboardRetryRuleSummary): number {
  return retryRate(row.retriedRequests, row.matchedRequests);
}

function failureRecoveryRate(row: DashboardRetryFailureSummary): number | null {
  const completed = row.recoveredRequests + row.exhaustedRequests;
  return completed > 0n ? retryRate(row.recoveredRequests, completed) : null;
}

function trendHeight(retriedRequests: bigint, matchedRequests: bigint): string {
  const rate = retryRate(retriedRequests, matchedRequests);
  if (rate <= 0) return "0%";
  return `${Math.max(4, Math.min(100, (rate / trendScale.value) * 100)).toFixed(1)}%`;
}

function trendFailureHeight(exhaustedRequests: bigint, matchedRequests: bigint): string {
  const rate = retryRate(exhaustedRequests, matchedRequests);
  if (rate <= 0) return "0%";
  return `${Math.max(4, Math.min(100, (rate / trendScale.value) * 100)).toFixed(1)}%`;
}

function trendBucketLabel(bucket: RetryTrendBucketLike): string {
  return [
    formatBucketTime(bucket.bucketUnixMillis),
    `${formatPercent(retryRate(bucket.retriedRequests, bucket.matchedRequests))} retry trigger rate`,
    `${formatNumber(bucket.matchedRequests)} matched`,
    `${formatNumber(bucket.retryAttempts)} extra attempts`,
    `${formatNumber(bucket.recoveredRequests)} recovered`,
    `${formatNumber(bucket.exhaustedRequests)} exhausted`,
    `${formatNumber(bucket.skippedRequests)} skipped`,
  ].join(" · ");
}

function formatBucketTime(value: bigint): string {
  const millis = toNumber(value);
  if (millis <= 0) return "-";
  const date = new Date(millis);
  if (Number.isNaN(date.getTime())) return "Invalid time";
  if (props.windowLabel === "30d") {
    return new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" }).format(date);
  }
  return new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" }).format(date);
}

function optionalPercent(value: number | null): string {
  return value === null ? "—" : formatPercent(value);
}

function dimensionSelected(key: RetryDimensionKey, label: string): boolean {
  return props.selectedFilter?.key === key && props.selectedFilter.label === label;
}

function inspectionValue(value: string): string {
  return value ? diagnosticInspectionText(value) : "(empty)";
}

function toNumber(value: bigint): number {
  if (value <= 0n) return 0;
  const maximum = BigInt(Number.MAX_SAFE_INTEGER);
  return Number(value > maximum ? maximum : value);
}
</script>

<template>
  <section class="retry-health" aria-labelledby="retry-health-heading">
    <section class="retry-panel retry-lead">
      <header class="retry-lead__heading">
        <div class="retry-lead__text">
          <h2 id="retry-health-heading">
            <i class="signal-dot" :class="signalDotClass" aria-hidden="true" />
            {{ headline }}
          </h2>
          <p v-if="retryHealth?.matchedRequests">
            <strong class="retry-signal-label" :class="`retry-signal-label--${signal.tone}`">{{ signal.label }}</strong>
          </p>
        </div>
        <RouterLink class="retry-link" to="/policies/retries">Manage retry rules</RouterLink>
      </header>

      <template v-if="retryHealth && retryHealth.matchedRequests > 0n">
        <dl class="retry-flow" aria-label="Retry outcome flow">
          <div>
            <dt>Policy matched</dt>
            <dd>{{ formatNumber(retryHealth.matchedRequests) }}</dd>
            <small>avg {{ formatDuration(retryHealth.avgMatchedDurationMs) }}</small>
          </div>
          <div>
            <dt>Retried</dt>
            <dd>{{ formatNumber(retryHealth.retriedRequests) }}</dd>
            <small>{{ formatPercent(triggerRate) }} trigger rate · avg {{ formatDuration(retryHealth.avgRetriedDurationMs) }}</small>
          </div>
          <div>
            <dt>Recovered</dt>
            <dd class="retry-flow__good">{{ formatNumber(retryHealth.recoveredRequests) }}</dd>
            <small>{{ optionalPercent(transportRecoveryRate) }} transport recovery</small>
          </div>
          <div :class="{ 'retry-flow--alarm': retryHealth.exhaustedRequests > 0n }">
            <dt>Not recovered</dt>
            <dd>{{ formatNumber(retryHealth.exhaustedRequests) }}</dd>
            <small>retries exhausted</small>
          </div>
          <div>
            <dt>Skipped</dt>
            <dd>{{ formatNumber(retryHealth.skippedRequests) }}</dd>
            <small>by safety · {{ formatNumber(retryHealth.retryAttempts) }} extra attempts</small>
          </div>
        </dl>
        <p class="retry-definition">
          “Recovered” means a later agent produced an HTTP response after a transport failure; that response may still be non-success.
        </p>
      </template>

    </section>

    <template v-if="retryHealth && retryHealth.matchedRequests > 0n">
      <section class="retry-panel" aria-labelledby="retry-trend-heading">
        <div class="retry-panel__heading">
          <div>
            <h5 id="retry-trend-heading">Retry trigger rate</h5>
            <p>{{ trendWindowLabel }} · {{ bucketDurationLabel }} buckets</p>
          </div>
          <div class="retry-trend-legend" aria-label="Chart legend">
            <span><i class="retry-legend-swatch retry-legend-swatch--trigger" />triggered</span>
            <span><i class="retry-legend-swatch retry-legend-swatch--failed" />exhausted</span>
          </div>
        </div>
        <div class="retry-chart">
          <div class="retry-chart__scale" aria-hidden="true">
            <span>{{ formatPercent(trendScale) }}</span>
            <span>{{ formatPercent(trendScale / 2) }}</span>
            <span>0%</span>
          </div>
          <div
            class="retry-chart__plot"
            role="list"
            :aria-label="`Retry trigger rate over ${windowLabel}. Vertical scale ends at ${formatPercent(trendScale)}.`"
          >
            <div
              v-for="bucket in trend"
              :key="bucket.bucketUnixMillis.toString()"
              class="retry-chart__bucket"
              role="listitem"
              :aria-label="trendBucketLabel(bucket)"
              :title="trendBucketLabel(bucket)"
            >
              <span class="retry-chart__bar" :style="{ height: trendHeight(bucket.retriedRequests, bucket.matchedRequests) }" />
              <span
                v-if="bucket.exhaustedRequests > 0n"
                class="retry-chart__bar retry-chart__bar--failed"
                :style="{ height: trendFailureHeight(bucket.exhaustedRequests, bucket.matchedRequests) }"
              />
            </div>
          </div>
        </div>
        <div class="retry-chart__axis" aria-hidden="true">
          <span>{{ formatBucketTime(trend[0]?.bucketUnixMillis ?? 0n) }}</span>
          <span>now</span>
        </div>
      </section>

      <div class="retry-attribution">
        <section class="retry-panel" aria-labelledby="retry-failed-agents-heading">
          <div class="retry-panel__heading">
            <div>
              <h5 id="retry-failed-agents-heading">First-failed agents</h5>
              <p>Agent whose upstream attempt failed first. Local proxy failures are not attributed.</p>
            </div>
          </div>
          <ol v-if="retryFailedAgents?.length" class="retry-failure-list">
            <li v-for="row in retryFailedAgents" :key="`retry-agent-${row.id.toString()}-${row.label}`">
              <button
                type="button"
                :class="{ 'retry-failure-row--selected': dimensionSelected('retry-agent', row.label) }"
                :aria-pressed="dimensionSelected('retry-agent', row.label)"
                @click="emit('select-dimension', 'retry-agent', row.label, 'First-failed agent')"
              >
                <bdi dir="ltr" :title="inspectionValue(row.label)">{{ diagnosticExcerpt(row.label, 42).text }}</bdi>
                <strong>{{ formatNumber(row.affectedRequests) }}</strong>
                <span class="retry-failure-list__meta">
                  {{ optionalPercent(failureRecoveryRate(row)) }} recovered ·
                  <em :class="{ 'retry-danger': row.exhaustedRequests > 0n }">{{ formatNumber(row.exhaustedRequests) }} exhausted</em> ·
                  {{ formatNumber(row.skippedRequests) }} skipped
                </span>
              </button>
            </li>
          </ol>
          <p v-else class="retry-empty-line">No attributed first-agent failures in this window.</p>
        </section>

        <section class="retry-panel" aria-labelledby="retry-error-kinds-heading">
          <div class="retry-panel__heading">
            <div>
              <h5 id="retry-error-kinds-heading">First error kinds</h5>
              <p>First transport condition recorded for traffic matched by a retry rule.</p>
            </div>
          </div>
          <ol v-if="retryErrorKinds?.length" class="retry-failure-list">
            <li v-for="row in retryErrorKinds" :key="`retry-error-${row.label}`">
              <button
                type="button"
                :class="{ 'retry-failure-row--selected': dimensionSelected('retry-error', row.label) }"
                :aria-pressed="dimensionSelected('retry-error', row.label)"
                @click="emit('select-dimension', 'retry-error', row.label, 'First retry error')"
              >
                <bdi dir="ltr" :title="inspectionValue(row.label)">{{ diagnosticExcerpt(row.label, 42).text }}</bdi>
                <strong>{{ formatNumber(row.affectedRequests) }}</strong>
                <span class="retry-failure-list__meta">
                  {{ formatNumber(row.retryAttempts) }} extra attempts ·
                  <em :class="{ 'retry-danger': row.exhaustedRequests > 0n }">{{ formatNumber(row.exhaustedRequests) }} exhausted</em> ·
                  {{ formatNumber(row.skippedRequests) }} skipped
                </span>
              </button>
            </li>
          </ol>
          <p v-else class="retry-empty-line">No first-attempt retry errors in this window.</p>
        </section>
      </div>

      <section class="retry-panel" aria-labelledby="retry-rules-heading">
        <div class="retry-panel__heading">
          <div>
            <h5 id="retry-rules-heading">Rules</h5>
            <p>Volume and outcome per retry rule in this window.</p>
          </div>
        </div>
        <div v-if="retryRules?.length" class="retry-rules-table-shell">
          <table class="retry-rules-table">
            <thead>
              <tr>
                <th scope="col">Rule</th>
                <th scope="col">Matched</th>
                <th scope="col">Triggered</th>
                <th scope="col">Extra attempts</th>
                <th scope="col">Recovered</th>
                <th scope="col">Not recovered</th>
                <th scope="col">Skipped</th>
                <th scope="col">Retried latency</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in retryRules" :key="row.id.toString()">
                <th scope="row">
                  <bdi dir="ltr" :title="inspectionValue(row.label)">{{ diagnosticExcerpt(row.label, 46).text }}</bdi>
                  <small>#{{ row.id.toString() }}</small>
                </th>
                <td>{{ formatNumber(row.matchedRequests) }}</td>
                <td><strong>{{ formatPercent(ruleTriggerRate(row)) }}</strong><small>{{ formatNumber(row.retriedRequests) }} req</small></td>
                <td>{{ formatNumber(row.retryAttempts) }}</td>
                <td>{{ formatNumber(row.recoveredRequests) }}</td>
                <td :class="{ 'retry-danger': row.exhaustedRequests > 0n }">{{ formatNumber(row.exhaustedRequests) }}</td>
                <td>{{ formatNumber(row.skippedRequests) }}</td>
                <td>{{ formatDuration(row.avgRetriedDurationMs) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="retry-empty-line">No retry rule rollups in this window.</p>
      </section>
    </template>
  </section>
</template>

<style scoped>
.retry-health {
  display: grid;
  min-width: 0;
  gap: 1.25rem;
}

.retry-health :is(h2, h5, p) {
  margin: 0;
}

.signal-dot {
  display: inline-block;
  width: 0.55rem;
  height: 0.55rem;
  flex: none;
  border-radius: 999px;
  background: var(--app-text-muted);
}

.signal-success { background: var(--app-success); }
.signal-warning { background: var(--app-warning); }
.signal-error { background: var(--app-error); }
.signal-neutral { background: var(--app-text-muted); }

.retry-panel {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: 0.875rem;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
  padding: 1rem;
}

.retry-panel__heading {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 0.5rem 1rem;
}

.retry-panel__heading > div {
  min-width: 0;
}

.retry-panel h5 {
  color: var(--app-text);
  font-size: 0.95rem;
  font-weight: 700;
}

.retry-panel__heading p,
.retry-empty-line {
  margin-top: 0.125rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.5;
}

.retry-lead {
  padding: 0.75rem 1rem;
}

.retry-lead__heading {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem 1.5rem;
}

.retry-lead__text {
  display: grid;
  min-width: 0;
  gap: 0.25rem;
}

.retry-lead h2 {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.3;
  font-variant-numeric: tabular-nums;
}

.retry-lead__text p {
  max-width: 70ch;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.5;
}

.retry-signal-label {
  color: var(--app-text);
  font-weight: 600;
}

.retry-signal-label--success { color: var(--app-success); }
.retry-signal-label--watch,
.retry-signal-label--warning { color: var(--app-warning); }
.retry-signal-label--danger { color: var(--app-error); }

.retry-link {
  color: var(--app-accent);
  font-size: 0.875rem;
  font-weight: 500;
  text-decoration: none;
  white-space: nowrap;
}

.retry-link:hover {
  text-decoration: underline;
}

.retry-flow {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 0.75rem;
  margin: 0;
  border-top: 1px solid var(--app-border-subtle);
  padding-top: 0.875rem;
}

.retry-flow > div {
  display: grid;
  min-width: 0;
  gap: 0.125rem;
}

.retry-flow > div + div {
  border-left: 1px solid var(--app-border-subtle);
  padding-left: 0.75rem;
}

.retry-flow dt {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 500;
}

.retry-flow dd {
  margin: 0;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 1.125rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}

.retry-flow small {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.4;
}

.retry-flow__good {
  color: var(--app-success) !important;
}

.retry-flow--alarm dd,
.retry-flow--alarm dt {
  color: var(--app-error);
}

.retry-definition {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.5;
}

.retry-trend-legend {
  display: flex;
  flex: none;
  gap: 0.875rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.retry-trend-legend span {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
}

.retry-legend-swatch {
  width: 0.625rem;
  height: 0.375rem;
  border-radius: 1px;
}

.retry-legend-swatch--trigger {
  background: var(--app-warning);
}

.retry-legend-swatch--failed {
  background: var(--app-error);
}

.retry-chart {
  display: grid;
  height: 9rem;
  grid-template-columns: 3rem minmax(0, 1fr);
  gap: 0.5rem;
}

.retry-chart__scale {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.6875rem;
  text-align: right;
}

.retry-chart__plot {
  display: grid;
  min-width: 0;
  grid-auto-columns: minmax(2px, 1fr);
  grid-auto-flow: column;
  align-items: end;
  gap: clamp(2px, 0.4vw, 6px);
  border-bottom: 1px solid var(--app-border);
  background-image: linear-gradient(to bottom, var(--app-border-subtle) 1px, transparent 1px);
  background-size: 100% 50%;
}

.retry-chart__bucket {
  position: relative;
  height: 100%;
}

.retry-chart__bucket:hover .retry-chart__bar:not(.retry-chart__bar--failed) {
  background: color-mix(in srgb, var(--app-warning) 80%, var(--app-text));
}

.retry-chart__bar {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  min-height: 0;
  border-radius: 2px 2px 0 0;
  background: color-mix(in srgb, var(--app-warning) 72%, transparent);
}

.retry-chart__bar--failed {
  z-index: 1;
  background: var(--app-error);
}

.retry-chart__axis {
  display: flex;
  justify-content: space-between;
  margin: -0.375rem 0 0 3.5rem;
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.6875rem;
}

.retry-attribution {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1.25rem;
}

.retry-failure-list {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
}

.retry-failure-list button {
  display: grid;
  width: 100%;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0.125rem 0.75rem;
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

.retry-failure-list button:hover {
  background: var(--app-hover, var(--app-panel));
}

.retry-failure-list button:focus-visible {
  outline: 2px solid var(--app-focus, var(--app-accent));
  outline-offset: -2px;
}

.retry-failure-row--selected {
  background: var(--app-accent-soft) !important;
  box-shadow: inset 3px 0 0 var(--app-accent);
}

.retry-failure-list bdi {
  min-width: 0;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.retry-failure-list strong {
  font-family: var(--font-mono);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}

.retry-failure-list__meta {
  grid-column: 1 / -1;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.retry-failure-list__meta em {
  font-style: normal;
}

.retry-danger {
  color: var(--app-error) !important;
  font-weight: 600;
}

.retry-rules-table-shell {
  overflow-x: auto;
}

.retry-rules-table {
  width: 100%;
  min-width: 46rem;
  border-collapse: collapse;
  color: var(--app-text);
  font-size: 0.8125rem;
}

.retry-rules-table th,
.retry-rules-table td {
  border-top: 1px solid var(--app-border-subtle);
  padding: 0.5rem 0.5rem;
  text-align: right;
  vertical-align: top;
}

.retry-rules-table thead th {
  border-top: 0;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 500;
  letter-spacing: 0.02em;
  text-transform: uppercase;
  white-space: nowrap;
}

.retry-rules-table th:first-child {
  padding-left: 0;
  text-align: left;
}

.retry-rules-table tbody td {
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}

.retry-rules-table tbody td strong {
  font-weight: 600;
}

.retry-rules-table tbody th {
  max-width: 16rem;
  font-weight: 600;
}

.retry-rules-table bdi,
.retry-rules-table small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  unicode-bidi: isolate;
  white-space: nowrap;
}

.retry-rules-table bdi {
  font-family: var(--font-mono);
}

.retry-rules-table small {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 400;
}

@media (max-width: 1180px) {
  .retry-flow {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    row-gap: 0.625rem;
  }

  .retry-flow > div:nth-child(4) {
    border-left: 0;
    padding-left: 0;
  }
}

@media (max-width: 860px) {
  .retry-attribution {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .retry-flow {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .retry-flow > div,
  .retry-flow > div + div {
    border-left: 0;
    padding-left: 0;
  }

  .retry-flow > div:nth-child(even) {
    border-left: 1px solid var(--app-border-subtle);
    padding-left: 0.75rem;
  }

  .retry-chart {
    grid-template-columns: 2.5rem minmax(0, 1fr);
  }

  .retry-chart__axis {
    margin-left: 3rem;
  }
}

@media (pointer: coarse) {
  .retry-failure-list button,
  .retry-link {
    min-height: 44px;
  }

  .retry-link {
    display: inline-flex;
    align-items: center;
  }
}

@media (prefers-reduced-motion: reduce) {
  .retry-failure-list button {
    transition: none;
  }
}
</style>
