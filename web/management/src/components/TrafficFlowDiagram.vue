<script setup lang="ts">
import { computed, markRaw, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  MarkerType,
  Position,
  VueFlow,
  useVueFlow,
  type Edge,
  type EdgeTypesObject,
  type Node,
  type NodeMouseEvent,
  type NodeTypesObject,
} from "@vue-flow/core";
import { NButton } from "naive-ui";
import SegmentedControl from "@/components/ui/SegmentedControl.vue";
import TrafficFlowColumnLabel from "@/components/TrafficFlowColumnLabel.vue";
import TrafficFlowEdge from "@/components/TrafficFlowEdge.vue";
import TrafficFlowNode from "@/components/TrafficFlowNode.vue";
import {
  CACHE_KEY,
  TrafficRequestPathCache,
  createTrafficFlowConfigIndex,
  type TrafficRequestPathCacheEntry,
  type TrafficFlowDetail,
} from "@/lib/trafficFlowLayout";
import {
  buildTrafficFlowGraph,
  buildTrafficFlowEdgeRoutes,
  cacheStatusForTone,
  compactTrafficFlowColumns,
  cacheTonePriority,
  edgeKey,
  nodeBounds,
  pointInsideBounds,
  routeToMotionPoints,
} from "@/lib/trafficFlowGraph";
import {
  activeVisualTokens,
  advanceVisualToken,
  cacheStorePulseActive,
  createVisualToken,
  nextFrameStressState,
  renderedTokenCap,
  resetFrameStressState,
  shouldEnqueueCacheStorePulse,
  tokenColorClass,
  updateVisualToken,
  visualTokenOpacity,
  visualTokenPoint,
} from "@/lib/trafficFlowAnimation";
import {
  CACHE_PROXIMITY_PX,
  CACHE_STORE_PULSE_MS,
  FLOW_ID,
  NODE_HEIGHT,
  NODE_WIDTH,
  type CacheNodeStatus,
  type CacheStorePulse,
  type Point,
  type TrafficColumnLabelData,
  type TrafficNodeData,
  type VisualToken,
} from "@/lib/trafficFlowModel";
import {
  buildMotionNodeBox,
  buildMotionPlan,
  type MotionNodeBox,
  type MotionPlan,
  type MotionPoint,
} from "@/lib/trafficMotion";
import type { GetPublicProxyConfigResponse } from "@/gen/proto/p2pstream/v1/management_pb";
import type { TrafficFlowEditRequest } from "@/types/trafficFlowEdit";
import type { TraceRequest } from "@/types/trafficTrace";
import { diagnosticExcerpt, diagnosticInspectionText } from "@/lib/diagnosticText";
import type { TrafficFlowNodeFilter, TrafficFlowSummary } from "@/lib/trafficFlowSummary";
import "@vue-flow/core/dist/style.css";
import "@vue-flow/core/dist/theme-default.css";

const props = withDefaults(
  defineProps<{
    config: GetPublicProxyConfigResponse | null;
    /** Requests animated as moving dots (newest first). */
    requests: TraceRequest[];
    /** Wider retained window used for observed nodes and the latest-problem lookup. */
    windowRequests?: TraceRequest[];
    summary?: TrafficFlowSummary | null;
    nodeFilter?: TrafficFlowNodeFilter | null;
    tracingEnabled?: boolean;
  }>(),
  { tracingEnabled: false, windowRequests: undefined, summary: null, nodeFilter: null },
);

const detail = defineModel<TrafficFlowDetail>("detail", { default: "sites" });
const detailOptions: { value: TrafficFlowDetail; label: string }[] = [
  { value: "sites", label: "Sites" },
  { value: "routes", label: "Routes" },
];

const emit = defineEmits<{
  (event: "select", request: TraceRequest): void;
  (event: "active-change", count: number): void;
  (event: "skipped-change", count: number): void;
  (event: "edit-node", request: TrafficFlowEditRequest): void;
  (event: "filter-node", filter: TrafficFlowNodeFilter): void;
}>();

type ColumnGroup = { key: string; label: string; columns: number[] };

const COLUMN_GROUPS: ColumnGroup[] = [
  { key: "entry", label: "Entry", columns: [0] },
  { key: "listeners", label: "Listeners", columns: [1] },
  { key: "policy", label: "Policy", columns: [2, 3, 4] },
  { key: "routes", label: "Routes", columns: [5] },
  { key: "targets", label: "Targets", columns: [6] },
  { key: "delivery", label: "Delivery", columns: [7, 8, 9] },
  { key: "exit", label: "Client", columns: [10] },
];
const COLUMN_LABEL_HEIGHT = 22;
const COLUMN_LABEL_GAP = 26;
/** Below this zoom node text is unreadable; narrow canvases pan instead of shrinking further. */
const MIN_READABLE_ZOOM = 0.5;
const FIT_PADDING_PX = 24;

const KIND_LABELS: Record<TrafficNodeData["kind"], string> = {
  ingress: "Entry",
  listener: "Listener",
  waf: "WAF",
  "rate-limit": "Rate limit",
  "traffic-shaper": "Traffic shaper",
  cache: "Cache",
  route: "Route",
  site: "Site",
  target: "Target",
  redirect: "Redirect",
  agent: "Agent",
  upstream: "Upstream",
  response: "Response",
};

