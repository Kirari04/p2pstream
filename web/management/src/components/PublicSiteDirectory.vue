<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { NButton, NInput } from "naive-ui";
import {
  ChevronDown as ChevronIcon,
  CircleCheck as ReadyIcon,
  CornerDownRight as RedirectIcon,
  OctagonAlert as BlockedIcon,
  Pencil as PencilIcon,
  Plus as PlusIcon,
  Search as SearchIcon,
  Trash2 as TrashIcon,
  TriangleAlert as WarningIcon,
} from "@lucide/vue";
import EmptyState from "@/components/kit/EmptyState.vue";
import {
  diagnosticExcerpt,
  diagnosticInspectionText,
} from "@/lib/diagnosticText";
import {
  displayHostnamePattern,
  displayMigratedSiteName,
} from "@/lib/idnHostnames";
import { listenerAvailability } from "@/lib/publicListenerPresentation";
import { protocolLabel } from "@/lib/publicProxyLabels";
import {
  compareSitesForDirectory,
  normalizeSiteDirectoryFilter,
  siteActionableIssues,
  siteAliases,
  siteCanonicalHost,
  siteListenerSummaries,
  siteMatchesFilter,
  siteMatchesQuery,
  siteNextStep,
  siteRoutes,
  siteUncheckedCount,
  siteVerdict,
  siteVerdictLabel,
  type SiteDirectoryFilter,
} from "@/lib/publicSiteDirectory";
import {
  publicSiteListenerIDs,
  publicSiteLifecycleLabel,
  publicSiteTLSLabel,
} from "@/lib/publicSites";
import {
  PublicSiteHostBehavior,
  PublicSiteReadinessSeverity,
  PublicSiteTlsCoverage,
  type PublicListener,
  type PublicListenerStatus,
  type PublicRoute,
  type PublicSite,
  type PublicSiteReadinessItem,
} from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  sites: readonly PublicSite[];
  statusesById: ReadonlyMap<bigint, PublicListenerStatus>;
  routes: readonly PublicRoute[];
  listeners: readonly PublicListener[];
}>();

const emit = defineEmits<{
  (event: "create"): void;
  (event: "edit", site: PublicSite): void;
  (event: "delete", site: PublicSite): void;
}>();

const route = useRoute();
const router = useRouter();

// Filter and search live in Sites-specific query keys so a filtered view can
// be bookmarked or shared without colliding with other Proxy sections.
const activeFilter = computed(() =>
  normalizeSiteDirectoryFilter(route.query.siteFilter),
);
const searchText = ref(queryText(route.query.siteSearch));

function queryText(value: unknown): string {
  const candidate = Array.isArray(value) ? value[0] : value;
  return typeof candidate === "string" ? candidate.slice(0, 256) : "";
}

watch(
  () => route.query.siteSearch,
  (value) => {
    const next = queryText(value);
    if (next !== searchText.value) searchText.value = next;
  },
);

function replaceQuery(patch: Record<string, string | undefined>) {
  const query = { ...route.query };
  for (const [key, value] of Object.entries(patch)) {
    if (value) query[key] = value;
    else delete query[key];
  }
  void router.replace({ query });
}

function setFilter(filter: SiteDirectoryFilter) {
  replaceQuery({ siteFilter: filter === "all" ? undefined : filter });
}

function setSearch(value: string) {
  searchText.value = value;
  replaceQuery({ siteSearch: value.trim() ? value : undefined });
}

function clearFilters() {
  searchText.value = "";
  replaceQuery({ siteFilter: undefined, siteSearch: undefined });
}

const rows = computed(() => props.sites.map((site) => ({
  site,
  availability: listenerAvailability(publicSiteListenerIDs(site), props.statusesById),
})));

