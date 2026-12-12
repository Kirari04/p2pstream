<script setup lang="ts">
import { computed, inject, reactive, ref } from "vue";
import {
  Pencil as PencilIcon,
  Plus as PlusIcon,
  RefreshCw as RefreshIcon,
  Trash2 as TrashIcon,
} from "@lucide/vue";
import { NAlert, NButton, NCheckbox, NDrawer, NDrawerContent, NInput, NSelect } from "naive-ui";
import DisabledHint from "@/components/DisabledHint.vue";
import StatusDot from "@/components/kit/StatusDot.vue";
import { isBusyKey, runManagementActionKey } from "@/composables/managementContextKeys";
import { useConfirmDialog } from "@/composables/useConfirmDialog";
import { useManagementClient } from "@/composables/useManagementClient";
import { BUSY_REASON } from "@/lib/disabledReasons";
import {
  customTrustedProxyFormFromProto,
  customTrustedProxyPayloadFromForm,
  customTrustedProxyValidationReason,
  defaultCustomTrustedProxyForm,
  formatRefreshTimestamp,
  isRefreshStale,
  type CustomTrustedProxyForm,
} from "@/lib/publicVisitorIdentityForm";
import {
  PublicTrustedProxyHeaderMode,
  PublicTrustedProxyProvider,
  type GetPublicProxyConfigResponse,
  type PublicTrustedProxySource,
} from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  config: GetPublicProxyConfigResponse | null;
}>();

const managementClient = useManagementClient();
const runManagementAction = inject(runManagementActionKey);
const isBusy = inject(isBusyKey, computed(() => false));
const { confirm } = useConfirmDialog();

const sources = computed(() => props.config?.trustedProxySources ?? []);
const builtInSources = computed(() => sources.value.filter((source) => source.builtIn));
const customSources = computed(() => sources.value.filter((source) => !source.builtIn));
const enabledSources = computed(() => sources.value.filter((source) => source.enabled));
const trustSummary = computed(() => enabledSources.value.length
  ? `${enabledSources.value.length.toString()} trusted ${enabledSources.value.length === 1 ? "source" : "sources"}`
  : "Direct peers only");

const proxyForm = reactive<CustomTrustedProxyForm>(defaultCustomTrustedProxyForm());
const proxyEditorOpen = ref(false);

const proxySaveDisabledReason = computed(() => {
  if (isBusy.value) return BUSY_REASON;
  return customTrustedProxyValidationReason(proxyForm);
});
const headerModeOptions = [
  { label: "Single IP", value: PublicTrustedProxyHeaderMode.SINGLE_IP },
  { label: "Trusted chain", value: PublicTrustedProxyHeaderMode.TRUSTED_CHAIN },
];

function openCreateProxy() {
  Object.assign(proxyForm, defaultCustomTrustedProxyForm());
  proxyEditorOpen.value = true;
}

function openEditProxy(source: PublicTrustedProxySource) {
  Object.assign(proxyForm, customTrustedProxyFormFromProto(source));
  proxyEditorOpen.value = true;
}

function closeProxyEditor() {
  proxyEditorOpen.value = false;
}

async function run(action: () => Promise<void>, successMessage?: string): Promise<boolean> {
  if (!runManagementAction) return false;
  return runManagementAction(action, successMessage);
}

async function setSourceEnabled(source: PublicTrustedProxySource, enabled: boolean) {
  await run(async () => {
    await managementClient.updatePublicTrustedProxySource({
      id: source.id,
      name: source.name,
      enabled,
      cidrs: source.builtIn ? [] : source.cidrs,
      headerName: source.headerName,
      headerMode: source.headerMode,
    });
  }, enabled ? `${source.name} trusted` : `${source.name} trust disabled`);
}

async function refreshSource(source: PublicTrustedProxySource) {
  await run(async () => {
    await managementClient.refreshPublicTrustedProxySource({ id: source.id });
  }, `${source.name} ranges refreshed`);
}

async function saveProxy() {
  if (proxySaveDisabledReason.value) return;
  const payload = customTrustedProxyPayloadFromForm(proxyForm);
  const ok = await run(async () => {
    if (proxyForm.id) {
      await managementClient.updatePublicTrustedProxySource({ id: BigInt(proxyForm.id), ...payload });
    } else {
      await managementClient.createPublicTrustedProxySource(payload);
    }
  }, proxyForm.id ? "Trusted proxy updated" : "Trusted proxy created");
  if (ok) proxyEditorOpen.value = false;
}

