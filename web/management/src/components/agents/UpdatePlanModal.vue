<script setup lang="ts">
import { computed, ref, shallowRef, watch } from "vue";
import { NAlert, NButton, NCheckbox, NInput, NInputNumber, NModal } from "naive-ui";
import { CheckCircle2 as CheckIcon, TriangleAlert as WarningIcon } from "@lucide/vue";
import { useManagementClient } from "@/composables/useManagementClient";
import { messageFromError } from "@/lib/errors";
import { modalCardStyle, modalScrollableContentStyle } from "@/lib/naiveUi";
import { updaterIsFresh } from "@/lib/agentsPresentation";
import {
  agentIsAlreadyOnUpdateTarget,
  agentRolloutStatus,
  agentUpdatePreviewBlockerLabel,
} from "@/lib/agentUpdateRecovery";
import type { CallOptions } from "@connectrpc/connect";
import type {
  AgentUpdateCampaign,
  AgentUpdateOverviewAgent,
  AgentUpdatePreviewAgent,
  AgentUpdateTarget,
  AgentUpdateManagementAuthority,
} from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  show: boolean;
  agents: readonly AgentUpdateOverviewAgent[];
  campaigns: readonly AgentUpdateCampaign[];
  trustedTarget: AgentUpdateTarget | null;
  managementAuthority: AgentUpdateManagementAuthority | null;
  /** Any management mutation is running (shared busy state). */
  busy: boolean;
  /** This modal's create mutation is in flight. */
  creating: boolean;
  /** Last refresh error from the overview polling, surfaced in the footer. */
  operationError: string;
  /** Shared single-flight mutation runner owned by the updates view. */
  runMutation: (
    action: (options: CallOptions) => Promise<unknown>,
    onSuccess: () => void,
    onError: (message: string, unconfirmed: boolean) => void,
  ) => Promise<void>;
}>();

const emit = defineEmits<{
  (event: "update:show", show: boolean): void;
  (event: "created", campaign: AgentUpdateCampaign): void;
}>();

const managementClient = useManagementClient();

const planError = ref("");
const planErrorTitle = ref("");
const planName = ref("");
const selectedAgentIds = ref<string[]>([]);
const maxUnavailable = ref(1);
const minimumEligiblePerRoute = ref(1);
const canaryCount = ref(1);
const waveSize = ref(1);
const healthyDwellSeconds = ref(120);
const preview = ref<AgentUpdatePreviewAgent[]>([]);
const previewFingerprint = ref("");
const previewRequest = shallowRef<AbortController>();
const previewLoading = computed(() => Boolean(previewRequest.value));
const planBusy = computed(() => previewLoading.value || props.busy);

const previewBlocked = computed(() => preview.value.filter((agent) => !agent.eligible));
const selectedTargetDigest = computed(() => props.trustedTarget?.manifestSha256 ?? "");
const currentPlanFingerprint = computed(() => [
  selectedTargetDigest.value,
  planName.value.trim(),
  [...selectedAgentIds.value].sort().join(","),
  maxUnavailable.value,
  minimumEligiblePerRoute.value,
  canaryCount.value,
  waveSize.value,
  healthyDwellSeconds.value,
  selectedAgentIds.value.map((id) => {
    const agent = props.agents.find((item) => item.agentId.toString() === id);
    return agent ? [id, agent.updaterEnrolled, agent.connected, agent.activeAssignmentId, agent.updaterVersion, updaterIsFresh(agent), agent.tunnelVersion, agent.tunnelCommit].join(":") : `${id}:missing`;
  }).sort().join(","),
].join("\u0000"));
const previewIsCurrent = computed(() => Boolean(previewFingerprint.value) && previewFingerprint.value === currentPlanFingerprint.value);
const canCreate = computed(() => Boolean(
  !props.operationError && props.trustedTarget && props.managementAuthority && planName.value.trim() && selectedAgentIds.value.length > 0 &&
  preview.value.length === selectedAgentIds.value.length && previewBlocked.value.length === 0 && previewIsCurrent.value,
));

function agentUnavailableForPlan(agent: AgentUpdateOverviewAgent): boolean {
  return !agent.updaterEnrolled || !agent.connected || Boolean(agent.activeAssignmentId) || agentIsAlreadyOnUpdateTarget(agent, props.trustedTarget);
}

function policyRequest() {
  return {
    maxUnavailable: BigInt(maxUnavailable.value),
    minimumEligibleAgentsPerRoute: BigInt(minimumEligiblePerRoute.value),
    canaryCount: BigInt(canaryCount.value),
    waveSize: BigInt(waveSize.value),
    healthyDwellMillis: BigInt(healthyDwellSeconds.value * 1000),
  };
}