const filterOptions = computed(() =>
  (
    [
      ["all", "All"],
      ["attention", "Needs attention"],
      ["draft", "Drafts"],
      ["published", "Published"],
    ] as const
  ).map(([key, label]) => ({
    key,
    label,
    count: rows.value.filter(({ site, availability }) => siteMatchesFilter(site, key, availability.impaired)).length,
  })),
);

const displayedSites = computed(() =>
  rows.value
    .filter(
      ({ site, availability }) =>
        siteMatchesFilter(site, activeFilter.value, availability.impaired) &&
        siteMatchesQuery(site, searchText.value, props.listeners),
    )
    .sort((a, b) => compareSitesForDirectory(a.site, b.site)),
);

const expandedSites = ref(new Set<string>());

function isExpanded(site: PublicSite): boolean {
  return expandedSites.value.has(site.id.toString());
}

function toggleExpanded(site: PublicSite) {
  const next = new Set(expandedSites.value);
  const key = site.id.toString();
  if (next.has(key)) next.delete(key);
  else next.add(key);
  expandedSites.value = next;
}

function siteLabel(site: PublicSite): string {
  return diagnosticExcerpt(site.name, 48).text;
}

function routeCountLabel(site: PublicSite): string {
  const count = siteRoutes(site, props.routes).length;
  return `${count.toString()} ${count === 1 ? "route" : "routes"}`;
}

function leadIssue(site: PublicSite): PublicSiteReadinessItem | undefined {
  return siteActionableIssues(site)[0];
}

function isTlsAction(item: PublicSiteReadinessItem | undefined): boolean {
  const action = item?.action.toLocaleLowerCase() ?? "";
  return action.includes("certificate") || action.includes("tls");
}

function nextStepLabel(site: PublicSite): string {
  const step = siteNextStep(site);
  if (step.kind !== "none" && isTlsAction(leadIssue(site)))
    return "Configure TLS";
  return step.label;
}

