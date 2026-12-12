import type { DashboardDiagnosticsSample } from "@/gen/proto/p2pstream/v1/management_pb";
import { formatNumber } from "@/lib/dashboardStats";

export type DiagnosticsSectionKey = "overview" | "retries" | "failures" | "samples";
export type DiagnosticDimensionKey = "error" | "listener" | "route" | "target" | "agent" | "retry-error" | "retry-agent";
export type DiagnosticDimensionFilter = Readonly<{
  key: DiagnosticDimensionKey;
  label: string;
  title: string;
}>;

export const DIAGNOSTICS_SECTIONS = [
  {
    key: "overview",
    label: "Overview",
    path: "/monitor/diagnostics/overview",
    description: "Outcome health and response-code distribution for the selected window.",
  },
  {
    key: "retries",
    label: "Retry health",
    path: "/monitor/diagnostics/retries",
    description: "Retry activation, transport recovery, rules, and first-attempt failures.",
  },
  {
    key: "failures",
    label: "Failure map",
    path: "/monitor/diagnostics/failures",
    description: "Ranked error, listener, route, target, and agent dimensions.",
  },
  {
    key: "samples",
    label: "Request samples",
    path: "/monitor/diagnostics/samples",
    description: "Retained non-success, proxy-failure, and retry request evidence.",
  },
] as const satisfies ReadonlyArray<{
  key: DiagnosticsSectionKey;
  label: string;
  path: string;
  description: string;
}>;

export function normalizeDiagnosticsSection(value: unknown): DiagnosticsSectionKey {
  const section = Array.isArray(value) ? value[0] : value;
  if (section === "retries" || section === "failures" || section === "samples") return section;
  return "overview";
}

export function filterDiagnosticSamples<T extends DashboardDiagnosticsSample>(
  samples: readonly T[],
  filter: DiagnosticDimensionFilter | null,
): T[] {
  if (!filter) return [...samples];
  return samples.filter((sample) => diagnosticSampleDimensionValue(sample, filter.key) === filter.label);
}

export function diagnosticSampleDimensionValue(
  sample: DashboardDiagnosticsSample,
  key: DiagnosticDimensionKey,
): string {
  switch (key) {
    case "error": return sample.errorKind;
    case "listener": return sample.listenerLabel;
    case "route": return sample.routeLabel;
    case "target": return sample.routeTargetLabel;
    case "agent": return sample.agentLabel;
    case "retry-error": return sample.retryErrorKind;
    case "retry-agent": return sample.retryFailedAgentLabel;
  }
}

export type DiagnosticsTimeBasis = "window" | "live" | "since-start";

export type DiagnosticTone = "success" | "warning" | "error" | "neutral";

type DimensionCounts = Readonly<{
  label: string;
  requests: bigint;
  clientError: bigint;
  serverError: bigint;
  internalError: bigint;
}>;

type OutcomeCounts = Readonly<{
  requests: bigint;
  success: bigint;
  clientError: bigint;
  serverError: bigint;
  nonSuccess: bigint;
  proxyFailure: bigint;
}>;

export type OutcomeSegment = Readonly<{
  key: "success" | "client-error" | "server-error" | "other";
  label: string;
  count: bigint;
  share: number;
}>;

/**
 * Splits windowed request outcomes into non-overlapping segments for a single
 * proportional bar. Proxy failures overlap the status classes, so they are
 * reported separately rather than stacked.
 */
export function outcomeSegments(outcome: OutcomeCounts | null | undefined): OutcomeSegment[] {
  if (!outcome || outcome.requests <= 0n) return [];
  const classified = outcome.success + outcome.clientError + outcome.serverError;
  const other = outcome.requests > classified ? outcome.requests - classified : 0n;
  const segments: Array<Omit<OutcomeSegment, "share">> = [
    { key: "success", label: "2xx–3xx", count: outcome.success },
    { key: "client-error", label: "4xx", count: outcome.clientError },
    { key: "server-error", label: "5xx", count: outcome.serverError },
    { key: "other", label: "No status", count: other },
  ];
  return segments.map((segment) => ({ ...segment, share: ratio(segment.count, outcome.requests) }));
}

export type DiagnosticVerdict = Readonly<{
  tone: DiagnosticTone;
  headline: string;
  basis: "proxy-failure" | "server-error" | "non-success" | "clear" | "idle";
}>;