const legendItems = [
  { key: "in-flight", label: "In flight" },
  { key: "success", label: "Completed" },
  { key: "client-error", label: "4xx, blocked, or limited" },
  { key: "server-error", label: "5xx or failed" },
] as const;

const numberFormat = new Intl.NumberFormat();

const nodeTypes: NodeTypesObject = {
  traffic: markRaw(TrafficFlowNode),
  trafficColumn: markRaw(TrafficFlowColumnLabel),
};
const edgeTypes: EdgeTypesObject = {
  trafficBypass: markRaw(TrafficFlowEdge),
};

const { fitView, setViewport, viewport } = useVueFlow(FLOW_ID);
const configIndex = computed(() => createTrafficFlowConfigIndex(props.config));
const requestPathCache = new TrafficRequestPathCache();
const tokenMotionPlanCache = new Map<string, MotionPlan>();
const flowShellRef = ref<HTMLElement | null>(null);
const visualTokens = ref<VisualToken[]>([]);
const cacheStorePulses = ref<CacheStorePulse[]>([]);
const rafNow = ref(typeof performance === "undefined" ? Date.now() : performance.now());
const skippedVisualizations = ref(0);
const isDiagramClipped = ref(false);
const isAnimationStressed = ref(false);
const seenRequestIds = new Set<string>();
const seenCacheStorePulseRequestIds = new Set<string>();
let rafId: number | null = null;
let didInitialFit = false;
let frameStressState = resetFrameStressState();
let resizeObserver: ResizeObserver | null = null;
let resizeFitTimer: number | null = null;

const graphRequests = computed(() => props.windowRequests ?? props.requests);
const hasTrafficWindow = computed(() => (props.summary?.total ?? 0) > 0);

const layout = computed(() => compactTrafficFlowColumns(buildTrafficFlowGraph({
  config: props.config,
  requests: graphRequests.value,
  configIndex: configIndex.value,
  requestPath: cachedRequestPath,
  detail: detail.value,
})));
const diagramHeight = computed(() => {
  const rows = layout.value.nodes.map((node) => node.y);
  const span = rows.length ? Math.max(...rows) - Math.min(...rows) : 0;
  return `${span + NODE_HEIGHT + COLUMN_LABEL_HEIGHT + COLUMN_LABEL_GAP + FIT_PADDING_PX * 2}px`;
});

const activeCacheStatus = computed<CacheNodeStatus | undefined>(() => {
  const cacheNode = layout.value.nodeByKey.get(CACHE_KEY);
  if (!cacheNode) return undefined;
  rafNow.value;
  const candidates: CacheNodeStatus[] = [];
  const bounds = nodeBounds(cacheNode);
  const expandedBounds = {
    left: bounds.left - CACHE_PROXIMITY_PX,
    right: bounds.right + CACHE_PROXIMITY_PX,
    top: bounds.top - CACHE_PROXIMITY_PX,
    bottom: bounds.bottom + CACHE_PROXIMITY_PX,
  };
  for (const token of visualTokens.value) {
    if (!token.cacheTone || !token.path.includes(CACHE_KEY)) continue;
    const point = tokenPoint(token);
    if (!point || !pointInsideBounds(point, expandedBounds)) continue;
    candidates.push(cacheStatusForTone(token.cacheTone));
  }
  return candidates.sort((a, b) => cacheTonePriority(b.tone) - cacheTonePriority(a.tone))[0];
});

const trafficNodes = computed<Node<TrafficNodeData>[]>(() =>
  layout.value.nodes.map((node) => ({
    id: node.key,
    type: "traffic",
    position: { x: node.x, y: node.y },
    width: NODE_WIDTH,
    height: NODE_HEIGHT,
    sourcePosition: Position.Right,
    targetPosition: Position.Left,
    selectable: false,
    draggable: false,
    connectable: false,
    focusable: false,
    data: {
      label: node.label,
      subLabel: node.subLabel,
      kind: node.kind,
      editTargets: node.editTargets,
      agentStatus: node.agentStatus,
      cacheStatus: node.kind === "cache" ? activeCacheStatus.value ?? node.cacheStatus : node.cacheStatus,
      traffic: hasTrafficWindow.value ? props.summary?.nodes.get(node.key) ?? { through: 0, problems: 0 } : undefined,
      focused: props.nodeFilter?.nodeKey === node.key,
    },
  })),
);

const columnLabelNodes = computed<Node<TrafficColumnLabelData>[]>(() => {
  const nodes = layout.value.nodes;
  if (!nodes.length) return [];
  const top = Math.min(...nodes.map((node) => node.y)) - COLUMN_LABEL_GAP - COLUMN_LABEL_HEIGHT;
  const labels: Node<TrafficColumnLabelData>[] = [];
  for (const group of COLUMN_GROUPS) {
    const groupNodes = nodes.filter((node) => group.columns.includes(node.column));
    if (!groupNodes.length) continue;
    const left = Math.min(...groupNodes.map((node) => node.x));
    const right = Math.max(...groupNodes.map((node) => node.x)) + NODE_WIDTH;
    labels.push({
      id: `column:${group.key}`,
      type: "trafficColumn",
      position: { x: left, y: top },
      width: right - left,
      height: COLUMN_LABEL_HEIGHT,
      style: { width: `${right - left}px`, height: `${COLUMN_LABEL_HEIGHT}px` },
      selectable: false,
      draggable: false,
      connectable: false,
      focusable: false,
      data: { label: group.key === "routes" && detail.value === "sites" ? "Sites" : group.label },
    });
  }
  return labels;
});

