import { describe, expect, test } from "bun:test";
import type { DashboardDiagnosticsSample } from "@/gen/proto/p2pstream/v1/management_pb";
import {
  DIAGNOSTICS_SECTIONS,
  capacityMeter,
  diagnosticVerdict,
  diagnosticsFreshness,
  filterDiagnosticSamples,
  leadingSignal,
  normalizeDiagnosticsSection,
  outcomeSegments,
  rankDimensionRows,
  sampleFacets,
  type DiagnosticDimensionFilter,
} from "@/lib/diagnosticsWorkbench";

function outcome(overrides: Partial<Record<"requests" | "success" | "clientError" | "serverError" | "nonSuccess" | "proxyFailure", bigint>>) {
  return {
    requests: 0n,
    success: 0n,
    clientError: 0n,
    serverError: 0n,
    nonSuccess: 0n,
    proxyFailure: 0n,
    ...overrides,
  };
}

function dimension(label: string, requests: bigint, internalError: bigint, clientError = 0n, serverError = 0n) {
  return { label, requests, internalError, clientError, serverError };
}

function sample(overrides: Partial<DashboardDiagnosticsSample>): DashboardDiagnosticsSample {
  return {
    errorKind: "",
    listenerLabel: "",
    routeLabel: "",
    routeTargetLabel: "",
    agentLabel: "",
    retryErrorKind: "",
    retryFailedAgentLabel: "",
    ...overrides,
  } as DashboardDiagnosticsSample;
}

