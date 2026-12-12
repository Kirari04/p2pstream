import { describe, expect, test } from "bun:test";
import { PublicRouteTargetTransport, TrafficTraceStage } from "@/gen/proto/p2pstream/v1/management_pb";
import { TrafficRequestPathCache, WAF_KEY, createTrafficFlowConfigIndex, listenerKey, routeKey, targetKey } from "@/lib/trafficFlowLayout";
import { edgeKey } from "@/lib/trafficFlowGraph";
import {
  isProblemTraceRequest,
  summarizeTrafficFlow,
  traceMatchesNodeFilter,
  trafficFlowStopNode,
} from "@/lib/trafficFlowSummary";
import { newTraceRequest } from "@/lib/trafficTraceStore";
import type { TraceRequest } from "@/types/trafficTrace";

const index = createTrafficFlowConfigIndex(null);
const cache = new TrafficRequestPathCache();
const pathFor = (request: TraceRequest) => cache.get(request, index);

function request(id: string, overrides: Partial<TraceRequest>): TraceRequest {
  return {
    ...newTraceRequest(id, 0),
    listenerId: 1n,
    routeId: 5n,
    routeTargetId: 9n,
    routeTargetTransport: PublicRouteTargetTransport.DIRECT,
    ...overrides,
  };
}

describe("trafficFlowSummary", () => {
  test("classifies problems by stage and status", () => {
    expect(isProblemTraceRequest(request("a", { stage: TrafficTraceStage.RESPONSE_SENT, statusCode: 200n }))).toBe(false);
    expect(isProblemTraceRequest(request("b", { stage: TrafficTraceStage.RESPONSE_SENT, statusCode: 404n }))).toBe(true);
    expect(isProblemTraceRequest(request("c", { stage: TrafficTraceStage.WAF_BLOCKED }))).toBe(true);
    expect(isProblemTraceRequest(null)).toBe(false);
  });

  test("attributes a failure that ended at the response to the step that produced it", () => {
    const failed = request("failed", { stage: TrafficTraceStage.FAILED, statusCode: 502n });
    expect(trafficFlowStopNode(pathFor(failed))).toBe("upstream");
    const blocked = request("blocked", { stage: TrafficTraceStage.WAF_BLOCKED, statusCode: 403n, wafRuleId: 3n });
    expect(trafficFlowStopNode(pathFor(blocked))).toBe(WAF_KEY);
  });

  test("counts traffic through nodes and edges and ranks stop points", () => {
    const requests = [
      request("newest-fail", { stage: TrafficTraceStage.FAILED, statusCode: 502n }),
      request("ok", { stage: TrafficTraceStage.RESPONSE_SENT, statusCode: 200n }),
      request("older-fail", { stage: TrafficTraceStage.FAILED, statusCode: 504n }),
      request("blocked", { stage: TrafficTraceStage.WAF_BLOCKED, statusCode: 403n, wafRuleId: 3n }),
      request("in-flight", { stage: TrafficTraceStage.ROUTE_RESOLVED }),
    ];
    const summary = summarizeTrafficFlow(requests, pathFor);

    expect(summary.total).toBe(5);
    expect(summary.ok).toBe(1);
    expect(summary.problems).toBe(3);
    expect(summary.inFlight).toBe(1);
    expect(summary.nodes.get(listenerKey(1n))?.through).toBe(5);
    expect(summary.nodes.get(routeKey(5n))?.through).toBe(4);
    expect(summary.nodes.get("upstream")).toEqual({ through: 3, problems: 2 });
    expect(summary.edges.get(edgeKey(targetKey(9n), "upstream"))).toEqual({ through: 3, problems: 2 });
    expect(summary.stops.map((stop) => [stop.nodeKey, stop.problems])).toEqual([["upstream", 2], [WAF_KEY, 1]]);
    expect(summary.stops[0].latestRequestId).toBe("newest-fail");
  });

  test("filters traces that passed or stopped at a node", () => {
    const failed = request("failed", { stage: TrafficTraceStage.FAILED, statusCode: 502n });
    const inFlight = request("pending", { stage: TrafficTraceStage.ROUTE_RESOLVED });
    expect(traceMatchesNodeFilter(failed, pathFor(failed), { nodeKey: "upstream", mode: "stopped" })).toBe(true);
    expect(traceMatchesNodeFilter(failed, pathFor(failed), { nodeKey: routeKey(5n), mode: "stopped" })).toBe(false);
    expect(traceMatchesNodeFilter(failed, pathFor(failed), { nodeKey: routeKey(5n), mode: "through" })).toBe(true);
    expect(traceMatchesNodeFilter(inFlight, pathFor(inFlight), { nodeKey: routeKey(5n), mode: "through" })).toBe(true);
    expect(traceMatchesNodeFilter(inFlight, pathFor(inFlight), { nodeKey: targetKey(9n), mode: "through" })).toBe(false);
  });
});