const flowNodes = computed<Node[]>(() => [...columnLabelNodes.value, ...trafficNodes.value]);

const flowEdges = computed<Edge[]>(() =>
  layout.value.edges.map((edge) => {
    const key = edgeKey(edge.from, edge.to);
    const route = edgeRoutes.value.get(key);
    const traffic = props.summary?.edges.get(key);
    const through = traffic?.through ?? 0;
    const problems = traffic?.problems ?? 0;
    // An edge reads as failing only when most of its traffic stopped with a problem
    // at its target; the target node itself always carries the exact problem count.
    const failing = problems > 0 && problems * 2 >= through;
    const stroke = failing
      ? "var(--app-error)"
      : through > 0
        ? "var(--app-text-muted)"
        : "color-mix(in srgb, var(--app-border), var(--app-text-muted) 45%)";
    const maxThrough = Math.max(1, props.summary?.total ?? 1);
    const strokeWidth = through > 0 ? 1.5 + 2 * Math.sqrt(through / maxThrough) : 1.25;
    return {
      id: key,
      source: edge.from,
      target: edge.to,
      type: edge.route === "default" ? "default" : "trafficBypass",
      animated: false,
      selectable: false,
      focusable: false,
      class: failing ? "traffic-edge-problem" : through > 0 ? "traffic-edge-active" : "traffic-edge-idle",
      markerEnd: {
        type: MarkerType.ArrowClosed,
        color: stroke,
        markerUnits: "userSpaceOnUse",
        width: 20,
        height: 20,
      },
      style: {
        stroke,
        strokeWidth,
      },
      data: {
        path: route?.path,
      },
    };
  }),
);

const edgeRoutes = computed(() => buildTrafficFlowEdgeRoutes(layout.value));

const stopViews = computed(() => (props.summary?.stops ?? []).map((stop) => {
  const node = layout.value.nodeByKey.get(stop.nodeKey);
  const rawLabel = node?.label || stop.nodeKey;
  const exactLabel = diagnosticInspectionText(rawLabel);
  const kind = node ? KIND_LABELS[node.kind] : "Step";
  const kindIsLabel = kind.toLocaleLowerCase() === rawLabel.toLocaleLowerCase();
  return {
    ...stop,
    label: diagnosticExcerpt(rawLabel, 40).text,
    exactLabel,
    kind: kindIsLabel ? "" : kind,
    accessibleName: kindIsLabel ? exactLabel : `${kind} ${exactLabel}`,
  };
}));

const motionNodeBoxes = computed(() => {
  const boxes = new Map<string, MotionNodeBox>();
  for (const node of layout.value.nodes) {
    boxes.set(node.key, buildMotionNodeBox({
      key: node.key,
      x: node.x,
      y: node.y,
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
    }));
  }
  return boxes;
});

const motionEdgeRoutePoints = computed(() => {
  const routes = new Map<string, MotionPoint[]>();
  for (const [key, route] of edgeRoutes.value.entries()) {
    routes.set(key, routeToMotionPoints(route));
  }
  return routes;
});

const motionLayoutSignature = computed(() => {
  const nodeSignature = layout.value.nodes
    .map((node) => `${node.key}:${node.x}:${node.y}`)
    .join(";");
  const edgeSignature = layout.value.edges
    .map((edge) => `${edge.from}:${edge.to}:${edge.route}`)
    .join(";");
  return `${nodeSignature}|${edgeSignature}`;
});

const tokenViews = computed(() => {
  const transform = viewport.value;
  const now = rafNow.value;
  return visualTokens.value
    .map((token) => {
      const point = tokenPoint(token);
      if (!point) return null;
      return {
        token,
        x: point.x * transform.zoom + transform.x,
        y: point.y * transform.zoom + transform.y,
        colorClass: tokenColorClass(token),
        label: token.label,
        opacity: visualTokenOpacity(token, now),
        nearCache: isTokenNearCache(token, point),
      };
    })
    .filter((token): token is NonNullable<typeof token> => token !== null);
});

const cacheStorePulseViews = computed(() => {
  if (isAnimationStressed.value) return [];
  const cacheNode = layout.value.nodeByKey.get(CACHE_KEY);
  if (!cacheNode) return [];
  const transform = viewport.value;
  const center = {
    x: (cacheNode.x + NODE_WIDTH / 2) * transform.zoom + transform.x,
    y: (cacheNode.y + NODE_HEIGHT / 2) * transform.zoom + transform.y,
  };
  const now = rafNow.value;
  return cacheStorePulses.value
    .map((pulse) => {
      const age = now - pulse.startedAt;
      if (age < 0 || !cacheStorePulseActive(pulse.startedAt, now, CACHE_STORE_PULSE_MS)) return null;
      return {
        id: pulse.requestId,
        x: center.x,
        y: center.y,
        opacity: clamp(1 - age / CACHE_STORE_PULSE_MS, 0, 1),
      };
    })
    .filter((view): view is NonNullable<typeof view> => view !== null);
});