describe("diagnostics workbench", () => {
  test("defines stable routed investigation sections", () => {
    expect(DIAGNOSTICS_SECTIONS.map((section) => section.key)).toEqual([
      "overview",
      "retries",
      "failures",
      "samples",
    ]);
    expect(DIAGNOSTICS_SECTIONS.map((section) => section.path)).toEqual([
      "/monitor/diagnostics/overview",
      "/monitor/diagnostics/retries",
      "/monitor/diagnostics/failures",
      "/monitor/diagnostics/samples",
    ]);
  });

  test("normalizes absent and untrusted section values to overview", () => {
    expect(normalizeDiagnosticsSection("samples")).toBe("samples");
    expect(normalizeDiagnosticsSection(["retries", "samples"])).toBe("retries");
    expect(normalizeDiagnosticsSection("../../settings/api-tokens")).toBe("overview");
    expect(normalizeDiagnosticsSection(undefined)).toBe("overview");
  });

  test("applies one visible exact-match filter to loaded samples", () => {
    const samples = [
      sample({ errorKind: "agent_server_capacity", agentLabel: "edge-01" }),
      sample({ errorKind: "agent_server_capacity_extra", agentLabel: "edge-02" }),
      sample({ errorKind: "agent_server_capacity", agentLabel: "edge-03" }),
    ];
    const filter: DiagnosticDimensionFilter = {
      key: "error",
      label: "agent_server_capacity",
      title: "Error kinds",
    };

    expect(filterDiagnosticSamples(samples, filter).map((row) => row.agentLabel)).toEqual(["edge-01", "edge-03"]);
    expect(filterDiagnosticSamples(samples, null)).toEqual(samples);
  });

  test("keeps retry attribution distinct from final agent attribution", () => {
    const samples = [
      sample({ agentLabel: "recovered-on", retryFailedAgentLabel: "first-failed" }),
      sample({ agentLabel: "first-failed", retryFailedAgentLabel: "different-first-failure" }),
    ];
    const filter: DiagnosticDimensionFilter = {
      key: "retry-agent",
      label: "first-failed",
      title: "First-failed agent",
    };

    expect(filterDiagnosticSamples(samples, filter).map((row) => row.agentLabel)).toEqual(["recovered-on"]);
  });

  test("splits outcomes into non-overlapping status segments", () => {
    const segments = outcomeSegments(outcome({ requests: 100n, success: 70n, clientError: 10n, serverError: 15n, nonSuccess: 25n, proxyFailure: 12n }));
    expect(segments.map((segment) => [segment.key, segment.count])).toEqual([
      ["success", 70n],
      ["client-error", 10n],
      ["server-error", 15n],
      ["other", 5n],
    ]);
    expect(segments[0]?.share).toBeCloseTo(0.7);
    expect(outcomeSegments(outcome({}))).toEqual([]);
  });

  test("leads the verdict with proxy failures before status classes", () => {
    expect(diagnosticVerdict(outcome({ requests: 10n, serverError: 4n, nonSuccess: 4n, proxyFailure: 1n }))).toMatchObject({ basis: "proxy-failure", tone: "error", headline: "1 proxy failure" });
    expect(diagnosticVerdict(outcome({ requests: 10n, serverError: 1200n, nonSuccess: 1200n }))).toMatchObject({ basis: "server-error", headline: "1,200 upstream 5xx responses" });
    expect(diagnosticVerdict(outcome({ requests: 10n, clientError: 2n, nonSuccess: 2n }))).toMatchObject({ basis: "non-success", tone: "warning" });
    expect(diagnosticVerdict(outcome({ requests: 10n, success: 10n }))).toMatchObject({ basis: "clear", tone: "success" });
    expect(diagnosticVerdict(outcome({}))).toMatchObject({ basis: "idle", tone: "neutral" });
  });

  test("ranks dimension rows by failures, non-success, then volume", () => {
    const ranked = rankDimensionRows([
      dimension("busy", 900n, 0n, 5n),
      dimension("failing", 10n, 3n),
      dimension("erroring", 50n, 0n, 0n, 20n),
    ]);
    expect(ranked.map((row) => row.label)).toEqual(["failing", "erroring", "busy"]);
  });

  test("reports the leading contributor and its share of the dimension", () => {
    const signal = leadingSignal("route", "Routes", [
      dimension("api", 400n, 30n),
      dimension("static", 100n, 10n),
      dimension("idle", 100n, 0n),
    ]);
    expect(signal).toMatchObject({ label: "api", failures: 30n, measure: "failures", contenders: 2 });
    expect(signal?.share).toBeCloseTo(0.75);

    const nonSuccessOnly = leadingSignal("listener", "Listeners", [dimension("public", 10n, 0n, 2n, 2n)]);
    expect(nonSuccessOnly).toMatchObject({ measure: "non-success", nonSuccess: 4n, share: 1 });
    expect(leadingSignal("agent", "Agents", [dimension("healthy", 10n, 0n)])).toBeNull();
    expect(leadingSignal("agent", "Agents", undefined)).toBeNull();
  });

  test("marks snapshots stale relative to their window", () => {
    expect(diagnosticsFreshness(10_000n, 12_000, "5m")).toEqual({ ageLabel: "just now", stale: false });
    expect(diagnosticsFreshness(10_000n, 10_000 + 61_000, "5m")).toEqual({ ageLabel: "1m ago", stale: true });
    expect(diagnosticsFreshness(10_000n, 10_000 + 61_000, "1h").stale).toBe(false);
    expect(diagnosticsFreshness(0n, 1, "1h")).toEqual({ ageLabel: "not loaded", stale: false });
  });

  test("grades bounded capacity utilisation", () => {
    expect(capacityMeter(10n, 100n)).toEqual({ ratio: 0.1, tone: "success" });
    expect(capacityMeter(90n, 100n).tone).toBe("warning");
    expect(capacityMeter(100n, 100n)).toEqual({ ratio: 1, tone: "error" });
    expect(capacityMeter(0n, 0n)).toEqual({ ratio: null, tone: "neutral" });
    expect(capacityMeter(3n, 0n)).toEqual({ ratio: 1, tone: "error" });
  });

  test("counts loaded-sample facets without empty values", () => {
    const samples = [
      sample({ errorKind: "dial_timeout" }),
      sample({ errorKind: "agent_server_capacity" }),
      sample({ errorKind: "agent_server_capacity" }),
      sample({ errorKind: "" }),
    ];
    expect(sampleFacets(samples, "error")).toEqual([
      { label: "agent_server_capacity", count: 2 },
      { label: "dial_timeout", count: 1 },
    ]);
  });
});
