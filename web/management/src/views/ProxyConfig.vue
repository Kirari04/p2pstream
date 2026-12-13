<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute } from "vue-router";
import { NButton } from "naive-ui";
import { useManagementClient } from "@/composables/useManagementClient";
import DisabledHint from "@/components/DisabledHint.vue";
import PageHeader from "@/components/kit/PageHeader.vue";
import PageTabs, { type PageTabSection } from "@/components/kit/PageTabs.vue";
import StatusDot from "@/components/kit/StatusDot.vue";
import PublicListenersPanel from "@/components/PublicListenersPanel.vue";
import PublicSiteDirectory from "@/components/PublicSiteDirectory.vue";
import PublicSiteMigrationPanel from "@/components/PublicSiteMigrationPanel.vue";
import PublicProxyEditorHost from "@/components/editors/PublicProxyEditorHost.vue";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { useManagementContext } from "@/composables/useManagementContext";
import { BUSY_REASON } from "@/lib/disabledReasons";
import { listenerAvailability } from "@/lib/publicListenerPresentation";
import { diagnosticInspectionText } from "@/lib/diagnosticText";
import {
  proxyStateLabel,
  severityForState,
} from "@/lib/publicProxyLabels";
import {
  ProxyState,
  type PublicListener,
  type PublicSite,
} from "@/gen/proto/p2pstream/v1/management_pb";

const proxySectionKeys = ["sites", "listeners"] as const;
type ProxySectionKey = (typeof proxySectionKeys)[number];
const managementClient = useManagementClient();
const route = useRoute();

const {
  dashboard,
  publicProxyConfig,
  isBusy,
  runManagementAction,
  setProxyRunning,
} = useManagementContext();

const status = computed(() => dashboard.value?.status ?? null);
const config = computed(() => publicProxyConfig.value ?? null);
const proxyState = computed(
  () => status.value?.proxy?.state ?? ProxyState.UNSPECIFIED,
);
const proxyIsRunning = computed(
  () =>
    proxyState.value === ProxyState.RUNNING ||
    status.value?.proxyRunning === true,
);
const proxyError = computed(
  () => status.value?.proxy?.lastError || status.value?.proxyLastError || "",
);
const proxySeverity = computed(() => severityForState(proxyState.value));
const listeners = computed(() => config.value?.listeners ?? []);
const routes = computed(() => config.value?.routes ?? []);
const sites = computed(() => config.value?.sites ?? []);
const listenerStatuses = computed(() =>
  config.value?.proxy?.listeners.length ? config.value.proxy.listeners : status.value?.proxy?.listeners ?? [],
);
const statusesById = computed(() => new Map(listenerStatuses.value.map((status) => [status.listenerId, status])));
const listenerBadge = computed(() => {
  const { total, running, unknown } = listenerAvailability(listeners.value.map(({ id }) => id), statusesById.value);
  return unknown ? `${total} · ${unknown} unknown` : `${total} · ${running} running`;
});
const busyDisabledReason = computed(() => (isBusy.value ? BUSY_REASON : ""));
const editorHost = ref<InstanceType<typeof PublicProxyEditorHost> | null>(null);
const { confirm } = useConfirmDialog();

const proxyTabSections = computed<PageTabSection[]>(() => [
  {
    key: "sites",
    label: "Sites",
    path: "/proxy/sites",
    badge: sites.value.length.toString(),
  },
  {
    key: "listeners",
    label: "Public Listeners",
    path: "/proxy/listeners",
    badge: listenerBadge.value,
  },
]);
const activeProxySection = computed<ProxySectionKey>(() =>
  normalizeProxySection(route.params.section),
);

async function run(action: () => Promise<void>) {
  if (!runManagementAction) return;
  await runManagementAction(action);
}

function normalizeProxySection(value: unknown): ProxySectionKey {
  const section = Array.isArray(value) ? value[0] : value;
  return proxySectionKeys.includes(section as ProxySectionKey)
    ? (section as ProxySectionKey)
    : "sites";
}

function openAddListenerModal() {
  editorHost.value?.openCreateListener();
}

function editListener(listener: PublicListener) {
  editorHost.value?.openListener(listener.id);
}

function openAddSiteModal() {
  editorHost.value?.openCreateSite();
}