function issueContext(item: PublicSiteReadinessItem): string {
  const listener = props.listeners.find((entry) => entry.id === item.listenerId);
  const issueRoute = props.routes.find((entry) => entry.id === item.routeId);
  return [
    listener
      ? `${listener.name} · ${protocolLabel(listener.protocol)} :${listener.port.toString()}`
      : item.listenerId > 0n
        ? `Listener #${item.listenerId.toString()}`
        : "",
    issueRoute
      ? `Route ${issueRoute.pathPrefix || "/"}`
      : item.routeId > 0n
        ? `Route #${item.routeId.toString()}`
        : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

function hostTlsLabel(coverage: PublicSiteTlsCoverage): string {
  return coverage === PublicSiteTlsCoverage.UNSPECIFIED
    ? ""
    : publicSiteTLSLabel(coverage);
}
</script>

<template>
  <section class="surface-card hide-overflow site-directory" aria-labelledby="sites-heading">
    <div class="workbench-section-header site-directory__head divider-bottom frame-subtle">
      <h2 id="sites-heading" class="copy-base weight-semibold">Sites</h2>
      <NButton type="primary" size="small" @click="emit('create')">
        <template #icon><PlusIcon class="icon-sm" /></template>
        Add site
      </NButton>
    </div>
    <template v-if="sites.length">
      <div class="site-directory__controls divider-bottom">
        <div
          class="site-filter"
          role="group"
          aria-label="Show Sites by state"
        >
          <button
            v-for="option in filterOptions"
            :key="option.key"
            type="button"
            class="site-filter__option"
            :class="{
              'is-active': option.key === activeFilter,
              'site-filter__option--attention':
                option.key === 'attention' && option.count > 0,
            }"
            :aria-pressed="option.key === activeFilter"
            @click="setFilter(option.key)"
          >
            <span>{{ option.label }}</span>
            <span class="site-filter__count">{{ option.count }}</span>
          </button>
        </div>
        <NInput
          :value="searchText"
          class="site-directory__search"
          size="small"
          clearable
          :maxlength="256"
          :input-props="{ 'aria-label': 'Search Sites' }"
          placeholder="Hostname, alias, Site name, or listener"
          @update:value="setSearch"
        >
          <template #prefix><SearchIcon class="icon-sm" /></template>
        </NInput>
        <span class="site-directory__count" aria-live="polite">
          {{ displayedSites.length }} of {{ sites.length }}
        </span>
      </div>

      <ul
        v-if="displayedSites.length"
        class="site-ledger"
        aria-label="Configured Sites"
      >
        <li
          v-for="{ site, availability } in displayedSites"
          :key="site.id.toString()"
          class="site-row"
          :class="[
            `site-row--${siteVerdict(site)}`,
            {
              'site-row--draft': !site.published,
              'site-row--impaired': site.published && availability.impaired,
              'site-row--disabled': site.published && !site.enabled,
            },
          ]"
          :data-testid="`site-row-${site.id.toString()}`"
        >
          <div class="site-row__grid">
            <div class="site-row__identity">
              <p class="site-table__primary-host site-row__host-line">
                <span v-if="site.defaultSite" class="site-row__kind"
                  >Default</span
                >
                <bdi
                  :id="`site-row-title-${site.id.toString()}`"
                  class="site-row__host"
                  :class="{
                    'site-row__host--any': site.defaultSite,
                    'site-row__host--missing':
                      !site.defaultSite && !siteCanonicalHost(site),
                  }"
                  dir="ltr"
                  :title="siteCanonicalHost(site) || undefined"
                  >{{
                    site.defaultSite
                      ? "Any unmatched hostname"
                      : displayHostnamePattern(siteCanonicalHost(site)) ||
                        "No hostname yet"
                  }}</bdi
                >
              </p>
              <p class="site-row__meta">
                <bdi
                  class="site-row__name"
                  dir="auto"
                  :title="diagnosticInspectionText(site.name)"
                  >{{
                    diagnosticExcerpt(displayMigratedSiteName(site.name), 48)
                      .text
                  }}</bdi
                >
                <span class="site-row__id">#{{ site.id.toString() }}</span>
                <span class="site-row__lifecycle">
                  <span class="site-row__lifecycle-mark" aria-hidden="true" />
                  {{ publicSiteLifecycleLabel(site) }}
                </span>
              </p>
              <p v-if="siteAliases(site).length" class="site-row__aliases">
                <span class="visually-hidden">Also answers</span>
                <span
                  v-for="host in siteAliases(site).slice(0, 2)"
                  :key="host.id.toString()"
                  class="site-table__alias"
                  :title="host.hostnamePattern"
                >
                  <RedirectIcon
                    v-if="host.behavior === PublicSiteHostBehavior.REDIRECT"
                    class="site-table__alias-icon"
                    aria-hidden="true"
                  />
                  <bdi dir="ltr">{{
                    displayHostnamePattern(host.hostnamePattern)
                  }}</bdi>
                  <span
                    v-if="host.behavior === PublicSiteHostBehavior.REDIRECT"
                    class="visually-hidden"
                    >(redirects)</span
                  >
                </span>
                <span
                  v-if="siteAliases(site).length > 2"
                  class="site-row__more"
                  >+{{ siteAliases(site).length - 2 }}</span
                >
              </p>
            </div>

            <div class="site-row__delivery">
              <span class="site-row__label">Listeners</span>
              <ul
                v-if="siteListenerSummaries(site, listeners).length"
                class="site-row__listeners"
              >
                <li
                  v-for="listener in siteListenerSummaries(site, listeners).slice(
                    0,
                    3,
                  )"
                  :key="listener.key"
                  :class="{ 'is-missing': listener.missing }"
                >
                  <bdi
                    class="site-row__listener-name"
                    dir="auto"
                    :title="diagnosticInspectionText(listener.name)"
                    >{{ diagnosticExcerpt(listener.name, 32).text }}</bdi
                  >
                  <span class="site-row__listener-detail">{{
                    listener.detail
                  }}</span>
                  <span v-if="listener.redirect" class="site-row__redirect"
                    >→ HTTPS</span
                  >
                </li>
                <li
                  v-if="siteListenerSummaries(site, listeners).length > 3"
                  class="site-row__more"
                >
                  +{{ siteListenerSummaries(site, listeners).length - 3 }} more
                </li>
              </ul>
              <p v-else class="site-row__unassigned">Not assigned</p>
              <span class="site-row__routes">{{ routeCountLabel(site) }}</span>
            </div>

            <div class="site-row__readiness">
              <router-link
                v-if="site.published && availability.total"
                class="site-row__availability"
                to="/proxy/listeners"
              >{{ availability.label }}<span class="visually-hidden"> — View Public Listeners</span></router-link>
              <p class="site-verdict" :class="`site-verdict--${siteVerdict(site)}`">
                <BlockedIcon
                  v-if="siteVerdict(site) === 'blocked'"
                  class="icon-sm"
                  aria-hidden="true"
                />
                <WarningIcon
                  v-else-if="siteVerdict(site) === 'warning'"
                  class="icon-sm"
                  aria-hidden="true"
                />
                <ReadyIcon v-else class="icon-sm" aria-hidden="true" />
                <span>{{ siteVerdictLabel(site) }}</span>
              </p>
              <p
                v-if="leadIssue(site)"
                class="site-row__issue"
                :title="diagnosticInspectionText(leadIssue(site)?.message ?? '')"
              >
                {{ diagnosticExcerpt(leadIssue(site)?.message ?? "", 96).text }}
              </p>
            </div>

            <div v-if="nextStepLabel(site)" class="site-row__next">
              <NButton
                size="small"
                :secondary="siteVerdict(site) !== 'blocked'"
                :type="siteVerdict(site) === 'blocked' ? 'error' : 'default'"
                :ghost="siteVerdict(site) === 'blocked'"
                :aria-label="`${nextStepLabel(site)}: ${siteLabel(site)}`"
                @click="emit('edit', site)"
                >{{ nextStepLabel(site) }}</NButton
              >
            </div>

            <div class="site-row__actions">
              <NButton
                quaternary
                size="small"
                class="site-row__icon-button"
                :aria-label="`Edit site ${siteLabel(site)}`"
                title="Edit site"
                @click="emit('edit', site)"
              >
                <template #icon><PencilIcon class="icon-sm" /></template>
              </NButton>
              <NButton
                quaternary
                size="small"
                class="site-row__icon-button site-row__delete"
                :aria-label="`Delete site ${siteLabel(site)}`"
                :title="
                  siteRoutes(site, routes).length
                    ? 'Review Site routes before deletion'
                    : 'Delete site'
                "
                @click="emit('delete', site)"
              >
                <template #icon><TrashIcon class="icon-sm" /></template>
              </NButton>
              <NButton
                quaternary
                size="small"
                class="site-row__icon-button site-row__toggle"
                :class="{ 'is-open': isExpanded(site) }"
                :aria-expanded="isExpanded(site)"
                :aria-controls="`site-row-details-${site.id.toString()}`"
                :aria-label="`${isExpanded(site) ? 'Hide' : 'Show'} hostnames and checks for site ${siteLabel(site)}`"
                :title="isExpanded(site) ? 'Hide details' : 'Show hostnames and checks'"
                @click="toggleExpanded(site)"
              >
                <template #icon><ChevronIcon class="icon-sm" /></template>
              </NButton>
            </div>
          </div>

          <div
            v-if="isExpanded(site)"
            :id="`site-row-details-${site.id.toString()}`"
            class="site-row__details"
          >
            <section class="site-detail" :aria-label="`Hostnames for ${siteLabel(site)}`">
              <h3 class="site-row__label">
                Hostnames · {{ site.defaultSite ? "any" : site.hosts.length }}
              </h3>
              <p v-if="site.defaultSite" class="site-detail__empty">
                Serves every request whose hostname no other Site claims.
              </p>
              <ul v-else-if="site.hosts.length" class="site-detail__list">
                <li
                  v-for="host in site.hosts"
                  :key="host.id.toString()"
                  class="site-detail__host"
                >
                  <bdi dir="ltr" :title="host.hostnamePattern">{{
                    displayHostnamePattern(host.hostnamePattern)
                  }}</bdi>
                  <span class="site-detail__facts">
                    {{
                      host.behavior === PublicSiteHostBehavior.REDIRECT
                        ? "Redirects to canonical"
                        : "Serves"
                    }}<template v-if="hostTlsLabel(host.tlsCoverage)">
                      · {{ hostTlsLabel(host.tlsCoverage) }}</template
                    >
                  </span>
                </li>
              </ul>
              <p v-else class="site-detail__empty">
                No hostnames claimed. Add one before publishing.
              </p>
            </section>
            <section class="site-detail" :aria-label="`Readiness checks for ${siteLabel(site)}`">
              <h3 class="site-row__label">Readiness</h3>
              <ul v-if="siteActionableIssues(site).length" class="site-detail__list">
                <li
                  v-for="item in siteActionableIssues(site)"
                  :key="`${item.code}-${item.listenerId}-${item.routeId}-${item.hostname}`"
                  class="site-detail__issue"
                  :class="
                    item.severity === PublicSiteReadinessSeverity.BLOCKER
                      ? 'is-blocker'
                      : 'is-warning'
                  "
                >
                  <span class="site-detail__severity">{{
                    item.severity === PublicSiteReadinessSeverity.BLOCKER
                      ? "Blocker"
                      : "Warning"
                  }}</span>
                  <span class="site-detail__message">
                    {{ diagnosticInspectionText(item.message) }}
                    <small v-if="issueContext(item) || item.hostname">
                      <bdi
                        v-if="issueContext(item)"
                        dir="auto"
                        :title="diagnosticInspectionText(issueContext(item))"
                        >{{ diagnosticExcerpt(issueContext(item), 64).text }}</bdi
                      >
                      <bdi
                        v-if="item.hostname"
                        dir="ltr"
                        class="mono-text"
                        :title="item.hostname"
                      >
                        {{ displayHostnamePattern(item.hostname) }}</bdi
                      >
                    </small>
                  </span>
                </li>
              </ul>
              <p v-else class="site-detail__empty">
                No blockers or warnings in the saved configuration.
              </p>
              <p v-if="siteUncheckedCount(site)" class="site-detail__note">
                {{ siteUncheckedCount(site) }}
                {{ siteUncheckedCount(site) === 1 ? "check" : "checks" }}
                (such as DNS or backend reachability) cannot be verified from
                here.
              </p>
            </section>
          </div>
        </li>
      </ul>

      <div v-else class="site-directory__no-match" role="status">
        <p class="weight-semibold copy-sm">No Sites match this view</p>
        <p class="copy-xs muted-text">
          Clear the search or choose another state to see more Sites.
        </p>
        <NButton secondary size="small" @click="clearFilters"
          >Clear filters</NButton
        >
      </div>
    </template>

    <EmptyState
      v-else
      compact
      title="No sites configured"
      description="Assign listeners and routes to a draft before publishing."
    />
  </section>
