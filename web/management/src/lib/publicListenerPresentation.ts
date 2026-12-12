import {
  ProxyState,
  PublicListenerProtocol,
  type PublicListener,
  type PublicListenerStatus,
  type PublicRoute,
  type PublicSite,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  bindLabel,
  listenerStateLabel,
  protocolLabel,
  proxyStateLabel,
} from "@/lib/publicProxyLabels";
import { publicSiteListenerIDs } from "@/lib/publicSites";

/** Missing or transitioning listeners are not confirmed outages. */
export function listenerAvailability(
  ids: readonly bigint[],
  statuses: ReadonlyMap<bigint, PublicListenerStatus>,
) {
  let running = 0;
  let unknown = 0;
  for (const id of ids) {
    const status = statuses.get(id);
    if (status?.running) running++;
    else if (!status || (!status.disabled && !status.lastError &&
      status.state !== ProxyState.ERROR && status.state !== ProxyState.STOPPED)) unknown++;
  }
  const total = ids.length;
  const impaired = running + unknown < total;
  const counts = `${running} of ${total} ${total === 1 ? "listener" : "listeners"} running`;
  const label = unknown === total
    ? "Listener status unavailable"
    : unknown ? `${counts} · ${unknown} unknown` : counts;
  return { total, running, unknown, impaired, label };
}

/** Visual + semantic tone. Always paired with text in the UI. */
export type ListenerTone = "danger" | "warn" | "success" | "neutral";
export type ListenerStateFilter = "all" | "attention" | "running" | "disabled";
export type ListenerProtocolFilter = "all" | "http" | "https";
/** The single runtime/config control a row promotes as the next useful step. */
export type ListenerNextAction = "start" | "stop" | "enable";

export type ListenerSiteImpact = Readonly<{
  tone: ListenerTone;
  /** Short operator-facing consequence; empty when nothing needs saying. */
  note: string;
}>;

export type ListenerRowModel = Readonly<{
  listener: PublicListener;
  status: PublicListenerStatus | undefined;
  bind: string;
  host: string;
  port: string;
  protocol: string;
  isHttps: boolean;
  /** Configuration intent, independent of runtime. */
  configLabel: "Enabled" | "Disabled";
  /** What the server reports is actually happening. */
  runtimeLabel: string;
  runtimeTone: ListenerTone;
  /** Legacy combined label kept for search compatibility. */
  stateLabel: string;
  running: boolean;
  lastError: string;
  boundAddress: string;
  tone: ListenerTone;
  /** One sentence explaining a config/runtime mismatch, or empty. */
  guidance: string;
  nextAction: ListenerNextAction;
  attentionRank: number;
  bucket: Exclude<ListenerStateFilter, "all">;
  sites: readonly PublicSite[];
  liveSiteCount: number;
  routeCount: number;
  impact: ListenerSiteImpact;
}>;

export type ListenerFilterState = Readonly<{
  state: ListenerStateFilter;
  protocol: ListenerProtocolFilter;
  query: string;
}>;

export function buildListenerRows(input: {
  listeners: readonly PublicListener[];
  statuses: readonly PublicListenerStatus[];
  sites: readonly PublicSite[];
  routes: readonly PublicRoute[];
}): ListenerRowModel[] {
  return input.listeners
    .map((listener) => {
      const status = input.statuses.find(
        (item) => item.listenerId === listener.id,
      );
      const sites = input.sites.filter((site) =>
        publicSiteListenerIDs(site).includes(listener.id),
      );
      return buildListenerRow(listener, status, sites, input.routes);
    })
    .sort((left, right) => {
      const rank = left.attentionRank - right.attentionRank;
      if (rank) return rank;
      return left.listener.name.localeCompare(right.listener.name);
    });
}