function editSite(site: PublicSite) {
  editorHost.value?.openSite(site.id);
}

function editLegacyRoute(routeId: bigint) {
  editorHost.value?.openRoute(routeId);
}

function siteRouteCount(site: PublicSite): number {
  return routes.value.filter((route) => route.siteId === site.id).length;
}

async function deleteSite(site: PublicSite) {
  const routeCount = siteRouteCount(site);
  if (routeCount > 0) {
    if (
      await confirm(
        "Site still owns routes",
        `“${diagnosticInspectionText(site.name)}” owns ${routeCount.toString()} ${routeCount === 1 ? "route" : "routes"}. Open its workspace to review or delete those routes first?`,
        "Open Site",
      )
    )
      editSite(site);
    return;
  }
  if (
    !(await confirm(
      "Delete Site",
      `Delete “${diagnosticInspectionText(site.name)}” and release its ${site.hosts.length.toString()} claimed ${site.hosts.length === 1 ? "hostname" : "hostnames"}? Routes are never reassigned automatically.`,
    ))
  )
    return;
  await run(async () => {
    await managementClient.deletePublicSite({ id: site.id });
  });
}
</script>

<template>
  <div v-if="dashboard" class="proxy-page">
    <PageHeader title="Proxy" class="proxy-page-header">
      <template #actions>
        <span aria-live="polite" class="proxy-header-state">
          <StatusDot
            :tone="proxySeverity === 'success' ? 'success' : proxySeverity === 'warn' ? 'warning' : proxyState === ProxyState.ERROR ? 'error' : 'neutral'"
            :label="proxyStateLabel(proxyState, status?.proxyRunning)"
          />
        </span>
        <DisabledHint
          v-if="!proxyIsRunning"
          :disabled="Boolean(busyDisabledReason)"
          :reason="busyDisabledReason"
        >
          <NButton
            type="primary"
            size="small"
            :loading="isBusy && !proxyIsRunning"
            :disabled="Boolean(busyDisabledReason)"
            @click="setProxyRunning?.(true)"
          >
            Start proxy
          </NButton>
        </DisabledHint>
        <DisabledHint
          v-else
          :disabled="Boolean(busyDisabledReason)"
          :reason="busyDisabledReason"
        >
          <NButton
            secondary
            size="small"
            :loading="isBusy && proxyIsRunning"
            :disabled="Boolean(busyDisabledReason)"
            @click="setProxyRunning?.(false)"
          >
            Stop proxy
          </NButton>
        </DisabledHint>
      </template>
      <template #tabs>
        <PageTabs :sections="proxyTabSections" label="Proxy configuration sections" />
      </template>
    </PageHeader>

    <p
      v-if="proxyError"
      role="alert"
      class="proxy-error round-md framed error-border error-surface pad-x-lg pad-y-md copy-sm error-text"
    >
      {{ diagnosticInspectionText(proxyError) }}
    </p>

    <template v-if="activeProxySection === 'sites'">
      <PublicSiteMigrationPanel
        :config="config"
        @edit-route="editLegacyRoute"
      />
      <PublicSiteDirectory
        :statuses-by-id="statusesById"
        :sites="sites"
        :routes="routes"
        :listeners="listeners"
        @create="openAddSiteModal"
        @edit="editSite"
        @delete="deleteSite"
      />
    </template>

    <PublicListenersPanel
      v-else
      :listeners="listeners"
      :statuses="listenerStatuses"
      :sites="sites"
      :routes="routes"
      @create="openAddListenerModal"
      @edit="editListener"
    />

    <PublicProxyEditorHost ref="editorHost" :config="config" />
  </div>
</template>

<style scoped>
.proxy-page {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 1rem;
}

.proxy-page-header {
  margin-bottom: 0;
}

.proxy-header-state {
  display: inline-flex;
  align-items: center;
  padding-inline: 0.25rem;
}

.proxy-error {
  overflow-wrap: anywhere;
}

.workbench-section-header {
  flex-direction: column;
  align-items: stretch;
}

.workbench-section-header > :deep(.n-button) {
  width: 100%;
}

.route-table {
  min-width: 0;
}

