import {
  PublicListenerProtocol,
  PublicSiteListenerBehavior,
  PublicSiteReadinessSeverity,
  type PublicListener,
  type PublicRoute,
  type PublicSite,
  type PublicSiteHost,
  type PublicSiteReadinessItem,
} from "@/gen/proto/p2pstream/v1/management_pb";
import {
  asciiHostnamePattern,
  displayHostnamePattern,
  displayMigratedSiteName,
} from "@/lib/idnHostnames";
import { publicSiteListenerIDs } from "@/lib/publicSites";

/**
 * Directory model for the Sites list. Readiness verdicts only consider
 * blockers and warnings: the server always reports informational and
 * "not checked" items (DNS, backend reachability) that an operator cannot act
 * on from the list, so they never change the verdict.
 */
export type SiteVerdict = "blocked" | "warning" | "ready";

export const siteDirectoryFilters = [
  "all",
  "attention",
  "draft",
  "published",
] as const;
export type SiteDirectoryFilter = (typeof siteDirectoryFilters)[number];

export type SiteNextStep = {
  kind: "resolve" | "review" | "publish" | "none";
  label: string;
};

export type SiteListenerSummary = {
  key: string;
  name: string;
  detail: string;
  redirect: boolean;
  missing: boolean;
};

export function normalizeSiteDirectoryFilter(
  value: unknown,
): SiteDirectoryFilter {
  const candidate = Array.isArray(value) ? value[0] : value;
  return siteDirectoryFilters.includes(candidate as SiteDirectoryFilter)
    ? (candidate as SiteDirectoryFilter)
    : "all";
}

export function siteActionableIssues(
  site: PublicSite,
): PublicSiteReadinessItem[] {
  return site.readiness
    .filter(
      (item) =>
        item.severity === PublicSiteReadinessSeverity.BLOCKER ||
        item.severity === PublicSiteReadinessSeverity.WARNING,
    )
    .sort((left, right) => left.severity - right.severity);
}

export function siteUncheckedCount(site: PublicSite): number {
  return site.readiness.filter(
    (item) => item.severity === PublicSiteReadinessSeverity.UNKNOWN,
  ).length;
}

export function siteVerdict(site: PublicSite): SiteVerdict {
  const issues = siteActionableIssues(site);
  if (issues.some((item) => item.severity === PublicSiteReadinessSeverity.BLOCKER))
    return "blocked";
  return issues.length ? "warning" : "ready";
}

export function siteVerdictLabel(site: PublicSite): string {
  const issues = siteActionableIssues(site);
  const blockers = issues.filter(
    (item) => item.severity === PublicSiteReadinessSeverity.BLOCKER,
  ).length;
  if (blockers)
    return `${blockers.toString()} ${blockers === 1 ? "blocker" : "blockers"}`;
  if (issues.length)
    return `${issues.length.toString()} ${issues.length === 1 ? "warning" : "warnings"}`;
  return site.published ? "Configuration ready" : "Ready to publish";
}

export function siteNeedsAttention(site: PublicSite, impaired = false): boolean {
  return siteVerdict(site) !== "ready" || (site.published && (!site.enabled || impaired));
}

export function siteNextStep(site: PublicSite): SiteNextStep {
  const verdict = siteVerdict(site);
  if (verdict === "blocked") return { kind: "resolve", label: "Resolve" };
  if (!site.published) return { kind: "publish", label: "Review and publish" };
  if (verdict === "warning" || !site.enabled)
    return { kind: "review", label: "Review" };
  return { kind: "none", label: "" };
}

/** Lower ranks are shown first: blocked, warnings, disabled, drafts, live. */
export function siteAttentionRank(site: PublicSite): number {
  const verdict = siteVerdict(site);
  if (verdict === "blocked") return 0;
  if (verdict === "warning") return 1;
  if (site.published && !site.enabled) return 2;
  if (!site.published) return 3;
  return 4;
}

export function compareSitesForDirectory(
  left: PublicSite,
  right: PublicSite,
): number {
  const rank = siteAttentionRank(left) - siteAttentionRank(right);
  if (rank) return rank;
  if (left.defaultSite !== right.defaultSite) return left.defaultSite ? 1 : -1;
  const name = siteDisplayHost(left).localeCompare(siteDisplayHost(right));
  if (name) return name;
  return left.id < right.id ? -1 : left.id > right.id ? 1 : 0;
}

function hostKey(value: string): string {
  return asciiHostnamePattern(value.trim().toLocaleLowerCase()).replace(
    /\.$/u,
    "",
  );
}

/** The hostname operators recognize a Site by. */
export function siteCanonicalHost(site: PublicSite): string {
  if (site.defaultSite) return "";
  return (
    site.canonicalHostname ||
    site.hosts.find((host) => host.primary)?.hostnamePattern ||
    site.hosts[0]?.hostnamePattern ||
    ""
  );
}

export function siteDisplayHost(site: PublicSite): string {
  return displayHostnamePattern(siteCanonicalHost(site));
}

/** Hostnames the Site also claims, excluding the canonical hostname. */
export function siteAliases(site: PublicSite): PublicSiteHost[] {
  if (site.defaultSite) return [];
  const canonical = hostKey(siteCanonicalHost(site));
  return site.hosts.filter((host) => hostKey(host.hostnamePattern) !== canonical);
}

export function siteListenerSummaries(
  site: PublicSite,
  listeners: readonly PublicListener[],
): SiteListenerSummary[] {
  const bindings = site.listenerBindings.length
    ? site.listenerBindings
    : publicSiteListenerIDs(site).map((listenerId) => ({
        listenerId,
        behavior: PublicSiteListenerBehavior.SERVE,
      }));
  return bindings.map((binding) => {
    const listener = listeners.find((item) => item.id === binding.listenerId);
    const protocol =
      listener?.protocol === PublicListenerProtocol.HTTPS ? "HTTPS" : "HTTP";
    return {
      key: binding.listenerId.toString(),
      name: listener?.name ?? `Listener #${binding.listenerId.toString()}`,
      detail: listener ? `${protocol} :${listener.port.toString()}` : "Missing",
      redirect: binding.behavior === PublicSiteListenerBehavior.REDIRECT_HTTPS,
      missing: !listener,
    };
  });
}

export function siteRoutes(
  site: PublicSite,
  routes: readonly PublicRoute[],
): PublicRoute[] {
  return routes.filter((route) => route.siteId === site.id);
}

export function siteMatchesFilter(
  site: PublicSite,
  filter: SiteDirectoryFilter,
  impaired = false,
): boolean {
  switch (filter) {
    case "attention":
      return siteNeedsAttention(site, impaired);
    case "draft":
      return !site.published;
    case "published":
      return site.published;
    default:
      return true;
  }
}

/**
 * Search matches the Site name, ID, every hostname in both Unicode and ASCII
 * (punycode) form, the canonical hostname, and assigned listener names.
 */
export function siteMatchesQuery(
  site: PublicSite,
  query: string,
  listeners: readonly PublicListener[],
): boolean {
  const needle = query.trim().toLocaleLowerCase();
  if (!needle) return true;
  const hostnames = [site.canonicalHostname, ...site.hosts.map((host) => host.hostnamePattern)]
    .filter(Boolean)
    .flatMap((value) => [value, displayHostnamePattern(value)]);
  const haystack = [
    site.name,
    displayMigratedSiteName(site.name),
    `#${site.id.toString()}`,
    site.defaultSite ? "default any unmatched hostname" : "",
    ...hostnames,
    ...siteListenerSummaries(site, listeners).map((item) => item.name),
  ];
  return haystack.some((value) => value.toLocaleLowerCase().includes(needle));
}