watch(
  () => props.requests,
  () => syncTokens(),
  { immediate: true },
);

watch(
  () => props.tracingEnabled,
  (enabled, previousEnabled) => {
    if (!enabled) {
      if (previousEnabled) {
        resetVisualPlayback(true);
      }
      return;
    }
    syncTokens();
  },
);

watch(
  () => visualTokens.value.length,
  (count) => emit("active-change", count),
  { immediate: true },
);

watch(
  skippedVisualizations,
  (count) => emit("skipped-change", count),
  { immediate: true },
);

watch(
  flowNodes,
  () => {
    if (didInitialFit || flowNodes.value.length === 0) return;
    didInitialFit = true;
    void nextTick(() => fitDiagram(0));
  },
  { immediate: true, flush: "post" },
);

// Refit when the set of stage columns changes (for example a WAF step first
// appears), since compaction shifts every downstream column.
watch(
  () => [...new Set(layout.value.nodes.map((node) => node.column))].sort((a, b) => a - b).join(","),
  (signature, previous) => {
    if (!didInitialFit || !previous || signature === previous) return;
    scheduleDiagramFit();
  },
  { flush: "post" },
);

watch(
  () => props.config,
  () => {
    requestPathCache.clear();
    tokenMotionPlanCache.clear();
  },
  { flush: "post" },
);

watch(
  motionLayoutSignature,
  () => {
    tokenMotionPlanCache.clear();
    for (const token of visualTokens.value) {
      updateToken(token, token.request);
    }
    if (visualTokens.value.length) {
      startAnimationLoop();
    }
  },
  { flush: "post" },
);

onMounted(() => {
  document.addEventListener("visibilitychange", handleVisibilityChange);
  if (typeof ResizeObserver !== "undefined" && flowShellRef.value) {
    resizeObserver = new ResizeObserver(scheduleDiagramFit);
    resizeObserver.observe(flowShellRef.value);
  } else {
    window.addEventListener("resize", scheduleDiagramFit);
  }
});

onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", handleVisibilityChange);
  if (resizeObserver) {
    resizeObserver.disconnect();
  } else {
    window.removeEventListener("resize", scheduleDiagramFit);
  }
  if (resizeFitTimer !== null) {
    window.clearTimeout(resizeFitTimer);
    resizeFitTimer = null;
  }
  stopAnimationLoop();
});

function syncTokens() {
  if (props.requests.length === 0) {
    resetVisualPlayback(false);
    return;
  }

  const requestById = new Map(props.requests.map((request) => [request.requestId, request]));
  requestPathCache.prune(new Set(requestById.keys()));
  pruneTokenMotionPlanCache(new Set(requestById.keys()));
  pruneSeenRequests(requestById);
  let changed = false;
  for (const token of visualTokens.value) {
    const request = requestById.get(token.requestId);
    if (!request) continue;
    if (maybeEnqueueCacheStorePulse(request)) {
      changed = true;
    }
    updateToken(token, request);
  }

  const oldestFirst = [...props.requests].reverse();
  for (const request of oldestFirst) {
    if (maybeEnqueueCacheStorePulse(request)) {
      changed = true;
    }
    if (seenRequestIds.has(request.requestId)) continue;
    seenRequestIds.add(request.requestId);

    if (visualTokens.value.length >= currentTokenCap()) {
      skippedVisualizations.value += 1;
      continue;
    }

    visualTokens.value.push(createToken(request));
    changed = true;
  }

  if (changed || visualTokens.value.length) {
    startAnimationLoop();
  }
}

function resetVisualPlayback(seedCurrentRequests: boolean) {
  visualTokens.value = [];
  cacheStorePulses.value = [];
  skippedVisualizations.value = 0;
  seenRequestIds.clear();
  seenCacheStorePulseRequestIds.clear();
  if (seedCurrentRequests) {
    seedCurrentRequestsAsSeen();
  }
  stopAnimationLoop();
  requestPathCache.clear();
  tokenMotionPlanCache.clear();
  emit("active-change", 0);
  emit("skipped-change", 0);
}

function pruneSeenRequests(requestById: Map<string, TraceRequest>) {
  const animatedRequestIds = new Set(visualTokens.value.map((token) => token.requestId));
  for (const requestId of seenRequestIds) {
    if (requestById.has(requestId) || animatedRequestIds.has(requestId)) continue;
    seenRequestIds.delete(requestId);
  }
  for (const requestId of seenCacheStorePulseRequestIds) {
    if (requestById.has(requestId) || animatedRequestIds.has(requestId)) continue;
    seenCacheStorePulseRequestIds.delete(requestId);
  }
}

