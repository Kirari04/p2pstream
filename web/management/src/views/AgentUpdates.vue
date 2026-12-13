<script setup lang="ts">
import { computed, inject, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import { NAlert, NButton, NInput, NSpin, useMessage } from "naive-ui";
import { Code, ConnectError, type CallOptions } from "@connectrpc/connect";
import {
  ArrowRight as ArrowRightIcon,
  CheckCircle2 as CheckIcon,
  Info as InfoIcon,
  LoaderCircle as ProgressIcon,
  RefreshCw as RefreshIcon,
  TriangleAlert as WarningIcon,
} from "@lucide/vue";
import { dashboardKey, isBusyKey, selectedEnvironmentIdKey, selectedEnvironmentBlockedKey } from "@/composables/managementContextKeys";
import { useManagementClient } from "@/composables/useManagementClient";
import { messageFromError } from "@/lib/errors";
import { agentIsAlreadyOnUpdateTarget, canResumeUpdateCampaign, recoverableUpdateAssignments, retryableStageAssignments } from "@/lib/agentUpdateRecovery";
import { createAgentUpdatePolling } from "@/lib/agentUpdatePolling";
import AccessibleSelect from "@/components/ui/AccessibleSelect.vue";
import { CAMPAIGN_QUERY_MAX_LENGTH, normalizeCampaignQuery } from "@/lib/agentUpdateCampaignList";
import AgentSetupModal from "@/components/AgentSetupModal.vue";
import DisabledHint from "@/components/DisabledHint.vue";
import AgentStateMark from "@/components/agents/AgentStateMark.vue";
import AgentsPageHeader from "@/components/agents/AgentsPageHeader.vue";
import UpdateCampaignCard from "@/components/agents/UpdateCampaignCard.vue";
import UpdateEnrollmentTable from "@/components/agents/UpdateEnrollmentTable.vue";
import UpdatePlanModal from "@/components/agents/UpdatePlanModal.vue";
import "@/components/agents/agents.css";
import {
  campaignIsActive,
  shortUpdateDigest,
  updaterIsFresh,
  updatesNextAction,
  type AgentTone,
} from "@/lib/agentsPresentation";
import {
  AgentUpdateCampaignState,
  type AgentUpdateCampaign,
  type AgentUpdateOverviewAgent,
  type GetAgentUpdateOverviewResponse,
} from "@/gen/proto/p2pstream/v1/management_pb";

const managementClient = useManagementClient();
const dashboard = inject(dashboardKey, computed(() => null));
const isBusy = inject(isBusyKey, computed(() => false));
const message = useMessage();
const selectedEnvironmentId = inject(selectedEnvironmentIdKey, computed(() => "0"));
const selectedEnvironmentBlocked = inject(selectedEnvironmentBlockedKey, computed(() => ""));

const overview = ref<GetAgentUpdateOverviewResponse | null>(null);
const campaigns = ref<AgentUpdateCampaign[]>([]);
const campaignPageSize = 20;
const campaignOffset = ref(0);
const campaignSearch = ref("");
const campaignQuery = ref("");
const campaignState = ref<AgentUpdateCampaignState>(AgentUpdateCampaignState.UNSPECIFIED);
const attentionCampaigns = ref<AgentUpdateCampaign[]>([]);
const campaignStateOptions = [
  { label: "All campaign states", value: AgentUpdateCampaignState.UNSPECIFIED },
  { label: "Running", value: AgentUpdateCampaignState.RUNNING },
  { label: "Paused", value: AgentUpdateCampaignState.PAUSED },
  { label: "Completed", value: AgentUpdateCampaignState.COMPLETED },
  { label: "Cancelled", value: AgentUpdateCampaignState.CANCELLED },
];
const campaignFilterActive = computed(() => Boolean(campaignQuery.value || campaignState.value));
const campaignHasMore = ref(false);
const inspectedCampaignId = ref("");
const inspectedCampaign = ref<AgentUpdateCampaign | null>(null);
const inspectionError = ref("");
let inspectionRequest: AbortController | undefined;
const visibleAssignmentCount = ref(50);
const loading = ref(false);
const operationError = ref("");
const campaignErrors = ref<Record<string, string>>({});
const planOpen = ref(false);
const mutationKind = ref<"create" | "campaign" | null>(null);
const mutationRequest = shallowRef<AbortController>();
const planCreating = computed(() => mutationKind.value === "create");
const planBusy = computed(() => Boolean(mutationKind.value) || isBusy.value);
const campaignBusy = computed(() => isBusy.value || Boolean(mutationKind.value));
const setupModal = ref<InstanceType<typeof AgentSetupModal> | null>(null);

const agents = computed(() => overview.value?.agents ?? []);
const trustedTarget = computed(() => overview.value?.trustedTargets[0] ?? null);
const managementAuthority = computed(() => overview.value?.managementAuthority ?? null);
const managementAuthorityWarning = computed(() => overview.value?.managementAuthorityWarning?.trim() ?? "");
const serverVersion = computed(() => dashboard?.value?.status?.version || "unreported");
const unsupportedAgents = computed(() => agents.value.filter((agent) => !agent.updaterEnrolled).length);
const enrolledAgents = computed(() => agents.value.filter((agent) => agent.updaterEnrolled));
const onlineManagedAgents = computed(() => enrolledAgents.value.filter((agent) => agent.connected && updaterIsFresh(agent)).length);
const activeCampaigns = computed(() => attentionCampaigns.value.filter((campaign) => campaign.state === AgentUpdateCampaignState.RUNNING || campaign.state === AgentUpdateCampaignState.PAUSED));
const onTargetAgents = computed(() => enrolledAgents.value.filter((agent) => agentIsAlreadyOnUpdateTarget(agent, trustedTarget.value)).length);
const orderedCampaigns = computed(() => {
  const inspected = inspectedCampaign.value;
  const visible = inspected && !campaigns.value.some((campaign) => campaign.id === inspected.id)
    ? [inspected, ...campaigns.value]
    : campaigns.value;
  return visible.map((campaign, index) => ({ campaign, index }))
  .sort((left, right) => Number(campaignIsActive(right.campaign)) - Number(campaignIsActive(left.campaign)) || left.index - right.index)
  .map(({ campaign }) => campaign);
});
const nextAction = computed(() => updatesNextAction({
  agents: agents.value,
  campaigns: attentionCampaigns.value,
  target: trustedTarget.value,
  authorityAvailable: Boolean(managementAuthority.value),
}));
const planDisabledReason = computed(() => {
  if (isBusy.value) return "Another management action is running.";
  if (!trustedTarget.value) return "No trusted release target is available.";
  if (!managementAuthority.value) return "The command authority is not pinned.";
  if (!enrolledAgents.value.length) return "Enroll at least one agent's updater first.";
  return "";
});
const selectedTargetDigest = computed(() => trustedTarget.value?.manifestSha256 ?? "");

const polling = createAgentUpdatePolling({
  scope: () => `${selectedEnvironmentId.value}\u0000${selectedEnvironmentBlocked.value}\u0000${campaignOffset.value}\u0000${campaignQuery.value}\u0000${campaignState.value}`,
  canPoll: () => !planBusy.value && !selectedEnvironmentBlocked.value && document.visibilityState !== "hidden",
  load: async (signal) => {
    if (selectedEnvironmentBlocked.value) throw new Error(selectedEnvironmentBlocked.value);
    const options = { signal, timeoutMs: 15000 };
    const scoped = campaignFilterActive.value || campaignOffset.value > 0;
    const [nextOverview, campaignList, attentionList] = await Promise.all([
      managementClient.getAgentUpdateOverview({}, options),
      managementClient.listAgentUpdateCampaigns({
        limit: BigInt(campaignPageSize),
        offset: BigInt(campaignOffset.value),
        query: campaignQuery.value,
        states: campaignState.value ? [campaignState.value] : [],
        summaryOnly: true,
      }, options),
      scoped ? managementClient.listAgentUpdateCampaigns({ limit: BigInt(campaignPageSize), summaryOnly: true }, options) : null,
    ]);
    return { nextOverview, campaignList, attentionList };
  },
  apply: ({ nextOverview, campaignList, attentionList }) => {
    overview.value = nextOverview;
    campaigns.value = campaignList.campaigns;
    attentionCampaigns.value = (attentionList ?? campaignList).campaigns;
    campaignHasMore.value = BigInt(campaignOffset.value + campaignList.campaigns.length) < campaignList.totalCount;
    operationError.value = "";
    void loadInspection();
  },
  error: (error) => { operationError.value = messageFromError(error); },
  loading: (value) => { loading.value = value; },
});

function refresh() {
  return polling.refresh();
}

function openPlan() {
  planOpen.value = true;
}

function campaignCreated(created: AgentUpdateCampaign) {
  const recent = campaignOffset.value === 0 ? campaigns.value : [];
  campaigns.value = [created, ...recent.filter((campaign) => campaign.id !== created.id)].slice(0, campaignPageSize);
  campaignOffset.value = 0;
  message.success("Update campaign started");
}

async function changeCampaign(campaign: AgentUpdateCampaign, action: "pause" | "resume" | "cancel") {
  if (campaignBusy.value || (action === "resume" && !canResumeUpdateCampaign(campaign))) return;
  const request = { campaignId: campaign.id, expectedGeneration: campaign.generation };
  await runCampaignAction(campaign, async (options) => {
    if (action === "pause") await managementClient.pauseAgentUpdateCampaign(request, options);
    else if (action === "resume") await managementClient.resumeAgentUpdateCampaign(request, options);
    else await managementClient.cancelAgentUpdateCampaign(request, options);
  }, action === "cancel" ? "Campaign cancelled" : `Campaign ${action}d`);
}

async function retryFailed(campaign: AgentUpdateCampaign, recovery: boolean) {
  if (campaignBusy.value) return;
  await runCampaignAction(campaign, async (options) => {
    const detail = campaign.summary ? await getCampaignDetails(campaign.id, options) : campaign;
    options.signal?.throwIfAborted();
    if (detail.generation !== campaign.generation) throw new Error("Campaign status changed. Review the refreshed assignments before retrying.");
    const failed = recovery ? recoverableUpdateAssignments(detail) : retryableStageAssignments(detail);
    if (!failed.length) throw new Error("These assignments are no longer waiting for this action.");
    await managementClient.retryAgentUpdateAssignments({
      campaignId: campaign.id,
      assignmentIds: failed.map((assignment) => assignment.id),
      expectedCampaignGeneration: campaign.generation,
    }, options);
  }, recovery ? "Rollback recovery requested" : "Failed assignments queued again");
}

async function runCampaignAction(campaign: AgentUpdateCampaign, action: (options: CallOptions) => Promise<unknown>, successMessage: string) {
  const key = campaign.id.toString();
  delete campaignErrors.value[key];
  await runUpdateMutation("campaign", action, () => message.success(successMessage),
    (error) => { campaignErrors.value[key] = error; });
}

async function runUpdateMutation(
  kind: "create" | "campaign",
  action: (options: CallOptions) => Promise<unknown>,
  onSuccess: () => void,
  onError: (message: string, unconfirmed: boolean) => void,
) {
  if (mutationRequest.value) return;
  const request = new AbortController();
  mutationRequest.value = request;
  mutationKind.value = kind;
  try {
    await action({ signal: request.signal, timeoutMs: 30000 });
    if (mutationRequest.value === request) onSuccess();
  } catch (error) {
    if (mutationRequest.value !== request) return;
    const failure = ConnectError.from(error);
    const unconfirmed = failure.code === Code.DeadlineExceeded || failure.code === Code.Unavailable;
    onError(unconfirmed
      ? "The server did not confirm the action. Check the refreshed campaign status before retrying."
      : messageFromError(error), unconfirmed);
  } finally {
    if (mutationRequest.value === request) {
      mutationRequest.value = undefined;
      mutationKind.value = null;
      void refresh();
    }
  }
}

function runCreateMutation(
  action: (options: CallOptions) => Promise<unknown>,
  onSuccess: () => void,
  onError: (message: string, unconfirmed: boolean) => void,
) {
  return runUpdateMutation("create", action, onSuccess, onError);
}

async function getCampaignDetails(id: bigint, options: CallOptions) {
  const response = await managementClient.listAgentUpdateCampaigns({ campaignId: id }, options);
  const campaign = response.campaigns.find((item) => item.id === id);
  if (!campaign) throw new Error("This campaign could not be loaded from the selected environment.");
  return campaign;
}

async function loadInspection() {
  if (!inspectedCampaignId.value || inspectionRequest) return;
  const request = new AbortController();
  inspectionRequest = request;
  try {
    const campaign = await getCampaignDetails(BigInt(inspectedCampaignId.value), { signal: request.signal, timeoutMs: 15000 });
    if (inspectionRequest !== request) return;
    inspectedCampaign.value = campaign;
    inspectionError.value = "";
  } catch (error) {
    if (inspectionRequest === request) inspectionError.value = messageFromError(error);
  } finally {
    if (inspectionRequest === request) inspectionRequest = undefined;
  }
}

function clearInspection() {
  inspectionRequest?.abort();
  inspectionRequest = undefined;
  inspectedCampaignId.value = "";
  inspectedCampaign.value = null;
  inspectionError.value = "";
}

async function inspectCampaign(id: string) {
  if (inspectedCampaignId.value !== id) {
    clearInspection();
    inspectedCampaignId.value = id;
    visibleAssignmentCount.value = 50;
  }
  await loadInspection();
}

function toggleCampaignDetails(campaign: AgentUpdateCampaign, open: boolean) {
  const id = campaign.id.toString();
  if (open && inspectedCampaignId.value !== id) void inspectCampaign(id);
  if (!open && inspectedCampaignId.value === id) clearInspection();
}

function changeCampaignPage(direction: number) {
  campaignOffset.value = Math.max(0, campaignOffset.value + direction * campaignPageSize);
  clearInspection();
  void polling.scopeChanged();
}

watch(campaignSearch, (value, _previous, onCleanup) => {
  const timer = setTimeout(() => {
    campaignQuery.value = normalizeCampaignQuery(value);
  }, 250);
  onCleanup(() => clearTimeout(timer));
});
watch([campaignQuery, campaignState], () => {
  campaignOffset.value = 0;
  clearInspection();
  void polling.scopeChanged();
});

function enableManagedUpdates(agent: AgentUpdateOverviewAgent) {
  void setupModal.value?.openExisting({ id: agent.agentId, publicId: agent.agentPublicId, name: agent.name, version: agent.tunnelVersion, commit: agent.tunnelCommit }, "enable-updates");
}

function repairUpdater(agent: AgentUpdateOverviewAgent) {
  void setupModal.value?.openExisting({ id: agent.agentId, publicId: agent.agentPublicId, name: agent.name, version: agent.tunnelVersion, commit: agent.tunnelCommit }, "repair-updater");
}

function campaignDomId(campaignId: string): string {
  return `agent-update-campaign-${campaignId}`;
}

async function focusCampaign(campaignId?: string) {
  if (!campaignId) return;
  await inspectCampaign(campaignId);
  await nextTick();
  const article = document.getElementById(campaignDomId(campaignId));
  if (!article) return;
  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  article.scrollIntoView({ behavior: reducedMotion ? "auto" : "smooth", block: "start" });
  article.querySelector<HTMLElement>("h3")?.focus({ preventScroll: true });
}

async function focusEnrollment() {
  await nextTick();
  const section = document.getElementById("agent-update-enrollment-title");
  if (!section) return;
  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  section.scrollIntoView({ behavior: reducedMotion ? "auto" : "smooth", block: "start" });
  section.focus({ preventScroll: true });
}

function nextActionIcon(tone: AgentTone) {
  if (tone === "ok") return CheckIcon;
  if (tone === "progress") return ProgressIcon;
  if (tone === "info") return InfoIcon;
  return WarningIcon;
}

watch([selectedEnvironmentId, selectedEnvironmentBlocked], () => {
  overview.value = null;
  campaigns.value = [];
  attentionCampaigns.value = [];
  campaignSearch.value = "";
  campaignQuery.value = "";
  campaignState.value = AgentUpdateCampaignState.UNSPECIFIED;
  campaignOffset.value = 0;
  campaignHasMore.value = false;
  campaignErrors.value = {};
  operationError.value = "";
  resetUpdateRequests();
  planOpen.value = false;
  void polling.scopeChanged();
}, { flush: "sync" });
function resetUpdateRequests() {
  clearInspection();
  mutationRequest.value?.abort();
  mutationRequest.value = undefined;
  mutationKind.value = null;
}

onMounted(() => { void polling.start(); });
onUnmounted(() => {
  resetUpdateRequests();
  polling.stop();
});
</script>

<template>
  <div class="agent-updates agents-page">
    <AgentsPageHeader
      section="updates"
    >
      <template #actions>
        <NButton quaternary size="small" :loading="loading" :disabled="isBusy" @click="refresh">
          <template #icon><RefreshIcon class="icon-sm" /></template>
          Refresh status
        </NButton>
        <DisabledHint :disabled="Boolean(planDisabledReason)" :reason="planDisabledReason">
          <NButton type="primary" size="small" :disabled="!trustedTarget || !managementAuthority || !enrolledAgents.length || isBusy" @click="openPlan">
            Plan rollout
            <template #icon><ArrowRightIcon class="icon-sm" /></template>
          </NButton>
        </DisabledHint>
      </template>
    </AgentsPageHeader>

    <NAlert v-if="operationError" type="error" :bordered="false" closable @close="operationError = ''">
      {{ operationError }}
    </NAlert>

    <NSpin :show="loading && !overview" content-class="agents-page">
      <!-- One guidance strip owns the page's status story; the fail-closed
           authority warning folds into it instead of stacking another alert. -->
      <div v-if="overview && (nextAction.kind !== 'plan' || managementAuthorityWarning)" class="agents-next" :class="`agents-next--${nextAction.tone}`" role="status">
        <component :is="nextActionIcon(nextAction.tone)" aria-hidden="true" />
        <div class="agents-next__copy">
          <p class="agents-next__title">{{ nextAction.title }}</p>
          <p class="agents-next__detail">{{ nextAction.detail }}</p>
          <p v-if="managementAuthorityWarning" class="agents-next__detail">
            Managed update control is fail-closed: {{ managementAuthorityWarning }}. Public proxy traffic is unaffected.
          </p>
        </div>
        <div v-if="nextAction.campaignId || nextAction.kind === 'enroll'" class="agents-next__actions">
          <NButton v-if="nextAction.campaignId" secondary size="small" attr-type="button" @click="focusCampaign(nextAction.campaignId)">
            {{ nextAction.kind === "recover" ? "Review recovery" : "Follow campaign" }}
          </NButton>
          <NButton v-else-if="nextAction.kind === 'enroll'" secondary size="small" attr-type="button" @click="focusEnrollment">Review enrollment</NButton>
        </div>
      </div>

      <dl v-if="overview && (trustedTarget || managementAuthority || agents.length)" class="agents-facts" aria-label="Release trust and fleet readiness">
        <div class="agents-fact" :class="{ 'agents-fact--warn': !trustedTarget }">
          <dt>Trusted target</dt>
          <dd>{{ trustedTarget?.version || "None" }}</dd>
          <span class="agents-fact__detail">{{ trustedTarget ? `sequence ${trustedTarget.releaseSequence} · server ${serverVersion}` : `server ${serverVersion}` }}</span>
        </div>
        <div class="agents-fact">
          <dt>Release identity</dt>
          <dd class="agent-update-digest">{{ shortUpdateDigest(selectedTargetDigest) }}</dd>
          <AgentStateMark class="agents-fact__detail" :tone="trustedTarget ? 'ok' : 'warn'" :label="trustedTarget ? 'Verified manifest' : 'Unavailable'" />
        </div>
        <div class="agents-fact">
          <dt>Command authority</dt>
          <dd class="agent-update-digest">{{ managementAuthority ? shortUpdateDigest(managementAuthority.keyId) : "unavailable" }}</dd>
          <AgentStateMark class="agents-fact__detail" :tone="managementAuthority ? 'ok' : 'warn'" :label="managementAuthority ? `Pinned · epoch ${managementAuthority.epoch}` : 'Unavailable'" />
        </div>
        <div class="agents-fact" :class="{ 'agents-fact--warn': unsupportedAgents > 0 }">
          <dt>Managed hosts</dt>
          <dd>{{ enrolledAgents.length }}<span class="agents-fact__unit">/ {{ agents.length }}</span></dd>
          <span class="agents-fact__detail">{{ onlineManagedAgents }} reporting · {{ unsupportedAgents }} need setup</span>
        </div>
        <div class="agents-fact">
          <dt>On target</dt>
          <dd>{{ trustedTarget ? onTargetAgents : "—" }}<span v-if="trustedTarget" class="agents-fact__unit">/ {{ enrolledAgents.length }} managed</span></dd>
          <span class="agents-fact__detail">{{ activeCampaigns.length }} running or paused campaign{{ activeCampaigns.length === 1 ? "" : "s" }}</span>
        </div>
      </dl>

      <section class="agents-panel agent-update-campaigns" aria-labelledby="agent-update-campaigns-title">
        <div class="agents-panel__head">
          <div class="agents-panel__heading">
            <h2 id="agent-update-campaigns-title">Update campaigns</h2>
          </div>
          <span v-if="campaigns.length" class="agents-count"><strong>{{ campaigns.length }}</strong> campaign{{ campaigns.length === 1 ? "" : "s" }}</span>
        </div>
        <div v-if="attentionCampaigns.length || campaignFilterActive || campaignSearch" class="agent-campaign-filters">
          <NInput
            v-model:value="campaignSearch"
            clearable
            size="small"
            placeholder="Search campaigns"
            :maxlength="CAMPAIGN_QUERY_MAX_LENGTH"
            :input-props="{ 'aria-label': 'Search campaigns' }"
          />
          <AccessibleSelect
            v-model:value="campaignState"
            :options="campaignStateOptions"
            accessible-label="Filter campaigns by state"
            size="small"
          />
        </div>
        <NAlert v-if="inspectionError" type="error" title="Unable to load campaign assignments" :bordered="false">
          {{ inspectionError }}
          <NButton text @click="loadInspection">Retry</NButton>
        </NAlert>
        <div v-if="orderedCampaigns.length" class="agent-update-campaigns__rows">
          <UpdateCampaignCard
            v-for="campaign in orderedCampaigns"
            :key="campaign.id.toString()"
            :campaign="campaign"
            :inspected-campaign="inspectedCampaign"
            :inspected="inspectedCampaignId === campaign.id.toString()"
            :visible-assignment-count="visibleAssignmentCount"
            :busy="campaignBusy"
            :error="campaignErrors[campaign.id.toString()]"
            :inspection-error="inspectionError"
            @change="(action) => changeCampaign(campaign, action)"
            @retry="(recovery) => retryFailed(campaign, recovery)"
            @toggle-details="(open) => toggleCampaignDetails(campaign, open)"
            @show-more="visibleAssignmentCount += 50"
            @clear-error="delete campaignErrors[campaign.id.toString()]"
          />
        </div>
        <div v-else class="agents-empty">
          <strong>{{ campaignFilterActive ? "No campaigns match these filters" : "No managed update campaigns yet" }}</strong>
          <template v-if="!campaignFilterActive && nextAction.kind === 'plan'">
            <p>{{ nextAction.title }}. {{ nextAction.detail }}</p>
          </template>
        </div>
        <nav v-if="campaignOffset > 0 || campaignHasMore" class="agent-update-pagination" aria-label="Campaign history pages">
          <NButton secondary size="small" :disabled="loading || campaignOffset === 0" @click="changeCampaignPage(-1)">Previous</NButton>
          <span>Page {{ Math.floor(campaignOffset / campaignPageSize) + 1 }}</span>
          <NButton secondary size="small" :disabled="loading || !campaignHasMore" @click="changeCampaignPage(1)">Next</NButton>
        </nav>
      </section>

      <section class="agents-panel agent-update-fleet" aria-labelledby="agent-update-enrollment-title">
        <div class="agents-panel__head">
          <div class="agents-panel__heading">
            <h2 id="agent-update-enrollment-title" tabindex="-1">Updater enrollment</h2>
            <p v-if="trustedTarget">This target requires pinned updater {{ trustedTarget.minimumUpdaterVersion }} or newer. Repair updates the pinned updater and keeps the live tunnel binary.</p>
          </div>
          <span class="agents-count"><strong>{{ enrolledAgents.length }}/{{ agents.length }}</strong> enrolled</span>
        </div>
        <UpdateEnrollmentTable
          :agents="agents"
          :trusted-target="trustedTarget"
          :authority-available="Boolean(managementAuthority)"
          :busy="campaignBusy"
          :is-busy="isBusy"
          @repair="repairUpdater"
          @enable="enableManagedUpdates"
          @focus-campaign="focusCampaign"
        />
      </section>

      <details class="agents-panel agent-update-contract">
        <summary class="agent-update-contract__summary">
          <h2 id="agent-update-contract-title">How a rollout proceeds</h2>
        </summary>
        <ol class="agent-update-contract__steps">
          <li><strong>Verify</strong><span>Signer, manifest digest, and tunnel protocol compatibility.</span></li>
          <li><strong>Stage</strong><span>Download and attest the artifact while traffic stays live.</span></li>
          <li><strong>Drain</strong><span>Cordon only while each route keeps its required eligible agents.</span></li>
          <li><strong>Prove</strong><span>A fresh tunnel must survive the healthy dwell before the next wave.</span></li>
        </ol>
        <p class="agent-update-contract__note">A failed gate reserves the host for recovery and prevents activation.</p>
      </details>
    </NSpin>

    <UpdatePlanModal
      v-model:show="planOpen"
      :agents="agents"
      :campaigns="attentionCampaigns"
      :trusted-target="trustedTarget"
      :management-authority="managementAuthority"
      :busy="planBusy"
      :creating="planCreating"
      :operation-error="operationError"
      :run-mutation="runCreateMutation"
      @created="campaignCreated"
    />

    <AgentSetupModal ref="setupModal" />
  </div>
</template>

<style scoped>
.agent-update-digest {
  font-size: 0.875rem !important;
}

.agent-campaign-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  padding: 0.625rem 1rem;
}
.agent-campaign-filters > * {
  flex: 0 1 14rem;
}
.agent-update-pagination {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.75rem;
  padding: 1rem;
}

