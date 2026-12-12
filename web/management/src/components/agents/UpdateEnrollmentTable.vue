<script setup lang="ts">
import { NButton } from "naive-ui";
import AgentStateMark from "@/components/agents/AgentStateMark.vue";
import {
  shortUpdateDigest,
  updaterIsFresh,
  updaterLastSeenLabel,
  type AgentTone,
} from "@/lib/agentsPresentation";
import { agentIsAlreadyOnUpdateTarget } from "@/lib/agentUpdateRecovery";
import type { AgentUpdateOverviewAgent, AgentUpdateTarget } from "@/gen/proto/p2pstream/v1/management_pb";

const props = defineProps<{
  agents: readonly AgentUpdateOverviewAgent[];
  trustedTarget: AgentUpdateTarget | null;
  authorityAvailable: boolean;
  busy: boolean;
  isBusy: boolean;
}>();

const emit = defineEmits<{
  (event: "repair", agent: AgentUpdateOverviewAgent): void;
  (event: "enable", agent: AgentUpdateOverviewAgent): void;
  (event: "focus-campaign", campaignId: string): void;
}>();

function enrollmentStatus(agent: AgentUpdateOverviewAgent): { tone: AgentTone; label: string } {
  if (!agent.updaterEnrolled) return { tone: "warn", label: "Setup required" };
  if (!updaterIsFresh(agent)) return { tone: "warn", label: "Worker stale" };
  if (agent.activeAssignmentId) return { tone: "progress", label: "In a rollout" };
  return { tone: "ok", label: "Managed" };
}

function tunnelTargetLabel(agent: AgentUpdateOverviewAgent): string {
  if (!props.trustedTarget) return "";
  if (agentIsAlreadyOnUpdateTarget(agent, props.trustedTarget)) return "on target";
  if (!agent.connected) return "disconnected";
  return `target ${props.trustedTarget.version}`;
}
</script>

<template>
  <div v-if="agents.length" class="agent-update-table-wrap">
    <table class="agent-update-table">
      <thead>
        <tr>
          <th scope="col">Agent</th>
          <th scope="col">Status</th>
          <th scope="col">Pinned rescue</th>
          <th scope="col">Live tunnel</th>
          <th scope="col">Traffic</th>
          <th scope="col"><span class="visually-hidden">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="agent in agents" :key="agent.agentPublicId" class="agents-rail-row" :class="`agents-rail--${enrollmentStatus(agent).tone === 'ok' ? 'ok' : enrollmentStatus(agent).tone}`">
          <th scope="row" data-label="Agent">
            <strong class="agent-update-table__name">{{ agent.name }}</strong>
            <small class="agents-mono">{{ agent.agentPublicId }}</small>
          </th>
          <td data-label="Status">
            <AgentStateMark :tone="enrollmentStatus(agent).tone" :label="enrollmentStatus(agent).label" />
            <small>{{ agent.connected ? "tunnel connected" : "tunnel disconnected" }}</small>
          </td>
          <td data-label="Pinned rescue">
            <strong class="agents-mono">{{ agent.updaterEnrolled ? (agent.updaterVersion || "enrolled") : "not enrolled" }}</strong>
            <small v-if="agent.updaterEnrolled">{{ updaterLastSeenLabel(agent) }}</small>
          </td>
          <td data-label="Live tunnel">
            <strong class="agents-mono">{{ agent.tunnelVersion || "unreported" }}</strong>
            <small v-if="agent.tunnelCommit || tunnelTargetLabel(agent)" class="agents-mono">{{ [agent.tunnelCommit ? shortUpdateDigest(agent.tunnelCommit) : "", tunnelTargetLabel(agent)].filter(Boolean).join(" · ") }}</small>
          </td>
          <td data-label="Traffic">
            <strong>{{ agent.cordoned ? "cordoned" : "eligible" }}</strong>
          </td>
          <td class="agent-update-table__action">
            <template v-if="agent.updaterEnrolled">
              <NButton secondary size="small" :disabled="busy || !trustedTarget || !authorityAvailable" @click="emit('repair', agent)">Repair updater</NButton>
              <NButton v-if="agent.activeCampaignId" text @click="emit('focus-campaign', agent.activeCampaignId.toString())">Open campaign</NButton>
            </template>
            <NButton v-else secondary size="small" :disabled="isBusy || !agent.tunnelVersion || !agent.tunnelCommit" @click="emit('enable', agent)">Enable managed updates</NButton>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
  <div v-else class="agents-empty">
    <strong>No agents are registered.</strong>
    <p>Add an agent on the Fleet page; its updater can be enrolled during installation.</p>
  </div>
</template>

<style scoped>
.agent-update-table-wrap { overflow-x: auto; }
.agent-update-table { width: 100%; border-collapse: collapse; font-size: 0.875rem; }
.agent-update-table th,
.agent-update-table td { min-width: 0; padding: 0.75rem 1rem; text-align: left; vertical-align: top; }
.agent-update-table thead th {
  border-bottom: 1px solid var(--app-border-subtle);
  background: var(--app-panel-muted);
  padding-block: 0.5rem;
  color: var(--app-text-muted);
  font-size: 0.75rem;
  font-weight: 600;
  white-space: nowrap;
}
.agent-update-table tbody tr + tr > * { border-top: 1px solid var(--app-border-subtle); }
.agent-update-table tbody th { font-weight: 400; }
.agent-update-table strong,
.agent-update-table small { display: block; }
.agent-update-table strong { color: var(--app-text); font-weight: 500; overflow-wrap: anywhere; }
.agent-update-table small { margin-top: 0.15rem; color: var(--app-text-muted); font-size: 0.75rem; line-height: 1.4; overflow-wrap: anywhere; }
.agent-update-table__name { max-width: 22rem; font-weight: 600 !important; }
.agent-update-table td[data-label="Status"] :deep(.agents-state),
.agent-update-table td[data-label="Traffic"] strong { white-space: nowrap; }
.agent-update-table__action { text-align: right !important; white-space: nowrap; }
.agent-update-table__action small { max-width: 14rem; margin-left: auto; white-space: normal; }
.agent-update-table tbody tr.agents-rail-row > :first-child { box-shadow: inset 3px 0 0 var(--agents-rail, transparent); }
.agent-update-table tbody tr.agents-rail-row { box-shadow: none; }

@media (max-width: 760px) {
  .agent-update-table thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  .agent-update-table,
  .agent-update-table tbody { display: block; }
  .agent-update-table tbody tr {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.75rem 1rem;
    padding: 0.875rem 1rem;
  }
  .agent-update-table tbody tr + tr { border-top: 1px solid var(--app-border-subtle); }
  .agent-update-table tbody tr + tr > * { border-top: 0; }
  .agent-update-table tbody tr.agents-rail-row > :first-child { box-shadow: none; }
  .agent-update-table tbody tr.agents-rail-row { box-shadow: inset 3px 0 0 var(--agents-rail, transparent); }
  .agent-update-table th,
  .agent-update-table td { display: block; padding: 0; }
  .agent-update-table tbody th { grid-column: 1 / -1; }
  .agent-update-table td[data-label]::before {
    display: block;
    margin-bottom: 0.15rem;
    color: var(--app-text-muted);
    content: attr(data-label);
    font-size: 0.75rem;
    font-weight: 500;
  }
  .agent-update-table__action { grid-column: 1 / -1; text-align: left !important; white-space: normal; }
  .agent-update-table__action small { margin-left: 0; }
}
</style>