function createToken(request: TraceRequest): VisualToken {
  const cached = cachedRequestPath(request);
  const motionPlan = motionPlanForCachedPath(request.requestId, cached);
  const now = nowMs();
  return createVisualToken({
    request,
    cached,
    motionPlan,
    activeTokenCount: visualTokens.value.length,
    now,
  });
}

function updateToken(token: VisualToken, request: TraceRequest) {
  const now = nowMs();
  const cached = cachedRequestPath(request);
  const motionPlan = motionPlanForCachedPath(request.requestId, cached);
  updateVisualToken({
    token,
    request,
    cached,
    motionPlan,
    activeTokenCount: visualTokens.value.length,
    now,
  });
}

function maybeEnqueueCacheStorePulse(request: TraceRequest): boolean {
  if (!shouldEnqueueCacheStorePulse(request, configIndex.value, seenCacheStorePulseRequestIds)) return false;
  cacheStorePulses.value.push({ requestId: request.requestId, startedAt: nowMs() });
  return true;
}

function pruneCacheStorePulses(now: number) {
  const active = cacheStorePulses.value.filter((pulse) => cacheStorePulseActive(pulse.startedAt, now, CACHE_STORE_PULSE_MS));
  if (active.length !== cacheStorePulses.value.length) {
    cacheStorePulses.value = active;
  }
}

function startAnimationLoop() {
  if (rafId !== null) return;
  rafId = window.requestAnimationFrame(tick);
}

function stopAnimationLoop() {
  if (rafId === null) return;
  window.cancelAnimationFrame(rafId);
  rafId = null;
}

function tick(now: number) {
  rafNow.value = now;
  updateFrameStress(now);
  let changed = false;

  for (const token of visualTokens.value) {
    advanceVisualToken(token, now);
  }
  pruneCacheStorePulses(now);

  const activeTokens = activeVisualTokens(visualTokens.value, now);
  if (activeTokens.length !== visualTokens.value.length) {
    visualTokens.value = activeTokens;
    changed = true;
  }
  if (visualTokens.value.length > currentTokenCap()) {
    const removed = visualTokens.value.length - currentTokenCap();
    visualTokens.value = visualTokens.value.slice(0, currentTokenCap());
    skippedVisualizations.value += removed;
    changed = true;
  }

  if (visualTokens.value.length || cacheStorePulses.value.length) {
    rafId = window.requestAnimationFrame(tick);
  } else {
    rafId = null;
  }

  if (changed) {
    emit("active-change", visualTokens.value.length);
  }
}

function tokenPoint(token: VisualToken): Point | null {
  return visualTokenPoint(token, motionNodeBoxes.value);
}

function cachedRequestPath(request: TraceRequest) {
  return requestPathCache.get(request, configIndex.value, detail.value);
}

function motionPlanForCachedPath(requestId: string, cached: TrafficRequestPathCacheEntry): MotionPlan {
  const signature = `${cached.signature}|${cached.targetIndex.toString()}|${motionLayoutSignature.value}`;
  const cacheKey = `${requestId}\u0000${signature}`;
  const cachedPlan = tokenMotionPlanCache.get(cacheKey);
  if (cachedPlan) return cachedPlan;

  const motionPlan = buildMotionPlan({
    path: cached.path,
    targetNodeIndex: cached.targetIndex,
    nodes: motionNodeBoxes.value,
    edgeRoutes: motionEdgeRoutePoints.value,
    signature,
  });
  tokenMotionPlanCache.set(cacheKey, motionPlan);
  return motionPlan;
}

function pruneTokenMotionPlanCache(requestIds: Set<string>) {
  for (const key of tokenMotionPlanCache.keys()) {
    const separatorIndex = key.indexOf("\u0000");
    const requestId = separatorIndex >= 0 ? key.slice(0, separatorIndex) : key;
    if (!requestIds.has(requestId)) {
      tokenMotionPlanCache.delete(key);
    }
  }
}

function nowMs(): number {
  return typeof performance === "undefined" ? Date.now() : performance.now();
}

function currentTokenCap(): number {
  return renderedTokenCap(isAnimationStressed.value);
}

function updateFrameStress(now: number) {
  frameStressState = nextFrameStressState(frameStressState, now);
  isAnimationStressed.value = frameStressState.stressed;
}

function seedCurrentRequestsAsSeen() {
  for (const request of props.requests) {
    seenRequestIds.add(request.requestId);
  }
}

function handleVisibilityChange() {
  if (document.hidden) {
    visualTokens.value = [];
    cacheStorePulses.value = [];
    seedCurrentRequestsAsSeen();
    stopAnimationLoop();
    emit("active-change", 0);
    return;
  }
  frameStressState = resetFrameStressState(isAnimationStressed.value);
  seedCurrentRequestsAsSeen();
  if (props.tracingEnabled) {
    syncTokens();
  }
}

