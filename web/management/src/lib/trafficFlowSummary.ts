import { TrafficTraceStage } from "@/gen/proto/p2pstream/v1/management_pb";
import type { TrafficRequestPathCacheEntry } from "@/lib/trafficFlowLayout";
import { edgeKey } from "@/lib/trafficFlowGraph";
import { isTerminalStage } from "@/lib/trafficTraceStore";
import type { TraceRequest } from "@/types/trafficTrace";

export type TrafficFlowOutcome = "ok" | "problem" | "in-flight";

export type TrafficFlowNodeTraffic = {
  /** Requests in the window whose path reached this node. */
  through: number;
  /** Problem requests whose path stopped at this node. */
  problems: number;
};

export type TrafficFlowEdgeTraffic = {
  through: number;
  problems: number;
};

export type TrafficFlowStop = {
  nodeKey: string;
  problems: number;
  latestRequestId: string;
};

export type TrafficFlowSummary = {
  total: number;
  ok: number;
  problems: number;
  inFlight: number;
  nodes: Map<string, TrafficFlowNodeTraffic>;
  edges: Map<string, TrafficFlowEdgeTraffic>;
  /** Stop points for problem requests, most problems first. */
  stops: TrafficFlowStop[];
};

export type TrafficFlowNodeFilter = {
  nodeKey: string;
  nodeLabel: string;
  mode: "through" | "stopped";
};

export function isProblemTraceRequest(request: Pick<TraceRequest, "stage" | "statusCode"> | null | undefined): boolean {
  if (!request) return false;
  if (
    request.stage === TrafficTraceStage.FAILED ||
    request.stage === TrafficTraceStage.WAF_BLOCKED ||
    request.stage === TrafficTraceStage.RATE_LIMITED ||
    request.stage === TrafficTraceStage.ACCESS_DENIED
  ) return true;
  return request.statusCode >= 400n;
}

export function traceRequestOutcome(request: Pick<TraceRequest, "stage" | "statusCode">): TrafficFlowOutcome {
  if (isProblemTraceRequest(request)) return "problem";
  return isTerminalStage(request.stage) ? "ok" : "in-flight";
}

/**
 * The node where a request's visible journey ended. A request that ended at
 * the response node is attributed to the step that produced the response.
 */
export function trafficFlowStopNode(entry: Pick<TrafficRequestPathCacheEntry, "path" | "targetIndex">): string {
  const { path } = entry;
  if (!path.length) return "";
  const index = Math.min(Math.max(entry.targetIndex, 0), path.length - 1);
  const node = path[index];
  if (node === "response" && index > 0) return path[index - 1];
  return node;
}

/** Nodes the request has reached so far, ending at its current position. */
export function trafficFlowReachedPath(entry: Pick<TrafficRequestPathCacheEntry, "path" | "targetIndex">): string[] {
  const end = Math.min(Math.max(entry.targetIndex, 0), entry.path.length - 1);
  return entry.path.slice(0, end + 1);
}

export function traceMatchesNodeFilter(
  request: TraceRequest,
  entry: Pick<TrafficRequestPathCacheEntry, "path" | "targetIndex">,
  filter: Pick<TrafficFlowNodeFilter, "nodeKey" | "mode">,
): boolean {
  if (filter.mode === "stopped") {
    return isProblemTraceRequest(request) && trafficFlowStopNode(entry) === filter.nodeKey;
  }
  return trafficFlowReachedPath(entry).includes(filter.nodeKey);
}

export function summarizeTrafficFlow(
  requests: readonly TraceRequest[],
  requestPath: (request: TraceRequest) => Pick<TrafficRequestPathCacheEntry, "path" | "targetIndex">,
): TrafficFlowSummary {
  const nodes = new Map<string, TrafficFlowNodeTraffic>();
  const edges = new Map<string, TrafficFlowEdgeTraffic>();
  const stops = new Map<string, TrafficFlowStop>();
  let ok = 0;
  let problems = 0;
  let inFlight = 0;

  // Requests arrive newest first, so the first problem seen per stop is the latest.
  for (const request of requests) {
    const outcome = traceRequestOutcome(request);
    if (outcome === "ok") ok += 1;
    else if (outcome === "problem") problems += 1;
    else inFlight += 1;

    const entry = requestPath(request);
    const reached = trafficFlowReachedPath(entry);
    const stopNode = outcome === "problem" ? trafficFlowStopNode(entry) : "";
    const seen = new Set<string>();
    for (const key of reached) {
      if (seen.has(key)) continue;
      seen.add(key);
      const node = nodes.get(key) ?? { through: 0, problems: 0 };
      node.through += 1;
      nodes.set(key, node);
    }
    for (let index = 0; index < reached.length - 1; index += 1) {
      const key = edgeKey(reached[index], reached[index + 1]);
      const edge = edges.get(key) ?? { through: 0, problems: 0 };
      edge.through += 1;
      if (stopNode && reached[index + 1] === stopNode) edge.problems += 1;
      edges.set(key, edge);
    }
    if (stopNode) {
      const node = nodes.get(stopNode) ?? { through: 0, problems: 0 };
      node.problems += 1;
      nodes.set(stopNode, node);
      const stop = stops.get(stopNode);
      if (stop) {
        stop.problems += 1;
      } else {
        stops.set(stopNode, { nodeKey: stopNode, problems: 1, latestRequestId: request.requestId });
      }
    }
  }

  return {
    total: requests.length,
    ok,
    problems,
    inFlight,
    nodes,
    edges,
    stops: [...stops.values()].sort((a, b) => b.problems - a.problems || a.nodeKey.localeCompare(b.nodeKey)),
  };
}

export function emptyTrafficFlowSummary(): TrafficFlowSummary {
  return { total: 0, ok: 0, problems: 0, inFlight: 0, nodes: new Map(), edges: new Map(), stops: [] };
}