export function diagnosticVerdict(outcome: OutcomeCounts | null | undefined): DiagnosticVerdict {
  if (!outcome || outcome.requests <= 0n) {
    return { tone: "neutral", headline: "No proxied requests in this window", basis: "idle" };
  }
  if (outcome.proxyFailure > 0n) {
    return {
      tone: "error",
      headline: `${formatNumber(outcome.proxyFailure)} proxy ${plural(outcome.proxyFailure, "failure", "failures")}`,
      basis: "proxy-failure",
    };
  }
  if (outcome.serverError > 0n) {
    return {
      tone: "error",
      headline: `${formatNumber(outcome.serverError)} upstream 5xx ${plural(outcome.serverError, "response", "responses")}`,
      basis: "server-error",
    };
  }
  if (outcome.nonSuccess > 0n) {
    return {
      tone: "warning",
      headline: `${formatNumber(outcome.nonSuccess)} client-error ${plural(outcome.nonSuccess, "response", "responses")}`,
      basis: "non-success",
    };
  }
  return { tone: "success", headline: "All requests succeeded", basis: "clear" };
}

export type LeadingSignal = Readonly<{
  key: DiagnosticDimensionKey;
  title: string;
  label: string;
  failures: bigint;
  nonSuccess: bigint;
  requests: bigint;
  /** Share of this dimension's proxy failures (or non-success when no failures) held by the leader. */
  share: number;
  measure: "failures" | "non-success";
  contenders: number;
}>;

/** Ranks rows by proxy failures, then non-success responses, then request volume. */
export function rankDimensionRows<T extends DimensionCounts>(rows: readonly T[] | undefined): T[] {
  return [...(rows ?? [])].sort((left, right) => {
    if (left.internalError !== right.internalError) return left.internalError > right.internalError ? -1 : 1;
    const leftNonSuccess = left.clientError + left.serverError;
    const rightNonSuccess = right.clientError + right.serverError;
    if (leftNonSuccess !== rightNonSuccess) return leftNonSuccess > rightNonSuccess ? -1 : 1;
    if (left.requests === right.requests) return 0;
    return left.requests > right.requests ? -1 : 1;
  });
}

/**
 * Returns the top contributor for one failure dimension, or null when no row
 * carries a failure or non-success response.
 */
export function leadingSignal(
  key: DiagnosticDimensionKey,
  title: string,
  rows: readonly DimensionCounts[] | undefined,
): LeadingSignal | null {
  const ranked = rankDimensionRows(rows);
  const leader = ranked[0];
  if (!leader) return null;
  const leaderNonSuccess = leader.clientError + leader.serverError;
  if (leader.internalError <= 0n && leaderNonSuccess <= 0n) return null;
  const measure = leader.internalError > 0n ? "failures" : "non-success";
  const total = ranked.reduce((sum, row) => sum + (measure === "failures" ? row.internalError : row.clientError + row.serverError), 0n);
  const contenders = ranked.filter((row) => (measure === "failures" ? row.internalError : row.clientError + row.serverError) > 0n).length;
  return {
    key,
    title,
    label: leader.label,
    failures: leader.internalError,
    nonSuccess: leaderNonSuccess,
    requests: leader.requests,
    share: ratio(measure === "failures" ? leader.internalError : leaderNonSuccess, total),
    measure,
    contenders,
  };
}

export type DiagnosticsFreshness = Readonly<{
  ageLabel: string;
  stale: boolean;
}>;

const STALE_AFTER_MS: Record<string, number> = {
  "5m": 60_000,
  "1h": 5 * 60_000,
  "24h": 15 * 60_000,
  "30d": 60 * 60_000,
};

/** Describes snapshot age; a snapshot is stale once it is old relative to its window. */
export function diagnosticsFreshness(
  generatedAtUnixMillis: bigint | null | undefined,
  nowMillis: number,
  windowLabel: string,
): DiagnosticsFreshness {
  if (generatedAtUnixMillis === null || generatedAtUnixMillis === undefined || generatedAtUnixMillis <= 0n) {
    return { ageLabel: "not loaded", stale: false };
  }
  const ageMs = Math.max(0, nowMillis - Number(generatedAtUnixMillis));
  const threshold = STALE_AFTER_MS[windowLabel] ?? 5 * 60_000;
  return { ageLabel: formatAge(ageMs), stale: ageMs >= threshold };
}

export function formatAge(ageMs: number): string {
  if (!Number.isFinite(ageMs) || ageMs < 0) return "unknown age";
  const seconds = Math.floor(ageMs / 1000);
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds.toString()}s ago`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes.toString()}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours.toString()}h ago`;
  return `${Math.floor(hours / 24).toString()}d ago`;
}

export type CapacityMeter = Readonly<{
  ratio: number | null;
  tone: DiagnosticTone;
}>;

/** Utilisation of a bounded resource; at or over the limit is an error, 85% a warning. */
export function capacityMeter(used: bigint, limit: bigint): CapacityMeter {
  if (limit <= 0n) return { ratio: used > 0n ? 1 : null, tone: used > 0n ? "error" : "neutral" };
  const value = ratio(used, limit);
  if (used >= limit) return { ratio: Math.min(1, value), tone: "error" };
  if (value >= 0.85) return { ratio: value, tone: "warning" };
  return { ratio: value, tone: "success" };
}