.route-table__header,
.route-table__row {
  display: grid;
  grid-template-columns:
    minmax(13rem, 1.15fr)
    minmax(15rem, 1.4fr)
    minmax(7.75rem, 0.45fr)
    7.5rem;
  column-gap: 1rem;
  align-items: center;
  padding-inline: 1.25rem;
}

.route-table__header {
  min-height: 2.25rem;
  border-bottom: 1px solid var(--app-border-subtle);
  background: var(--app-panel-muted);
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 600;
  line-height: 1.25;
}

.route-table__actions-heading {
  text-align: right;
}

.route-table__row {
  min-height: 3.75rem;
  padding-block: 0.5rem;
  transition: background-color 160ms ease-out;
}

.route-table__row + .route-table__row {
  border-top: 1px solid var(--app-border-subtle);
}

.route-table__row:hover,
.route-table__row:focus-within {
  background: var(--app-hover);
}

.route-table__identity,
.route-table__destination,
.route-table__status {
  min-width: 0;
}

.route-table__primary-line {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 0.5rem;
  line-height: 1.35;
}

.route-table__listener,
.route-table__destination-label {
  overflow: hidden;
  color: var(--app-text);
  font-size: 0.875rem;
  font-weight: 600;
  text-overflow: ellipsis;
  unicode-bidi: plaintext;
  white-space: nowrap;
}

.route-table__id {
  flex: 0 0 auto;
  color: var(--app-text-muted);
  font-size: 0.6875rem;
}

.route-table__default,
.route-table__access,
.route-table__action {
  flex: 0 0 auto;
  border-radius: 4px;
  padding: 0.0625rem 0.375rem;
  background: var(--app-panel-muted);
  color: var(--app-text-muted);
  font-size: 0.6875rem;
  font-weight: 600;
  line-height: 1.5;
}

.route-table__access {
  background: var(--app-accent-soft);
  color: var(--app-accent);
}

.route-table__action--redirect {
  background: var(--app-accent-soft);
  color: var(--app-accent);
}

.route-table__technical {
  overflow: hidden;
  margin: 0.125rem 0 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.35;
  text-overflow: ellipsis;
  unicode-bidi: plaintext;
  white-space: nowrap;
}

.route-table__status {
  display: grid;
  grid-template-columns: minmax(2.25rem, auto) 1fr;
  align-items: center;
  gap: 0.625rem;
}

.route-table__priority {
  color: var(--app-text);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}

.route-table__state {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 0.375rem;
  color: var(--app-success);
  font-size: 0.75rem;
  font-weight: 500;
  white-space: nowrap;
}

.route-table__state-dot {
  width: 0.4375rem;
  height: 0.4375rem;
  flex: 0 0 auto;
  border-radius: 50%;
  background: currentColor;
}

.route-table__state--disabled {
  color: var(--app-text-muted);
}

.route-table__actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.375rem;
}

.route-table__actions :deep(.n-button) {
  width: 2.25rem;
  min-width: 2.25rem;
  padding-inline: 0;
}

@media (max-width: 860px) {
  .route-table__header {
    display: none;
  }

  .route-table__row {
    grid-template-columns: minmax(0, 1fr) auto;
    grid-template-areas:
      "identity actions"
      "destination destination"
      "status status";
    gap: 0.5rem 0.75rem;
    min-height: 0;
    padding-block: 0.75rem;
  }

  .route-table__identity {
    grid-area: identity;
  }

  .route-table__destination {
    grid-area: destination;
  }

  .route-table__status {
    grid-area: status;
    display: flex;
  }

  .route-table__priority::before {
    content: "Priority ";
    color: var(--app-text-muted);
    font-family: var(--font-body);
    font-weight: 400;
  }

  .route-table__actions {
    grid-area: actions;
  }
}

@media (max-width: 520px) {
  .route-table__row {
    padding-inline: 1rem;
  }

  .route-table__id {
    display: none;
  }

  .route-table__actions {
    gap: 0.25rem;
  }

  .route-table__actions :deep(.n-button) {
    width: 2rem;
    min-width: 2rem;
  }
}

@media (pointer: coarse) {
  .route-table__actions :deep(.n-button) {
    width: 2.75rem;
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}

@media (min-width: 640px) {
  .workbench-section-header {
    flex-direction: row;
    align-items: center;
  }

  .workbench-section-header > :deep(.n-button) {
    width: auto;
  }
}
</style>