async function previewPlan() {
  if (planBusy.value || !props.trustedTarget || selectedAgentIds.value.length === 0) return;
  const fingerprint = currentPlanFingerprint.value;
  const request = new AbortController();
  previewRequest.value = request;
  planError.value = "";
  preview.value = [];
  previewFingerprint.value = "";
  try {
    const response = await managementClient.previewAgentUpdateCampaign({
      agentIds: selectedAgentIds.value.map(BigInt),
      target: props.trustedTarget,
      policy: policyRequest(),
    }, { signal: request.signal, timeoutMs: 15000 });
    if (previewRequest.value !== request) return;
    preview.value = response.agents;
    previewFingerprint.value = fingerprint;
  } catch (error) {
    if (previewRequest.value !== request) return;
    planErrorTitle.value = "Safety preview failed";
    planError.value = messageFromError(error);
  } finally {
    if (previewRequest.value === request) previewRequest.value = undefined;
  }
}

function cancelPreview() {
  previewRequest.value?.abort();
  previewRequest.value = undefined;
}

async function createPlan() {
  if (planBusy.value || !canCreate.value || !props.trustedTarget) return;
  const target = props.trustedTarget;
  let created: AgentUpdateCampaign | undefined;
  planError.value = "";
  await props.runMutation(async (options) => {
    const response = await managementClient.createAgentUpdateCampaign({
      name: planName.value.trim(),
      agentIds: selectedAgentIds.value.map(BigInt),
      target,
      policy: policyRequest(),
    }, options);
    created = response.campaign;
  }, () => {
    if (created) emit("created", created);
    emit("update:show", false);
  }, (error, unconfirmed) => {
    planErrorTitle.value = unconfirmed ? "Unable to confirm campaign start" : "Unable to start campaign";
    planError.value = error;
    if (unconfirmed) previewFingerprint.value = "";
  });
}

function toggleAgent(agent: AgentUpdateOverviewAgent, checked: boolean) {
  const id = agent.agentId.toString();
  selectedAgentIds.value = checked
    ? Array.from(new Set([...selectedAgentIds.value, id]))
    : selectedAgentIds.value.filter((candidate) => candidate !== id);
  preview.value = [];
  previewFingerprint.value = "";
}

function previewBlockerLabel(blocker: string): string {
  return agentUpdatePreviewBlockerLabel(blocker, props.trustedTarget?.minimumUpdaterVersion);
}

watch(() => props.show, (open) => {
  if (open) {
    planError.value = "";
    planName.value = props.trustedTarget ? `Fleet to ${props.trustedTarget.version}` : "Fleet update";
    selectedAgentIds.value = props.agents.filter((agent) => !agentUnavailableForPlan(agent)).map((agent) => agent.agentId.toString());
    preview.value = [];
    previewFingerprint.value = "";
  } else {
    cancelPreview();
  }
}, { flush: "sync" });

defineExpose({ cancelPreview });
</script>

