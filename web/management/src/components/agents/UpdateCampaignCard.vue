<script setup lang="ts">
import { NAlert, NButton } from "naive-ui";
import {
  CirclePause as PauseIcon,
  CirclePlay as PlayIcon,
  RotateCcw as RetryIcon,
  TriangleAlert as WarningIcon,
} from "@lucide/vue";
import AgentStateMark from "@/components/agents/AgentStateMark.vue";
import {
  assignmentActionLabel,
  assignmentEvidence,
  assignmentStateLabel,
  assignmentTone,
  campaignAssignmentCounts,
  campaignCountsLabel,
  campaignStateLabel,
  campaignTone,
  formatUpdateTimestamp,
} from "@/lib/agentsPresentation";
import { canResumeUpdateCampaign, recoverableUpdateCount, retryableStageCount, updateRecoveryMessage } from "@/lib/agentUpdateRecovery";
import { AgentUpdateCampaignState, type AgentUpdateCampaign } from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  campaign: AgentUpdateCampaign;
  /** Full campaign (with assignments) when this card is being inspected. */
  inspectedCampaign: AgentUpdateCampaign | null;
  inspected: boolean;
  visibleAssignmentCount: number;
  busy: boolean;
  error?: string;
  inspectionError?: string;
}>();

const emit = defineEmits<{
  (event: "change", action: "pause" | "resume" | "cancel"): void;
  (event: "retry", recovery: boolean): void;
  (event: "toggle-details", open: boolean): void;
  (event: "show-more"): void;
  (event: "clear-error"): void;
}>();

function domId(): string {
  return `agent-update-campaign-${props.campaign.id.toString()}`;
}

function assignmentProgress(campaign: AgentUpdateCampaign): string {
  const { succeeded, total } = campaignAssignmentCounts(campaign);
  return `${succeeded}/${total}`;
}

function campaignProgressStyle(campaign: AgentUpdateCampaign) {
  const counts = campaignAssignmentCounts(campaign);
  const total = Math.max(1, counts.total);
  return {
    "--ok": `${(counts.succeeded / total) * 100}%`,
    "--flight": `${(counts.inFlight / total) * 100}%`,
    "--failed": `${(counts.failed / total) * 100}%`,
  };
}

function toggleDetails(event: Event) {
  emit("toggle-details", (event.currentTarget as HTMLDetailsElement).open);
}
</script>