.agent-update-campaigns { container: update-campaigns / inline-size; }
.agent-update-campaigns__rows { display: grid; grid-template-columns: minmax(0, 1fr); }
.agent-update-campaigns__rows > :deep(.agent-update-campaign:first-child) { border-top: 0; }

.agent-update-fleet h2 { scroll-margin-top: 5rem; }
.agent-update-fleet h2:focus-visible { outline: 2px solid var(--app-focus); outline-offset: 2px; border-radius: 2px; }

/* ---------- Rollout contract ---------- */

.agent-update-contract__summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.25rem 0.75rem;
  padding: 0.625rem 1rem;
  cursor: pointer;
  list-style: none;
}

.agent-update-contract__summary::-webkit-details-marker {
  display: none;
}

.agent-update-contract__summary::after {
  content: "Show steps";
  color: var(--app-accent);
  font-size: 0.75rem;
  font-weight: 500;
}

.agent-update-contract[open] .agent-update-contract__summary::after {
  content: "Hide steps";
}

.agent-update-contract__summary h2 {
  margin: 0;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
}

.agent-update-contract__note {
  max-width: 70ch;
  margin: 0.625rem 1rem;
  color: var(--app-text-muted);
  font-size: 0.8125rem;
  line-height: 1.5;
}

.agent-update-contract__summary:focus-visible {
  outline: 2px solid var(--app-focus);
  outline-offset: -2px;
}