async function deleteProxy(source: PublicTrustedProxySource) {
  if (!await confirm(
    "Delete Trusted Proxy Source",
    `${source.name} will no longer be allowed to supply visitor identity. Requests from its peers will use their network address instead.`,
  )) return;
  await run(async () => {
    await managementClient.deletePublicTrustedProxySource({ id: source.id });
  }, "Trusted proxy deleted");
}

function providerLabel(provider: PublicTrustedProxyProvider): string {
  switch (provider) {
    case PublicTrustedProxyProvider.CLOUDFLARE: return "Cloudflare";
    case PublicTrustedProxyProvider.BUNNY: return "Bunny CDN";
    case PublicTrustedProxyProvider.CLOUDFRONT: return "Amazon CloudFront";
    default: return "Custom proxy";
  }
}

function providerDescription(provider: PublicTrustedProxyProvider): string {
  switch (provider) {
    case PublicTrustedProxyProvider.CLOUDFLARE:
      return "Uses managed Cloudflare edge ranges and strict CF-Connecting-IP parsing.";
    case PublicTrustedProxyProvider.BUNNY:
      return "Uses managed Bunny edge ranges and strict X-Real-IP parsing.";
    case PublicTrustedProxyProvider.CLOUDFRONT:
      return "Uses AWS CloudFront ranges and resolves a trusted X-Forwarded-For chain.";
    default:
      return "Uses only the peer networks and client-IP header configured here.";
  }
}

function headerModeLabel(mode: PublicTrustedProxyHeaderMode): string {
  return mode === PublicTrustedProxyHeaderMode.TRUSTED_CHAIN ? "Trusted chain" : "Single IP";
}

function sourceRangesStale(source: PublicTrustedProxySource): boolean {
  return source.enabled && source.cidrCount > 0n && isRefreshStale(source.lastRefreshSuccessAtUnixMillis);
}
</script>