export type SampleFacet = Readonly<{
  label: string;
  count: number;
}>;

/** Counts distinct non-empty values for one dimension across loaded samples. */
export function sampleFacets(
  samples: readonly DashboardDiagnosticsSample[],
  key: DiagnosticDimensionKey,
  limit = 6,
): SampleFacet[] {
  const counts = new Map<string, number>();
  for (const sample of samples) {
    const value = diagnosticSampleDimensionValue(sample, key);
    if (!value) continue;
    counts.set(value, (counts.get(value) ?? 0) + 1);
  }
  return [...counts.entries()]
    .map(([label, count]) => ({ label, count }))
    .sort((left, right) => right.count - left.count || left.label.localeCompare(right.label))
    .slice(0, limit);
}

function ratio(part: bigint, whole: bigint): number {
  if (whole <= 0n || part <= 0n) return 0;
  const scale = 1_000_000n;
  return Number((part * scale) / whole) / Number(scale);
}

function plural(count: bigint, one: string, many: string): string {
  return count === 1n ? one : many;
}


// Shared vocabulary and formatting for the diagnostics sections --------------

export const DIMENSION_TITLES: Record<DiagnosticDimensionKey, string> = {
  error: "Error kinds",
  listener: "Listeners",
  route: "Routes",
  target: "Route targets",
  agent: "Agents",
  "retry-error": "First retry error",
  "retry-agent": "First-failed agent",
};

export const DIMENSION_NOUNS: Record<DiagnosticDimensionKey, string> = {
  error: "error kind",
  listener: "listener",
  route: "route",
  target: "route target",
  agent: "agent",
  "retry-error": "first retry error",
  "retry-agent": "first-failed agent",
};

/** Clamp a protobuf counter into a safe, non-negative JS number. */
export function diagnosticNumber(value: bigint | number): number {
  if (typeof value === "number") {
    return Number.isFinite(value) ? Math.max(0, value) : 0;
  }
  if (value <= 0n) return 0;
  const max = BigInt(Number.MAX_SAFE_INTEGER);
  return Number(value > max ? max : value);
}

export function formatSampleTime(value: bigint): string {
  const millis = diagnosticNumber(value);
  if (millis <= 0) return "-";
  const date = new Date(millis);
  if (Number.isNaN(date.getTime())) return "Invalid timestamp";
  return new Intl.DateTimeFormat(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  }).format(date);
}

export function formatClockTime(value: bigint, withDate: boolean): string {
  const millis = diagnosticNumber(value);
  if (millis <= 0) return "-";
  const date = new Date(millis);
  if (Number.isNaN(date.getTime())) return "Invalid time";
  return new Intl.DateTimeFormat(undefined, withDate
    ? { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }
    : { hour: "2-digit", minute: "2-digit", second: "2-digit" }).format(date);
}

export function sampleStatusLabel(sample: Pick<DashboardDiagnosticsSample, "statusCode">): string {
  return sample.statusCode > 0n ? sample.statusCode.toString() : "-";
}

export function retrySampleLabel(sample: Pick<DashboardDiagnosticsSample, "retryOutcome" | "retryCount">): string {
  const outcomeLabel = sample.retryOutcome || "attempted";
  if (sample.retryCount <= 0n) return `retry ${outcomeLabel}`;
  return `${sample.retryCount.toString()} ${sample.retryCount === 1n ? "retry" : "retries"} · ${outcomeLabel}`;
}

export function sampleRowClass(sample: Pick<DashboardDiagnosticsSample, "errorKind" | "statusCode">): string {
  if (sample.errorKind) return "dx-sample-row dx-sample-row--failure";
  if (sample.statusCode >= 500n) return "dx-sample-row dx-sample-row--server";
  if (sample.statusCode >= 400n) return "dx-sample-row dx-sample-row--client";
  return "dx-sample-row";
}

export function capacityConstraintLabel(constraint: string): string {
  switch (constraint) {
    case "total_budget": return "Server total full";
    case "public_budget": return "Public stream lane full";
    case "pooled_budget": return "Reusable stream lane full";
    case "control_budget": return "Health-check lane full";
    case "session_budget": return "Selected agent session full";
    case "session_opening_limit": return "Agent stream-opening backlog full";
    case "fair_turn": return "Waiting for fair admission turn";
    case "queue_full": return "Global admission queue full";
    case "key_queue_full": return "Route admission queue full";
    case "class_disabled": return "Admission lane disabled";
    default: return constraint || "Unknown constraint";
  }
}