</template>

<style scoped>
.site-directory {
  container-type: inline-size;
  min-width: 0;
}

.site-directory__header {
  flex-direction: column;
  align-items: stretch;
}

.site-directory__header > :deep(.n-button) {
  width: 100%;
}

/* ---- Triage controls ------------------------------------------------ */

.site-directory__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.5rem 1rem;
}

.site-directory__head h2 {
  margin: 0;
}

.site-directory__controls {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 0.625rem;
  padding: 0.5rem 1rem;
  background: var(--app-panel-muted);
}

.site-filter {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  gap: 0.25rem;
}

.site-filter__option {
  display: inline-flex;
  min-height: 2rem;
  align-items: center;
  gap: 0.5rem;
  border: 1px solid transparent;
  border-radius: 6px;
  padding: 0 0.625rem;
  background: transparent;
  color: var(--app-text-muted);
  cursor: pointer;
  font: inherit;
  font-size: 0.8125rem;
  font-weight: 500;
  transition:
    background-color 150ms ease-out,
    border-color 150ms ease-out,
    color 150ms ease-out;
}

.site-filter__option:hover {
  background: var(--app-hover);
  color: var(--app-text);
}

.site-filter__option:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: 1px;
}

.site-filter__option.is-active {
  border-color: var(--app-border);
  background: var(--app-panel);
  color: var(--app-text);
  box-shadow: 0 1px 0 var(--app-border-subtle);
}