function buildListenerRow(
  listener: PublicListener,
  status: PublicListenerStatus | undefined,
  sites: readonly PublicSite[],
  routes: readonly PublicRoute[],
): ListenerRowModel {
  const running = Boolean(status?.running);
  const lastError = status?.lastError ?? "";
  const enabled = listener.enabled;
  const runtimeState = status?.state ?? ProxyState.UNSPECIFIED;
  const hasErrorState = Boolean(lastError) || runtimeState === ProxyState.ERROR;
  const transitional =
    runtimeState === ProxyState.STARTING || runtimeState === ProxyState.STOPPING;

  let runtimeLabel: string;
  let runtimeTone: ListenerTone;
  if (hasErrorState && !running) {
    runtimeLabel = "Failed";
    runtimeTone = "danger";
  } else if (running) {
    runtimeLabel = transitional ? proxyStateLabel(runtimeState) : "Running";
    runtimeTone = transitional ? "warn" : "success";
  } else if (transitional) {
    runtimeLabel = proxyStateLabel(runtimeState);
    runtimeTone = "warn";
  } else {
    runtimeLabel = "Stopped";
    runtimeTone = enabled ? "warn" : "neutral";
  }

  const siteIDs = new Set(sites.map((site) => site.id.toString()));
  const routeCount = routes.filter(
    (route) => route.siteId > 0n && siteIDs.has(route.siteId.toString()),
  ).length;
  const liveSiteCount = sites.filter(
    (site) => site.published && site.enabled,
  ).length;

  let tone: ListenerTone;
  let guidance = "";
  let attentionRank: number;
  let bucket: ListenerRowModel["bucket"];
  if (lastError) {
    tone = "danger";
    attentionRank = 0;
    bucket = "attention";
    guidance = running
      ? "Running, but the server reported an error."
      : enabled
        ? "Failed to bind. Review the error and address, then start again."
        : "Last run failed. Fix the configuration before enabling.";
  } else if (enabled && !running) {
    tone = "warn";
    attentionRank = 1;
    bucket = "attention";
    guidance = transitional
      ? "Runtime is changing state."
      : "Enabled but not accepting connections.";
  } else if (!enabled && running) {
    tone = "warn";
    attentionRank = 1;
    bucket = "attention";
    guidance = "Disabled in configuration but still running.";
  } else if (enabled) {
    tone = "success";
    attentionRank = 2;
    bucket = "running";
  } else {
    tone = "neutral";
    attentionRank = 3;
    bucket = "disabled";
    guidance = "Enable this listener before starting it.";
  }

  const nextAction: ListenerNextAction = running
    ? "stop"
    : enabled
      ? "start"
      : "enable";

  let impact: ListenerSiteImpact = { tone: "neutral", note: "" };
  if (!sites.length) {
    impact = {
      tone: "neutral",
      note: running ? "Accepts connections; nothing routed" : "",
    };
  } else if (!running && liveSiteCount > 0) {
    impact = {
      tone: enabled ? "warn" : "neutral",
      note: `${pluralize(liveSiteCount, "published Site")} not served here`,
    };
  }

  return {
    listener,
    status,
    bind: bindLabel(listener),
    host: listener.bindAddress || "*",
    port: listener.port.toString(),
    protocol: protocolLabel(listener.protocol),
    isHttps: listener.protocol === PublicListenerProtocol.HTTPS,
    configLabel: enabled ? "Enabled" : "Disabled",
    runtimeLabel,
    runtimeTone,
    stateLabel: listenerStateLabel(listener, status),
    running,
    lastError,
    boundAddress: status?.boundAddress ?? "",
    tone,
    guidance,
    nextAction,
    attentionRank,
    bucket,
    sites,
    liveSiteCount,
    routeCount,
    impact,
  };
}

export function filterListenerRows(
  rows: readonly ListenerRowModel[],
  filters: ListenerFilterState,
): ListenerRowModel[] {
  const query = filters.query.trim().toLocaleLowerCase();
  return rows.filter((row) => {
    if (filters.state !== "all" && row.bucket !== filters.state) return false;
    if (filters.protocol === "https" && !row.isHttps) return false;
    if (filters.protocol === "http" && row.isHttps) return false;
    if (!query) return true;
    return [
      row.listener.name,
      row.bind,
      row.protocol,
      row.stateLabel,
      row.runtimeLabel,
      row.configLabel,
      row.boundAddress,
      ...row.sites.map((site) => site.name),
    ].some((value) => value.toLocaleLowerCase().includes(query));
  });
}

export function listenerStateCounts(
  rows: readonly ListenerRowModel[],
  protocol: ListenerProtocolFilter = "all",
): Record<ListenerStateFilter, number> {
  const counts: Record<ListenerStateFilter, number> = {
    all: 0,
    attention: 0,
    running: 0,
    disabled: 0,
  };
  for (const row of filterListenerRows(rows, {
    state: "all",
    protocol,
    query: "",
  })) {
    counts.all += 1;
    counts[row.bucket] += 1;
  }
  return counts;
}

export function listenerProtocolCounts(
  rows: readonly ListenerRowModel[],
): Record<ListenerProtocolFilter, number> {
  const https = rows.filter((row) => row.isHttps).length;
  return { all: rows.length, http: rows.length - https, https };
}

export function pluralize(count: number, noun: string): string {
  return `${count.toString()} ${noun}${count === 1 ? "" : "s"}`;
}