<template>
  <article
    :id="domId()"
    class="agent-update-campaign agents-rail-row"
    :class="`agents-rail--${campaignTone(campaign)}`"
    :aria-labelledby="`${domId()}-title`"
  >
    <div class="agent-update-campaign__summary">
      <div class="agent-update-campaign__identity">
        <AgentStateMark :tone="campaignTone(campaign)" :label="campaignStateLabel(campaign.state)" strong />
        <h3 :id="`${domId()}-title`" tabindex="-1">{{ campaign.name }}</h3>
        <p class="agents-mono">{{ campaign.target?.version }} · generation {{ campaign.generation }} · wave {{ campaign.policy?.waveSize || 0n }} · max unavailable {{ campaign.policy?.maxUnavailable || 0n }}</p>
      </div>
      <div class="agent-update-campaign__progress">
        <div class="agent-update-campaign__progress-head">
          <span>Proven healthy</span>
          <strong class="agents-mono">{{ assignmentProgress(campaign) }}</strong>
        </div>
        <div class="agent-update-progress" role="img" :aria-label="`${assignmentProgress(campaign)} proven healthy; ${campaignCountsLabel(campaignAssignmentCounts(campaign))}`" :style="campaignProgressStyle(campaign)">
          <span class="agent-update-progress__ok" /><span class="agent-update-progress__flight" /><span class="agent-update-progress__failed" />
        </div>
        <small>{{ campaignCountsLabel(campaignAssignmentCounts(campaign)) }}</small>
      </div>
      <div class="agent-update-campaign__actions">
        <NButton v-if="campaign.state === AgentUpdateCampaignState.RUNNING" secondary size="small" :disabled="busy" @click="emit('change', 'pause')"><template #icon><PauseIcon /></template>Pause</NButton>
        <NButton v-if="campaign.state === AgentUpdateCampaignState.PAUSED" secondary size="small" :disabled="busy || !canResumeUpdateCampaign(campaign)" :title="canResumeUpdateCampaign(campaign) ? undefined : 'Recover reserved hosts or retry failed assignments before resuming.'" @click="emit('change', 'resume')"><template #icon><PlayIcon /></template>Resume</NButton>
        <NButton v-if="recoverableUpdateCount(campaign)" type="warning" secondary size="small" :disabled="busy" @click="emit('retry', true)"><template #icon><RetryIcon /></template>Recover agents</NButton>
        <NButton v-if="retryableStageCount(campaign)" secondary size="small" :disabled="busy" @click="emit('retry', false)"><template #icon><RetryIcon /></template>Retry failed</NButton>
        <NButton v-if="campaign.state === AgentUpdateCampaignState.RUNNING || campaign.state === AgentUpdateCampaignState.PAUSED" quaternary size="small" type="error" :disabled="busy" @click="emit('change', 'cancel')">Cancel</NButton>
      </div>
    </div>
    <NAlert v-if="error" type="error" :bordered="false" class="agent-update-campaign__error" closable @close="emit('clear-error')">{{ error }}</NAlert>
    <p v-if="updateRecoveryMessage(campaign)" class="agent-update-campaign__recovery" role="status">
      <WarningIcon aria-hidden="true" />
      <span>{{ updateRecoveryMessage(campaign) }}</span>
    </p>
    <p v-if="campaign.summary?.waitingForQuorum" class="agent-update-campaign__recovery" role="status">
      {{ campaign.summary.waitingForQuorum }} waiting for route quorum. Restore eligible targets to continue or cancel the rollout.
    </p>
    <details class="agent-update-campaign__details" :open="inspected" @toggle="toggleDetails">
      <summary>Inspect {{ campaignAssignmentCounts(campaign).total }} agent assignment{{ campaignAssignmentCounts(campaign).total === 1 ? "" : "s" }}</summary>
      <div v-if="inspectedCampaign?.id === campaign.id" class="agent-update-assignment-list">
        <div class="agent-update-assignment agent-update-assignment--head" aria-hidden="true">
          <span>Agent</span><span>State</span><span>Desired action</span><span>Evidence</span><span>Updated</span>
        </div>
        <div v-for="assignment in inspectedCampaign.assignments.slice(0, visibleAssignmentCount)" :key="assignment.id.toString()" class="agent-update-assignment">
          <div class="agent-update-assignment__identity">
            <strong>{{ assignment.agentName || assignment.agentPublicId }}</strong>
            <small class="agents-mono">{{ assignment.agentPublicId }}</small>
          </div>
          <div class="agent-update-assignment__state">
            <span class="agent-update-assignment__label">State</span>
            <AgentStateMark :tone="assignmentTone(assignment)" :label="assignmentStateLabel(assignment)" />
          </div>
          <div class="agent-update-assignment__action"><span class="agent-update-assignment__label">Desired action</span><strong>{{ assignmentActionLabel(assignment.desiredAction) }}</strong></div>
          <div class="agent-update-assignment__evidence"><span class="agent-update-assignment__label">Evidence</span><strong :class="{ 'agent-update-assignment__evidence--failure': assignment.failureCode }">{{ assignmentEvidence(assignment) }}</strong></div>
          <div class="agent-update-assignment__updated"><span class="agent-update-assignment__label">Updated</span><strong class="agents-mono">{{ formatUpdateTimestamp(assignment.updatedAtUnixMillis) }}</strong></div>
        </div>
        <NButton v-if="inspectedCampaign.assignments.length > visibleAssignmentCount" secondary size="small" @click="emit('show-more')">
          Show more assignments
        </NButton>
      </div>
      <p v-else-if="inspected && !inspectionError" role="status">Loading assignments…</p>
    </details>
  </article>
</template>

<style scoped>
.agent-update-campaign { border-top: 1px solid var(--app-border-subtle); scroll-margin-top: 5rem; }

.agent-update-campaign__summary {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(12rem, 0.8fr) auto;
  grid-template-areas: "identity progress actions";
  align-items: center;
  gap: 1rem 1.5rem;
  padding: 1rem 1.25rem;
}