.site-filter__count {
  min-width: 1.25rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.site-filter__option--attention .site-filter__count {
  color: var(--app-warning);
  font-weight: 650;
}

.site-directory__search {
  min-width: 0;
}

.site-directory__count {
  align-self: center;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

/* ---- Ledger ---------------------------------------------------------- */

.site-ledger {
  margin: 0;
  padding: 0;
  list-style: none;
}

.site-row {
  --site-rail: var(--app-success);
  position: relative;
  border-top: 1px solid var(--app-border-subtle);
  transition: background-color 150ms ease-out;
}

.site-row:first-child {
  border-top: 0;
}

/* The lifecycle rail: solid for published, dashed for drafts, muted when the
   published Site is disabled. Text labels carry the same state. */
.site-row::before {
  position: absolute;
  inset-block: 0;
  inset-inline-start: 0;
  width: 3px;
  background: var(--site-rail);
  content: "";
}

.site-row--draft {
  --site-rail: var(--app-text-muted);
}

.site-row--draft::before {
  background: repeating-linear-gradient(
    to bottom,
    var(--site-rail) 0 4px,
    transparent 4px 8px
  );
}

.site-row--impaired {
  --site-rail: var(--app-warning);
}

.site-row__availability {
  color: var(--app-accent);
  font-size: 0.8125rem;
  font-weight: 500;
  text-decoration: underline;
  text-underline-offset: 0.1875rem;
}

.site-row--impaired .site-row__availability {
  color: var(--app-warning);
}

.site-row--impaired .site-verdict--ready {
  color: var(--app-text-muted);
}

.site-row--disabled {
  --site-rail: var(--app-border);
}

.site-row:hover,
.site-row:focus-within {
  background: var(--app-hover);
}

.site-row__grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas:
    "identity actions"
    "delivery delivery"
    "readiness readiness"
    "next next";
  gap: 0.75rem 1rem;
  padding: 0.875rem 1rem 0.875rem 1.25rem;
}

.site-row__identity {
  grid-area: identity;
  display: grid;
  min-width: 0;
  gap: 0.25rem;
  align-content: start;
}

.site-row__host-line {
  display: flex;
  min-width: 0;
  align-items: baseline;
  gap: 0.5rem;
  margin: 0;
}

.site-row__host {
  overflow: hidden;
  color: var(--app-text);
  font-family: var(--font-mono);
  font-size: 0.9375rem;
  font-weight: 600;
  line-height: 1.35;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.site-row__host--any,
.site-row__host--missing {
  font-family: var(--font-body);
  white-space: normal;
}

.site-row__host--missing {
  color: var(--app-text-muted);
  font-weight: 500;
}

.site-row__kind {
  flex: 0 0 auto;
  border: 1px solid var(--app-border);
  border-radius: 4px;
  padding: 0 0.3125rem;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
  line-height: 1.5;
}

.site-row__meta {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.25rem 0.625rem;
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.45;
}

.site-row__name {
  overflow: hidden;
  max-width: 100%;
  color: var(--app-text);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.site-row__id {
  font-family: var(--font-mono);
  font-size: 0.6875rem;
}

.site-row__lifecycle {
  display: inline-flex;
  align-items: center;
  gap: 0.3125rem;
  white-space: nowrap;
}

.site-row__lifecycle-mark {
  width: 0.4375rem;
  height: 0.4375rem;
  border-radius: 50%;
  background: var(--site-rail);
}

.site-row--draft .site-row__lifecycle-mark {
  border: 1.5px dashed var(--site-rail);
  background: transparent;
}

.site-row__aliases {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.25rem 0.375rem;
  margin: 0.125rem 0 0;
}

.site-table__alias {
  display: inline-flex;
  min-width: 0;
  max-width: min(16rem, 100%);
  align-items: center;
  gap: 0.25rem;
  border-radius: 4px;
  padding: 0.0625rem 0.375rem;
  background: var(--app-panel-muted);
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.6875rem;
  line-height: 1.6;
}

.site-table__alias bdi {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.site-table__alias-icon {
  width: 0.75rem;
  height: 0.75rem;
  flex: 0 0 auto;
}

.site-row__more {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
}

.site-row__label {
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
  letter-spacing: 0.03em;
  text-transform: uppercase;
}

.site-row__delivery {
  grid-area: delivery;
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.25rem 0.75rem;
}

.site-row__delivery > .site-row__label {
  display: none;
}

.site-row__listeners {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  gap: 0.25rem 0.75rem;
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: 0.8125rem;
  line-height: 1.45;
}

.site-row__listeners > li {
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
  align-items: baseline;
  gap: 0.375rem;
}

.site-row__listener-name {
  overflow: hidden;
  color: var(--app-text);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.site-row__listener-detail {
  flex: 0 0 auto;
  color: var(--app-text-muted);
  font-family: var(--font-mono);
  font-size: 0.6875rem;
}

.site-row__listeners > li.is-missing .site-row__listener-detail {
  color: var(--app-error);
}

.site-row__redirect {
  flex: 0 0 auto;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
}

.site-row__unassigned {
  margin: 0;
  color: var(--app-warning);
  font-size: 0.8125rem;
}

.site-row__routes {
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.site-row__readiness {
  grid-area: readiness;
  display: grid;
  min-width: 0;
  gap: 0.125rem;
  align-content: start;
}

.site-verdict {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  margin: 0;
  font-size: 0.8125rem;
  font-weight: 600;
  line-height: 1.45;
}

.site-verdict--ready {
  color: var(--app-success);
}

.site-verdict--warning {
  color: var(--app-warning);
}

.site-verdict--blocked {
  color: var(--app-error);
}

.site-row__issue {
  display: -webkit-box;
  overflow: hidden;
  margin: 0;
  color: var(--app-text);
  font-size: 0.75rem;
  line-height: 1.45;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  line-clamp: 2;
}

.site-row__actions {
  grid-area: actions;
  display: flex;
  align-items: flex-start;
  justify-content: flex-end;
  gap: 0.25rem;
}

.site-row__next {
  grid-area: next;
  display: flex;
  min-width: 0;
}

.site-row__icon-button {
  width: 2rem;
  min-width: 2rem;
  padding-inline: 0;
  color: var(--app-text-muted);
}

.site-row__icon-button:hover,
.site-row__icon-button:focus-visible {
  color: var(--app-text);
}

.site-row__delete:hover,
.site-row__delete:focus-visible {
  color: var(--app-error);
}

.site-row__toggle :deep(svg) {
  transition: transform 150ms ease-out;
}

.site-row__toggle.is-open :deep(svg) {
  transform: rotate(180deg);
}

/* ---- Expanded details ----------------------------------------------- */

.site-row__details {
  display: grid;
  gap: 1rem;
  margin: 0 1rem 0.875rem 1.25rem;
  border-top: 1px dashed var(--app-border-subtle);
  padding-top: 0.75rem;
}

.site-detail {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: 0.5rem;
}

.site-detail__list {
  display: grid;
  gap: 0.375rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.site-detail__host {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 0.125rem 0.75rem;
  font-size: 0.75rem;
}

.site-detail__host bdi {
  min-width: 0;
  overflow-wrap: anywhere;
  font-family: var(--font-mono);
}

.site-detail__facts {
  color: var(--app-text-muted);
}

.site-detail__issue {
  display: grid;
  grid-template-columns: 4.25rem minmax(0, 1fr);
  gap: 0.5rem;
  font-size: 0.75rem;
  line-height: 1.45;
}

.site-detail__severity {
  font-weight: 600;
}

.site-detail__issue.is-blocker .site-detail__severity {
  color: var(--app-error);
}

.site-detail__issue.is-warning .site-detail__severity {
  color: var(--app-warning);
}

.site-detail__message {
  display: grid;
  min-width: 0;
  overflow-wrap: anywhere;
}

.site-detail__message small {
  display: flex;
  flex-wrap: wrap;
  gap: 0 0.5rem;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
}

.site-detail__empty,
.site-detail__note {
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.5;
  max-width: 70ch;
}

.site-directory__no-match {
  display: grid;
  justify-items: center;
  gap: 0.5rem;
  padding: 2.5rem 1.25rem;
  text-align: center;
}

.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}

/* ---- Wider containers: aligned ledger columns ------------------------- */

@container (min-width: 40rem) {
  .site-directory__controls {
    grid-template-columns: minmax(12rem, 1fr) auto;
    align-items: center;
    padding-inline: 1.25rem;
  }

  .site-filter {
    grid-column: 1 / -1;
  }

  .site-row__details {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 1.5rem;
  }
}

@container (min-width: 60rem) {
  .site-directory__controls {
    grid-template-columns: auto minmax(12rem, 1fr) auto;
  }

  .site-filter {
    grid-column: auto;
  }

  .site-row__grid {
    /* Fixed trailing columns keep every row's columns aligned regardless of
       which next step a Site needs. */
    grid-template-columns:
      minmax(14rem, 1.35fr)
      minmax(11rem, 1fr)
      minmax(12rem, 1fr)
      9.75rem
      6.5rem;
    grid-template-areas: "identity delivery readiness next actions";
    align-items: start;
    gap: 1.25rem;
    padding: 0.875rem 1.25rem 0.875rem 1.5rem;
  }

  .site-row__delivery {
    display: grid;
    align-content: start;
    gap: 0.25rem;
  }

  .site-row__delivery > .site-row__label {
    display: block;
  }

  .site-row__listeners {
    display: grid;
    gap: 0.125rem;
  }

  .site-row__next {
    justify-content: flex-end;
  }

  .site-row__details {
    margin-inline-start: 1.5rem;
    margin-inline-end: 1.25rem;
  }
}

@media (min-width: 640px) {
  .site-directory__header {
    flex-direction: row;
    align-items: center;
  }

  .site-directory__header > :deep(.n-button) {
    width: auto;
  }
}

@media (pointer: coarse) {
  .site-filter__option {
    min-height: 2.75rem;
  }

  .site-row__icon-button,
  .site-row__actions :deep(.n-button),
  .site-row__next :deep(.n-button) {
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}

@container (min-width: 60rem) {
  @media (pointer: coarse) {
    .site-row__grid {
      grid-template-columns:
        minmax(14rem, 1.35fr)
        minmax(11rem, 1fr)
        minmax(12rem, 1fr)
        9.75rem
        8.75rem;
    }
  }
}

@media (prefers-reduced-motion: reduce) {
  .site-row,
  .site-filter__option,
  .site-row__toggle :deep(svg) {
    transition: none;
  }
}
</style>