<template>
  <NModal :show="show" preset="card" title="Plan Agent Rollout" class="agent-update-modal"
    :style="modalCardStyle('760px')" :content-style="modalScrollableContentStyle()"
    :closable="!creating" :mask-closable="false" :close-on-esc="!creating"
    @update:show="(value: boolean) => emit('update:show', value)">
    <div class="stack-lg">
      <NAlert type="info" :bordered="false">Preview is authoritative: the server re-evaluates route quorum, connectivity, enrollment, and active assignments before creating the campaign.</NAlert>
      <label class="agent-update-field"><span>Campaign name</span><NInput v-model:value="planName" maxlength="128" :disabled="planBusy" /></label>
      <div class="agent-update-form-grid">
        <label class="agent-update-field"><span>Max unavailable</span><NInputNumber v-model:value="maxUnavailable" :min="1" :max="100" :disabled="planBusy" /></label>
        <label class="agent-update-field"><span>Other agents required per route</span><NInputNumber v-model:value="minimumEligiblePerRoute" :min="1" :max="100" :disabled="planBusy" /></label>
        <label class="agent-update-field"><span>Canary agents</span><NInputNumber v-model:value="canaryCount" :min="1" :max="100" :disabled="planBusy" /></label>
        <label class="agent-update-field"><span>Wave size</span><NInputNumber v-model:value="waveSize" :min="1" :max="100" :disabled="planBusy" /></label>
        <label class="agent-update-field"><span>Healthy dwell seconds</span><NInputNumber v-model:value="healthyDwellSeconds" :min="10" :max="86400" :disabled="planBusy" /></label>
      </div>
      <div class="agent-update-agent-picker">
        <p class="stat-label">Agents</p>
        <label v-for="agent in agents" :key="agent.agentPublicId" :class="{ 'agent-update-agent-picker__blocked': agentUnavailableForPlan(agent) }">
          <NCheckbox
            :checked="selectedAgentIds.includes(agent.agentId.toString())"
            :disabled="planBusy || (!selectedAgentIds.includes(agent.agentId.toString()) && agentUnavailableForPlan(agent))"
            @update:checked="toggleAgent(agent, $event)"
          />
          <span><strong>{{ agent.name }}</strong><small>{{ agentRolloutStatus(agent, [...campaigns], trustedTarget) }}</small></span>
        </label>
      </div>
      <div v-if="preview.length" class="agent-update-preview">
        <div v-for="agent in preview" :key="agent.agentPublicId" :class="{ 'agent-update-preview--blocked': !agent.eligible }">
          <CheckIcon v-if="agent.eligible" /><WarningIcon v-else />
          <span><strong>{{ agent.name }}</strong><small>{{ agent.eligible ? "Eligible" : agent.blockers.map(previewBlockerLabel).join("; ") }}</small></span>
        </div>
      </div>
      <NAlert v-if="preview.length && !previewIsCurrent" type="warning" :bordered="false">
        Rollout settings changed after the last safety preview. Preview again before starting.
      </NAlert>
    </div>
    <template #footer>
      <div class="agent-update-modal__footer">
        <NAlert v-if="planError" type="error" :title="planErrorTitle" :bordered="false" class="agent-update-modal__error">
          {{ planError }}
        </NAlert>
        <NAlert v-else-if="operationError" type="error" title="Unable to refresh update status" :bordered="false" class="agent-update-modal__error">
          {{ operationError }}
        </NAlert>
        <div class="agent-update-modal__actions">
          <NButton :disabled="creating" @click="emit('update:show', false)">Cancel</NButton>
          <NButton secondary :loading="previewLoading" :disabled="planBusy || !trustedTarget || !selectedAgentIds.length" @click="previewPlan">Preview safety</NButton>
          <NButton type="primary" :loading="creating" :disabled="!canCreate || planBusy" @click="createPlan">Start campaign</NButton>
        </div>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.agent-update-field { display: grid; gap: 0.35rem; }
.agent-update-field > span { color: var(--app-text-muted); font-size: 0.75rem; font-weight: 600; }
.agent-update-form-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0.75rem; }
.agent-update-field :deep(.n-input-number) { width: 100%; }
.agent-update-agent-picker { overflow: hidden; border: 1px solid var(--app-border-subtle); border-radius: 8px; }
.agent-update-agent-picker > p { margin: 0; padding: 0.625rem 0.875rem; background: var(--app-panel-muted); }
.agent-update-agent-picker > label { display: flex; align-items: center; gap: 0.75rem; border-top: 1px solid var(--app-border-subtle); padding: 0.625rem 0.875rem; }
.agent-update-agent-picker > label > span { min-width: 0; }
.agent-update-agent-picker strong,
.agent-update-agent-picker small { display: block; overflow-wrap: anywhere; }
.agent-update-agent-picker strong { font-size: 0.875rem; font-weight: 600; }
.agent-update-agent-picker small { color: var(--app-text-muted); font-size: 0.75rem; }
.agent-update-agent-picker__blocked strong { color: var(--app-text-muted); }
.agent-update-preview { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0.5rem; }
.agent-update-preview > div { display: flex; align-items: flex-start; gap: 0.5rem; border: 1px solid var(--app-border-subtle); border-left: 3px solid var(--app-success); border-radius: 6px; padding: 0.625rem; }
.agent-update-preview > div > svg { width: 1rem; height: 1rem; flex: 0 0 auto; margin-top: 0.1rem; color: var(--app-success); }
.agent-update-preview > div > span,
.agent-update-preview strong,
.agent-update-preview small { display: block; min-width: 0; }
.agent-update-preview strong { font-size: 0.875rem; font-weight: 600; overflow-wrap: anywhere; }
.agent-update-preview small { margin-top: 0.1rem; color: var(--app-text-muted); font-size: 0.75rem; overflow-wrap: anywhere; }
.agent-update-preview > .agent-update-preview--blocked { border-left-color: var(--app-warning); }
.agent-update-preview > .agent-update-preview--blocked > svg { color: var(--app-warning); }
.agent-update-modal__actions { display: flex; justify-content: flex-end; gap: 0.6rem; }
.agent-update-modal__footer { display: grid; gap: 1rem; }
.agent-update-modal__error { max-height: min(12rem, 25dvh); overflow-y: auto; overflow-wrap: anywhere; }

@media (max-width: 900px) {
  .agent-update-form-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 640px) {
  .agent-update-form-grid,
  .agent-update-preview { grid-template-columns: 1fr; }
  .agent-update-modal__actions { flex-wrap: wrap; }
}
</style>