<template>
  <section class="trusted-proxies surface-card" aria-labelledby="trusted-proxies-heading">
    <div class="trusted-proxies__header surface-card__header">
      <div class="trusted-proxies__title">
        <h2 id="trusted-proxies-heading" class="copy-base weight-semibold">Trusted proxies &amp; CDNs</h2>
        <span class="copy-xs muted-text">{{ trustSummary }}</span>
      </div>
      <NButton type="primary" size="small" :disabled="isBusy" @click="openCreateProxy">
        <template #icon><PlusIcon class="icon-sm" /></template>
        Add custom source
      </NButton>
    </div>

    <p class="trusted-proxies__copy">
      A trusted source may supply the visitor address used by GeoIP, remote-IP matching, and rate-limit and shaper keys.
      Trust establishes visitor identity only; restrict direct access to the origin separately when traffic must pass through a CDN.
    </p>

    <div v-if="builtInSources.length" class="trusted-proxies__group">
      <div class="trusted-proxies__group-heading">
        <h3>Managed CDN ranges</h3>
        <span>{{ builtInSources.length.toString() }}</span>
      </div>
      <ul class="trusted-proxies__list" aria-label="Built-in trusted proxy sources">
        <li v-for="source in builtInSources" :key="source.id.toString()" class="trusted-proxies__source">
          <div class="trusted-proxies__body">
            <div class="trusted-proxies__name">
              <h4>{{ providerLabel(source.provider) }}</h4>
              <StatusDot :tone="source.enabled ? 'success' : 'neutral'" :label="source.enabled ? 'Trusted' : 'Not trusted'" />
              <StatusDot v-if="source.lastRefreshError" tone="warning" label="Refresh issue" />
              <StatusDot v-else-if="sourceRangesStale(source)" tone="warning" label="Stale ranges" />
            </div>
            <p>{{ providerDescription(source.provider) }}</p>
            <p class="mono-text wrap-anywhere">
              {{ source.headerName }} · {{ headerModeLabel(source.headerMode) }} · {{ source.cidrCount.toString() }} peer ranges
            </p>
            <p>
              Last success: {{ formatRefreshTimestamp(source.lastRefreshSuccessAtUnixMillis) }} ·
              Last attempt: {{ formatRefreshTimestamp(source.lastRefreshAttemptAtUnixMillis) }}
            </p>
            <p v-if="source.lastRefreshError" class="warning-text wrap-anywhere">
              {{ source.lastRefreshError }}<span v-if="source.cidrCount > 0n"> Last valid ranges remain active.</span>
            </p>
            <p v-else-if="sourceRangesStale(source)" class="warning-text">
              These managed ranges have not refreshed successfully in more than 24 hours. The last valid ranges remain active.
            </p>
          </div>
          <div class="trusted-proxies__actions">
            <NButton
              secondary
              size="small"
              :disabled="isBusy"
              :aria-label="`Refresh ${providerLabel(source.provider)} ranges`"
              @click="refreshSource(source)"
            >
              <template #icon><RefreshIcon class="icon-sm" /></template>
              Refresh
            </NButton>
            <NButton
              secondary
              size="small"
              :disabled="isBusy"
              :aria-label="`${source.enabled ? 'Disable' : 'Enable'} trust for ${providerLabel(source.provider)}`"
              @click="setSourceEnabled(source, !source.enabled)"
            >
              {{ source.enabled ? 'Disable trust' : 'Enable trust' }}
            </NButton>
          </div>
        </li>
      </ul>
    </div>

    <div class="trusted-proxies__group">
      <div class="trusted-proxies__group-heading">
        <h3>Custom sources</h3>
        <span>{{ customSources.length.toString() }}</span>
      </div>
      <ul v-if="customSources.length" class="trusted-proxies__list" aria-label="Custom trusted proxy sources">
        <li v-for="source in customSources" :key="source.id.toString()" class="trusted-proxies__source">
          <div class="trusted-proxies__body">
            <div class="trusted-proxies__name">
              <h4 class="wrap-anywhere" dir="auto">{{ source.name }}</h4>
              <StatusDot :tone="source.enabled ? 'success' : 'neutral'" :label="source.enabled ? 'Trusted' : 'Not trusted'" />
            </div>
            <p class="mono-text wrap-anywhere">
              {{ source.headerName }} · {{ headerModeLabel(source.headerMode) }} · {{ source.cidrs.length.toString() }} peer CIDRs
            </p>
          </div>
          <div class="trusted-proxies__actions">
            <NButton secondary size="small" :disabled="isBusy" :aria-label="`Edit trusted proxy source ${source.name}`" :title="`Edit trusted proxy source ${source.name}`" @click="openEditProxy(source)">
              <template #icon><PencilIcon class="icon-sm" /></template>
            </NButton>
            <NButton secondary size="small" :disabled="isBusy" :aria-label="`Delete trusted proxy source ${source.name}`" :title="`Delete trusted proxy source ${source.name}`" @click="deleteProxy(source)">
              <template #icon><TrashIcon class="icon-sm" /></template>
            </NButton>
          </div>
        </li>
      </ul>
      <p v-else class="trusted-proxies__empty">
        No custom proxy source is trusted. Add one only for a proxy whose peer networks and header behavior you control.
      </p>
    </div>
  </section>

  <NDrawer
    v-model:show="proxyEditorOpen"
    placement="right"
    width="min(100vw, 42rem)"
    :aria-label="proxyForm.id ? 'Edit Trusted Proxy Source' : 'Add Trusted Proxy Source'"
    class="editor-drawer"
  >
    <NDrawerContent :title="proxyForm.id ? 'Edit Trusted Proxy Source' : 'Add Trusted Proxy Source'" closable>
      <form class="editor-drawer-form layout-grid space-xl" @submit.prevent="saveProxy">
        <NAlert type="warning" :show-icon="false">
          Trust only peers you administer. A matching peer can control the configured client-IP header and therefore the visitor identity used by security policy.
        </NAlert>

        <label class="layout-grid space-xs copy-xs weight-medium label-case letter-wide muted-text">
          Name
          <NInput v-model:value="proxyForm.name" size="small" :maxlength="64" placeholder="office-ingress" />
        </label>

        <div class="layout-grid space-lg mq-sm-cols-two">
          <label class="layout-grid space-xs copy-xs weight-medium label-case letter-wide muted-text">
            Client-IP header
            <NInput v-model:value="proxyForm.headerName" size="small" class="mono-text" :maxlength="256" placeholder="X-Forwarded-For" />
          </label>
          <label class="layout-grid space-xs copy-xs weight-medium label-case letter-wide muted-text">
            Header parser
            <NSelect
              v-model:value="proxyForm.headerMode"
              :input-props="{ 'aria-label': 'Trusted proxy header parser' }"
              size="small"
              :options="headerModeOptions"
            />
          </label>
        </div>

        <p class="copy-xs line-normal muted-text">
          <template v-if="proxyForm.headerMode === PublicTrustedProxyHeaderMode.SINGLE_IP">
            Single IP requires exactly one valid address. Use it only when this proxy overwrites a dedicated header.
          </template>
          <template v-else>
            Trusted chain parses an IP-only comma-separated chain from right to left and strips only enabled trusted-chain peers configured for this same header.
          </template>
        </p>

        <label class="layout-grid space-xs copy-xs weight-medium label-case letter-wide muted-text">
          Trusted peer CIDRs
          <NInput
            v-model:value="proxyForm.cidrsText"
            type="textarea"
            class="mono-text"
            :autosize="{ minRows: 5, maxRows: 12 }"
            placeholder="192.0.2.0/24&#10;2001:db8::/32"
          />
          <span class="normal-text letter-normal weight-normal line-normal muted-text">
            One IPv4 or IPv6 network per line. These networks identify proxy peers, not visitors.
          </span>
        </label>

        <NCheckbox v-model:checked="proxyForm.enabled">Trust this source immediately after save</NCheckbox>

        <p v-if="proxySaveDisabledReason" class="copy-xs line-normal muted-text" role="status">
          Trusted proxy source cannot be saved: {{ proxySaveDisabledReason }}
        </p>

        <div class="editor-drawer-actions layout-row align-end-row space-md">
          <NButton secondary attr-type="button" @click="closeProxyEditor">Cancel</NButton>
          <DisabledHint :disabled="Boolean(proxySaveDisabledReason)" :reason="proxySaveDisabledReason">
            <NButton type="primary" attr-type="submit" :disabled="Boolean(proxySaveDisabledReason)">
              {{ proxyForm.id ? 'Save changes' : 'Create source' }}
            </NButton>
          </DisabledHint>
        </div>
      </form>
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.trusted-proxies__header {
  align-items: center;
}