function fitDiagram(duration = 240) {
  const shell = flowShellRef.value;
  const nodes = layout.value.nodes;
  if (!shell || !nodes.length || !shell.clientWidth || !shell.clientHeight) {
    isDiagramClipped.value = false;
    void fitView({ padding: 0.18, duration, maxZoom: 1.1 });
    return;
  }
  const left = Math.min(...nodes.map((node) => node.x));
  const right = Math.max(...nodes.map((node) => node.x)) + NODE_WIDTH;
  const top = Math.min(...nodes.map((node) => node.y)) - COLUMN_LABEL_GAP - COLUMN_LABEL_HEIGHT;
  const bottom = Math.max(...nodes.map((node) => node.y)) + NODE_HEIGHT;
  const width = shell.clientWidth - FIT_PADDING_PX * 2;
  const height = shell.clientHeight - FIT_PADDING_PX * 2;
  const fitZoom = Math.min(width / (right - left), height / (bottom - top));
  if (fitZoom >= MIN_READABLE_ZOOM) {
    isDiagramClipped.value = false;
    void fitView({ padding: 0.18, duration, maxZoom: 1.1 });
    return;
  }
  // Keep the entry visible when the graph needs panning at a readable scale.
  const zoom = MIN_READABLE_ZOOM;
  isDiagramClipped.value = true;
  void setViewport({
    x: FIT_PADDING_PX - left * zoom,
    y: FIT_PADDING_PX + Math.max(0, (height - (bottom - top) * zoom) / 2) - top * zoom,
    zoom,
  }, { duration });
}

function scheduleDiagramFit() {
  if (!flowNodes.value.length) return;
  if (resizeFitTimer !== null) {
    window.clearTimeout(resizeFitTimer);
  }
  resizeFitTimer = window.setTimeout(() => {
    resizeFitTimer = null;
    void nextTick(() => fitDiagram(160));
  }, 80);
}

function handleNodeClick(event: NodeMouseEvent) {
  if (event.node.type !== "traffic") return;
  const data = event.node.data as TrafficNodeData | undefined;
  const nodeLabel = diagnosticInspectionText(data?.label || event.node.id);
  if (event.event.target instanceof Element && event.event.target.closest("[data-show-node-traces]")) {
    emit("filter-node", { nodeKey: event.node.id, nodeLabel, mode: "through" });
    return;
  }
  const targets = data?.editTargets ?? [];
  if (!targets.length) return;
  emit("edit-node", {
    nodeKey: event.node.id,
    nodeLabel,
    targets,
  });
}

function revealFocusedNode(event: FocusEvent) {
  if (!flowShellRef.value || !(event.target instanceof HTMLElement)) return;
  const node = event.target.closest(".vue-flow__node");
  if (!node) return;
  const canvas = flowShellRef.value.getBoundingClientRect();
  const bounds = node.getBoundingClientRect();
  if (bounds.left >= canvas.left && bounds.right <= canvas.right && bounds.top >= canvas.top && bounds.bottom <= canvas.bottom) return;
  void setViewport({
    ...viewport.value,
    x: viewport.value.x + (canvas.left + canvas.right - bounds.left - bounds.right) / 2,
    y: viewport.value.y + (canvas.top + canvas.bottom - bounds.top - bounds.bottom) / 2,
  });
}

function filterByStop(stop: (typeof stopViews.value)[number]) {
  emit("filter-node", { nodeKey: stop.nodeKey, nodeLabel: stop.exactLabel, mode: "stopped" });
}

function openLatestAtStop(stop: (typeof stopViews.value)[number]) {
  const request = graphRequests.value.find((item) => item.requestId === stop.latestRequestId);
  if (request) emit("select", request);
}