.agent-update-contract[open] .agent-update-contract__summary {
  border-bottom: 1px solid var(--app-border-subtle);
}

.agent-update-contract__steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  margin: 0;
  padding: 0;
  list-style: none;
  counter-reset: contract;
}
.agent-update-contract__steps li {
  display: grid;
  gap: 0.2rem;
  align-content: start;
  min-width: 0;
  padding: 0.875rem 1.25rem 1rem;
  counter-increment: contract;
}
.agent-update-contract__steps li + li { border-left: 1px solid var(--app-border-subtle); }
.agent-update-contract__steps strong { color: var(--app-text); font-size: 0.875rem; font-weight: 600; }
.agent-update-contract__steps strong::before {
  margin-right: 0.5rem;
  color: var(--app-text-muted);
  content: counter(contract, decimal-leading-zero);
  font-family: var(--font-mono);
  font-size: 0.75rem;
  font-weight: 500;
}
.agent-update-contract__steps span { color: var(--app-text-muted); font-size: 0.875rem; line-height: 1.5; }

@media (max-width: 900px) {
  .agent-update-contract__steps { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .agent-update-contract__steps li:nth-child(3) { border-left: 0; }
  .agent-update-contract__steps li:nth-child(n + 3) { border-top: 1px solid var(--app-border-subtle); }
}

@media (max-width: 520px) {
  .agent-update-contract__steps { grid-template-columns: minmax(0, 1fr); }
  .agent-update-contract__steps li + li { border-top: 1px solid var(--app-border-subtle); border-left: 0; }
}
</style>