.agent-update-campaign__identity { grid-area: identity; display: grid; gap: 0.25rem; min-width: 0; }
.agent-update-campaign__identity h3 {
  margin: 0;
  color: var(--app-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
  overflow-wrap: anywhere;
}
.agent-update-campaign__identity h3:focus-visible { outline: 2px solid var(--app-focus); outline-offset: 2px; border-radius: 2px; }
.agent-update-campaign__identity p { margin: 0; color: var(--app-text-muted); font-size: 0.75rem; line-height: 1.45; overflow-wrap: anywhere; }

.agent-update-campaign__progress { grid-area: progress; display: grid; gap: 0.35rem; min-width: 0; }
.agent-update-campaign__progress-head { display: flex; align-items: baseline; justify-content: space-between; gap: 0.75rem; }
.agent-update-campaign__progress-head span { color: var(--app-text-muted); font-size: 0.75rem; font-weight: 500; }
.agent-update-campaign__progress-head strong { color: var(--app-text); font-size: 1rem; font-weight: 600; }
.agent-update-campaign__progress small { color: var(--app-text-muted); font-size: 0.75rem; line-height: 1.4; overflow-wrap: anywhere; }

.agent-update-progress {
  display: flex;
  height: 0.375rem;
  overflow: hidden;
  border-radius: 999px;
  background: color-mix(in srgb, var(--app-border) 70%, transparent);
}
.agent-update-progress > span { height: 100%; flex: 0 0 auto; transition: width 180ms ease-out; }
.agent-update-progress__ok { width: var(--ok); background: var(--app-success); }
.agent-update-progress__flight { width: var(--flight); background: var(--app-info); }
.agent-update-progress__failed { width: var(--failed); background: var(--app-error); }

.agent-update-campaign__actions { grid-area: actions; display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 0.5rem; }
.agent-update-campaign__actions svg { width: 1rem; height: 1rem; }

.agent-update-campaign__recovery {
  display: flex;
  align-items: flex-start;
  gap: 0.5rem;
  max-width: 80ch;
  margin: 0;
  padding: 0 1.25rem 1rem;
  color: var(--app-text);
  font-size: 0.875rem;
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.agent-update-campaign__recovery svg { width: 1rem; height: 1rem; flex: 0 0 auto; margin-top: 0.2rem; color: var(--app-warning); }
.agent-update-campaign__error { margin: 0 1.25rem 1rem; overflow-wrap: anywhere; }

.agent-update-campaign__details { border-top: 1px solid var(--app-border-subtle); }
.agent-update-campaign__details summary {
  width: fit-content;
  min-height: 2rem;
  cursor: pointer;
  padding: 0.5rem 1.25rem;
  color: var(--app-accent);
  font-size: 0.875rem;
  font-weight: 500;
  list-style-position: inside;
}
.agent-update-campaign__details summary:focus-visible { outline: 2px solid var(--app-focus); outline-offset: -2px; }
.agent-update-campaign__details > p { margin: 0; padding: 0.5rem 1.25rem 1rem; color: var(--app-text-muted); font-size: 0.8125rem; }

.agent-update-assignment-list { display: grid; grid-template-columns: minmax(0, 1fr); background: var(--app-panel-muted); border-top: 1px solid var(--app-border-subtle); }
.agent-update-assignment {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) minmax(0, 0.8fr) minmax(0, 0.6fr) minmax(0, 1.5fr) minmax(0, 0.8fr);
  grid-template-areas: "identity state action evidence updated";
  align-items: center;
  gap: 0.75rem 1rem;
  padding: 0.625rem 1.25rem;
}
.agent-update-assignment + .agent-update-assignment { border-top: 1px solid var(--app-border-subtle); }
.agent-update-assignment--head { padding-block: 0.5rem; }
.agent-update-assignment--head > span { color: var(--app-text-muted); font-size: 0.75rem; font-weight: 600; }
.agent-update-assignment > div { min-width: 0; }
.agent-update-assignment__label { display: none; margin-bottom: 0.15rem; color: var(--app-text-muted); font-size: 0.75rem; font-weight: 500; }
.agent-update-assignment > div > strong { display: block; color: var(--app-text); font-size: 0.875rem; font-weight: 500; overflow-wrap: anywhere; }
.agent-update-assignment__updated > strong { font-size: 0.75rem !important; }
.agent-update-assignment__evidence--failure { color: var(--app-error) !important; }
.agent-update-assignment__identity { grid-area: identity; }
.agent-update-assignment__identity strong,
.agent-update-assignment__identity small { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.agent-update-assignment__identity strong { color: var(--app-text); font-size: 0.875rem; font-weight: 600; }
.agent-update-assignment__identity small { margin-top: 0.1rem; color: var(--app-text-muted); font-size: 0.75rem; }
.agent-update-assignment__state { grid-area: state; }
.agent-update-assignment__action { grid-area: action; }
.agent-update-assignment__evidence { grid-area: evidence; }
.agent-update-assignment__updated { grid-area: updated; }

@container update-campaigns (max-width: 60rem) {
  .agent-update-campaign__summary {
    grid-template-columns: minmax(0, 1fr) minmax(12rem, 0.7fr);
    grid-template-areas: "identity progress" "actions actions";
  }
  .agent-update-campaign__actions { justify-content: flex-start; }
  .agent-update-assignment--head { display: none; }
  .agent-update-assignment__label { display: block; }
  .agent-update-assignment {
    grid-template-columns: minmax(0, 0.8fr) minmax(0, 0.8fr) minmax(0, 1.5fr);
    grid-template-areas: "identity identity updated" "state action evidence";
    align-items: start;
  }
}

@container update-campaigns (max-width: 40rem) {
  .agent-update-campaign__summary {
    grid-template-columns: minmax(0, 1fr);
    grid-template-areas: "identity" "progress" "actions";
    align-items: start;
  }
  .agent-update-assignment {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-areas: "identity identity" "state action" "evidence evidence" "updated updated";
  }
  .agent-update-assignment__identity strong,
  .agent-update-assignment__identity small { white-space: normal; overflow-wrap: anywhere; }
}

@media (pointer: coarse) {
  .agent-update-campaign__details summary { min-height: 2.75rem; }
}

@media (prefers-reduced-motion: reduce) {
  .agent-update-progress > span { transition: none; }
}
</style>