function isTokenNearCache(token: VisualToken, point: Point): boolean {
  if (!token.cacheTone || !token.path.includes(CACHE_KEY)) return false;
  const cacheNode = layout.value.nodeByKey.get(CACHE_KEY);
  if (!cacheNode) return false;
  const bounds = nodeBounds(cacheNode);
  return pointInsideBounds(point, {
    left: bounds.left - CACHE_PROXIMITY_PX,
    right: bounds.right + CACHE_PROXIMITY_PX,
    top: bounds.top - CACHE_PROXIMITY_PX,
    bottom: bounds.bottom + CACHE_PROXIMITY_PX,
  });
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

</script>

<template>
  <section class="traffic-flow-region" aria-labelledby="traffic-flow-title">
    <header class="flow-header">
      <div class="flow-header__title">
        <h2 id="traffic-flow-title">Request flow</h2>
        <span v-if="!hasTrafficWindow" class="flow-header__caption">Configured paths</span>
      </div>
      <div class="flow-header__tools">
        <ul v-if="hasTrafficWindow" class="flow-legend" aria-label="Request dot colors">
          <li v-for="item in legendItems" :key="item.key">
            <span class="flow-legend__dot" :class="`traffic-token-${item.key}`" aria-hidden="true" />
            {{ item.label }}
          </li>
        </ul>
        <div v-if="visualTokens.length || skippedVisualizations || isDiagramClipped" class="flow-status" aria-live="off">
          <span v-if="visualTokens.length">{{ visualTokens.length }} moving</span>
          <span v-if="skippedVisualizations" class="flow-overflow">+{{ skippedVisualizations }} not drawn</span>
          <span v-if="isDiagramClipped">Drag to pan</span>
        </div>
        <SegmentedControl v-model="detail" label="Diagram detail" :options="detailOptions" />
        <NButton size="small" secondary attr-type="button" aria-label="Fit traffic flow to view" @click="fitDiagram()">Fit</NButton>
      </div>
    </header>

    <div
      ref="flowShellRef"
      class="traffic-flow-shell"
      :class="{ 'traffic-flow-stressed': isAnimationStressed }"
      :style="{ '--flow-content-height': diagramHeight }"
      @focusin="revealFocusedNode"
    >
      <VueFlow
        :id="FLOW_ID"
        class="traffic-vue-flow"
        :nodes="flowNodes"
        :edges="flowEdges"
        :node-types="nodeTypes"
        :edge-types="edgeTypes"
        :nodes-draggable="false"
        :nodes-connectable="false"
        :elements-selectable="false"
        :pan-on-drag="true"
        :zoom-on-scroll="true"
        :zoom-on-pinch="true"
        :zoom-on-double-click="false"
        :min-zoom="0.16"
        :max-zoom="1.4"
        :fit-view-on-init="true"
        :delete-key-code="null"
        :selection-key-code="null"
        :multi-selection-key-code="null"
        aria-label="Traffic flow diagram"
        @node-click="handleNodeClick"
      />

      <div class="traffic-token-layer">
        <NButton
          v-for="view in tokenViews"
          :key="view.token.requestId"
          attr-type="button"
          class="traffic-token"
          :class="[view.colorClass, view.nearCache ? 'traffic-token-cache-near' : '']"
          :style="{
            transform: `translate3d(${view.x}px, ${view.y}px, 0) translate(-50%, -50%)`,
            opacity: view.opacity,
          }"
          :aria-label="`Open trace details for ${view.label}`"
          @click="emit('select', view.token.request)"
        >
          <span class="traffic-token-halo" />
          <span class="traffic-token-dot" />
        </NButton>
        <span
          v-for="pulse in cacheStorePulseViews"
          :key="pulse.id"
          class="traffic-cache-store-pulse"
          :style="{
            transform: `translate3d(${pulse.x}px, ${pulse.y}px, 0) translate(-50%, -50%)`,
            opacity: pulse.opacity,
          }"
        />
      </div>
    </div>

    <aside v-if="stopViews.length" class="flow-problems" aria-labelledby="traffic-flow-stops-title">
      <details>
        <summary id="traffic-flow-stops-title">Where problems stopped · {{ numberFormat.format(summary?.problems ?? 0) }}</summary>
        <ol class="flow-stops">
          <li v-for="stop in stopViews" :key="stop.nodeKey">
            <button
              type="button"
              class="flow-stop"
              :class="{ 'flow-stop--active': nodeFilter?.mode === 'stopped' && nodeFilter.nodeKey === stop.nodeKey }"
              :aria-label="`Show ${stop.problems} problem ${stop.problems === 1 ? 'trace' : 'traces'} that stopped at ${stop.accessibleName}`"
              @click="filterByStop(stop)"
            >
              <span v-if="stop.kind" class="flow-stop__kind">{{ stop.kind }}</span>
              <bdi class="flow-stop__label" :class="{ 'flow-stop__label--named': stop.kind }" dir="ltr" :title="stop.exactLabel">{{ stop.label }}</bdi>
              <span class="flow-stop__count">{{ numberFormat.format(stop.problems) }}</span>
            </button>
            <button
              type="button"
              class="flow-stop__latest"
              :aria-label="`Open latest problem trace at ${stop.accessibleName}`"
              @click="openLatestAtStop(stop)"
            >
              Open latest
            </button>
          </li>
        </ol>
      </details>
    </aside>
  </section>
</template>

<style scoped>
.traffic-flow-region {
  display: grid;
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--app-border-subtle);
  border-radius: 8px;
  background: var(--app-panel);
}

.flow-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.375rem 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  padding: 0.5rem 1rem;
}

.flow-header__title {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.25rem 0.625rem;
  min-width: 0;
}

.flow-header h2 {
  margin: 0;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
}

.flow-header__caption {
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.flow-header__tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem 1rem;
}

.flow-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem 0.875rem;
  margin: 0;
  padding: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  list-style: none;
}

.flow-legend li {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
}

.flow-legend__dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
  background: currentColor;
}

.flow-status {
  display: flex;
  gap: 0.5rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
}

.flow-overflow {
  color: var(--app-warning);
}

.traffic-flow-shell {
  position: relative;
  height: clamp(12rem, var(--flow-content-height), max(14rem, min(58vh, 30rem)));
  min-width: 0;
  contain: layout paint style;
  overflow: hidden;
  background: var(--app-panel-muted);
}

.traffic-vue-flow {
  width: 100%;
  height: 100%;
  background: transparent;
  color: var(--app-text);
}

.flow-problems {
  border-top: 1px solid var(--app-border-subtle);
  padding-inline: 1.25rem;
}

.flow-problems summary {
  padding-block: 0.6875rem;
  color: var(--app-text);
  cursor: pointer;
  font-size: 0.8125rem;
  font-weight: 600;
}

.flow-stops {
  display: grid;
  margin: 0;
  padding: 0;
  list-style: none;
}

.flow-stops li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 0.5rem;
  border-top: 1px solid var(--app-border-subtle);
}