.trusted-proxies__title {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 0.25rem 0.75rem;
}

.trusted-proxies__title h2 {
  margin: 0;
  line-height: 1.4;
}

.trusted-proxies__copy {
  max-width: 70ch;
  margin: 0;
  padding: 1rem 1.25rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.55;
}

.trusted-proxies__group {
  border-top: 1px solid var(--app-border-subtle);
}

.trusted-proxies__group-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 1rem;
  border-bottom: 1px solid var(--app-border-subtle);
  background: var(--app-panel-muted);
  padding: 0.5rem 1.25rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
}

.trusted-proxies__group-heading h3 {
  margin: 0;
  font-size: 0.75rem;
  font-weight: 600;
}

.trusted-proxies__group-heading span {
  font-variant-numeric: tabular-nums;
}

.trusted-proxies__list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.trusted-proxies__source {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem 1.5rem;
  padding: 0.875rem 1.25rem;
}

.trusted-proxies__source + .trusted-proxies__source {
  border-top: 1px solid var(--app-border-subtle);
}

.trusted-proxies__body {
  display: grid;
  min-width: 0;
  gap: 0.25rem;
}

.trusted-proxies__body p {
  margin: 0;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  line-height: 1.5;
}

.trusted-proxies__body p.warning-text {
  color: var(--app-warning);
}

.trusted-proxies__name {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.25rem 0.75rem;
}

.trusted-proxies__name h4 {
  margin: 0;
  font-size: 0.875rem;
  font-weight: 600;
  line-height: 1.4;
}

.trusted-proxies__actions {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.5rem;
}

.trusted-proxies__empty {
  margin: 0;
  padding: 1rem 1.25rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.55;
}

@media (max-width: 47.99rem) {
  .trusted-proxies__header,
  .trusted-proxies__source {
    align-items: flex-start;
    flex-direction: column;
  }

  .trusted-proxies__actions {
    justify-content: flex-start;
  }
}

@media (pointer: coarse) {
  .trusted-proxies__actions :deep(.n-button) {
    min-width: 2.75rem;
    min-height: 2.75rem;
  }
}
</style>