.flow-stops li:last-child {
  border-bottom: 1px solid var(--app-border-subtle);
}

.flow-stop {
  display: grid;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 0 0.75rem;
  border: 0;
  border-radius: 4px;
  background: transparent;
  padding: 0.5rem 0.25rem;
  color: var(--app-text);
  cursor: pointer;
  text-align: left;
  transition: background-color 150ms ease-out;
}

.flow-stop:hover {
  background: var(--app-hover);
}

.flow-stop--active {
  box-shadow: inset 2px 0 0 var(--app-accent);
  background: var(--app-accent-soft);
}

.flow-stop__kind {
  grid-column: 1;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.flow-stop__label {
  grid-column: 1;
  min-width: 0;
  overflow: hidden;
  font-size: 0.875rem;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
  direction: ltr;
  unicode-bidi: isolate;
}

.flow-stop__label--named {
  font-family: var(--font-mono);
  font-size: 0.8125rem;
  font-weight: 400;
}

.flow-stop__count {
  grid-column: 2;
  grid-row: 1 / span 2;
  align-self: center;
  color: var(--app-error);
  font-size: 1rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}

.flow-stop__latest {
  border: 0;
  border-radius: 4px;
  background: transparent;
  padding: 0.375rem 0.25rem;
  color: var(--app-accent);
  cursor: pointer;
  font-size: 0.75rem;
  font-weight: 500;
  white-space: nowrap;
}

.flow-stop__latest:hover {
  text-decoration: underline;
}

.flow-stop:focus-visible,
.flow-stop__latest:focus-visible,
.flow-problems summary:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: 2px;
}

.traffic-token-layer {
  position: absolute;
  inset: 0;
  z-index: 6;
  contain: strict;
  pointer-events: none;
}

.traffic-token {
  position: absolute;
  top: 0;
  left: 0;
  width: 44px;
  height: 44px;
  border: 0;
  background: transparent;
  padding: 0;
  pointer-events: auto;
  transition: opacity 160ms ease-out;
  will-change: transform, opacity;
}

.traffic-token-dot,
.traffic-token-halo {
  position: absolute;
  inset: 50% auto auto 50%;
  border-radius: 999px;
  transform: translate(-50%, -50%);
  background: currentColor;
}

.traffic-token-dot {
  width: 11px;
  height: 11px;
  box-shadow: 0 0 0 2px var(--app-panel);
}

.traffic-token-halo {
  width: 24px;
  height: 24px;
  opacity: 0.16;
}

.traffic-token:hover .traffic-token-halo,
.traffic-token:focus-visible .traffic-token-halo {
  opacity: 0.32;
}

.traffic-token:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: -8px;
  border-radius: 999px;
}

.traffic-token-in-flight {
  color: var(--app-accent);
}

.traffic-token-success,
.traffic-token-cache-hit,
.traffic-token-cache-stored {
  color: var(--app-success);
}

.traffic-token-cache-miss {
  color: var(--app-accent);
}

.traffic-token-cache-bypass {
  color: var(--app-text-muted);
}

.traffic-token-client-error {
  color: var(--app-warning);
}

.traffic-token-server-error,
.traffic-token-failed {
  color: var(--app-error);
}

.traffic-token-cache-near .traffic-token-dot {
  width: 13px;
  height: 13px;
}

.traffic-token-cache-near .traffic-token-halo {
  width: 32px;
  height: 32px;
  opacity: 0.26;
}

.traffic-cache-store-pulse {
  position: absolute;
  top: 0;
  left: 0;
  width: 74px;
  height: 74px;
  border: 1px solid var(--app-success);
  border-radius: 999px;
  pointer-events: none;
  animation: cache-store-pulse 900ms ease-out both;
  will-change: transform, opacity;
}

.traffic-flow-stressed .traffic-token-halo {
  opacity: 0.08;
}

.traffic-flow-stressed .traffic-cache-store-pulse {
  display: none;
}

:deep(.vue-flow__pane) {
  cursor: grab;
}

:deep(.vue-flow__pane.dragging) {
  cursor: grabbing;
}

:deep(.vue-flow__node-traffic),
:deep(.vue-flow__node-trafficColumn) {
  border: 0;
  background: transparent;
  box-shadow: none;
}

:deep(.vue-flow__node-trafficColumn) {
  pointer-events: none;
}

:deep(.vue-flow__edge-path) {
  transition: stroke 160ms ease-out, stroke-width 160ms ease-out;
}

:deep(.vue-flow__attribution) {
  display: none;
}

@keyframes cache-store-pulse {
  0% {
    width: 30px;
    height: 30px;
    opacity: 1;
  }
  100% {
    width: 78px;
    height: 78px;
    opacity: 0;
  }
}

@media (max-width: 640px) {
  .flow-problems {
    padding-inline: 1rem;
  }
}

@media (pointer: coarse) {
  .flow-header :deep(.n-button),
  .flow-problems summary,
  .flow-stop,
  .flow-stop__latest {
    min-height: 44px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .traffic-token,
  .flow-stop,
  :deep(.vue-flow__edge-path) {
    transition: none;
  }

  .traffic-cache-store-pulse {
    display: none;
  }
}
</style>
