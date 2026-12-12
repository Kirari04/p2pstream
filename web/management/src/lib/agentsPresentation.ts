import {
  AgentUpdateAssignmentState as AssignmentState,
  AgentUpdateCampaignState as CampaignState,
  AgentUpdateDesiredAction as Action,
  type AgentUpdateAssignment,
  type AgentUpdateCampaign,
  type AgentUpdateOverviewAgent,
  type AgentUpdateTarget,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { agentIsAlreadyOnUpdateTarget, recoverableUpdateCount, retryableStageCount, updateRecoveryMessage } from "@/lib/agentUpdateRecovery";

// Shared state vocabulary for the Fleet, Activity, and Updates pages. Every
// tone is rendered with a text label so color is never the only signal.
export type AgentTone = "ok" | "warn" | "error" | "idle" | "info" | "progress";

const inFlightAssignmentStates = new Set<AssignmentState>([
  AssignmentState.STAGING,
  AssignmentState.STAGED,
  AssignmentState.CORDONED,
  AssignmentState.ACTIVATING,
  AssignmentState.AWAITING_TUNNEL,
  AssignmentState.HEALTHY_DWELL,
]);

export function campaignIsActive(campaign: Pick<AgentUpdateCampaign, "state">): boolean {
  return campaign.state === CampaignState.RUNNING || campaign.state === CampaignState.PAUSED;
}

export function campaignTone(campaign: AgentUpdateCampaign): AgentTone {
  if (recoverableUpdateCount(campaign) || updateRecoveryMessage(campaign)) return "error";
  switch (campaign.state) {
    case CampaignState.RUNNING:
      return "progress";
    case CampaignState.PAUSED:
      return "warn";
    case CampaignState.COMPLETED:
      return "ok";
    case CampaignState.CANCELLED:
      return "idle";
    default:
      return "idle";
  }
}

export function assignmentTone(assignment: AgentUpdateAssignment): AgentTone {
  if (assignment.desiredAction === Action.ROLLBACK) return "warn";
  if (assignment.state === AssignmentState.SUCCEEDED) return "ok";
  if (assignment.state === AssignmentState.FAILED || assignment.state === AssignmentState.BLOCKED) return "error";
  if (assignment.state === AssignmentState.CANCELLED) return "idle";
  if (inFlightAssignmentStates.has(assignment.state)) return "progress";
  return "idle";
}

export interface CampaignAssignmentCounts {
  total: number;
  succeeded: number;
  inFlight: number;
  failed: number;
  pending: number;
  cancelled: number;
}

export function campaignAssignmentCounts(campaign: Pick<AgentUpdateCampaign, "assignments" | "summary">): CampaignAssignmentCounts {
  if (campaign.summary) {
    const { total, succeeded, inFlight, failed, cancelled } = campaign.summary;
    return { total, succeeded, inFlight, failed, cancelled, pending: total - succeeded - inFlight - failed - cancelled };
  }
  const counts: CampaignAssignmentCounts = { total: campaign.assignments.length, succeeded: 0, inFlight: 0, failed: 0, pending: 0, cancelled: 0 };
  for (const assignment of campaign.assignments) {
    if (assignment.state === AssignmentState.SUCCEEDED) counts.succeeded += 1;
    else if (assignment.state === AssignmentState.FAILED || assignment.state === AssignmentState.BLOCKED) counts.failed += 1;
    else if (assignment.state === AssignmentState.CANCELLED) counts.cancelled += 1;
    else if (inFlightAssignmentStates.has(assignment.state)) counts.inFlight += 1;
    else counts.pending += 1;
  }
  return counts;
}

export function campaignCountsLabel(counts: CampaignAssignmentCounts): string {
  const parts = [
    counts.inFlight ? `${counts.inFlight} in progress` : "",
    counts.pending ? `${counts.pending} queued` : "",
    counts.failed ? `${counts.failed} failed or blocked` : "",
    counts.cancelled ? `${counts.cancelled} cancelled` : "",
  ].filter(Boolean);
  return parts.length ? parts.join(" · ") : counts.total ? "No assignments waiting" : "No assignments";
}

export type UpdatesNextActionKind = "recover" | "follow" | "unavailable" | "enroll" | "plan" | "current" | "empty";

export interface UpdatesNextAction {
  kind: UpdatesNextActionKind;
  tone: AgentTone;
  title: string;
  detail: string;
  campaignId?: string;
}

export interface UpdatesNextActionInput {
  agents: AgentUpdateOverviewAgent[];
  campaigns: AgentUpdateCampaign[];
  target: Pick<AgentUpdateTarget, "version" | "commit"> | null;
  authorityAvailable: boolean;
}

// The single most useful next step on the Updates page, ordered by urgency:
// stranded hosts first, then a rollout in flight, then why planning is blocked,
// then hosts that still need enrollment, then hosts that can move.
export function updatesNextAction({ agents, campaigns, target, authorityAvailable }: UpdatesNextActionInput): UpdatesNextAction {
  const needsRecovery = campaigns.find((campaign) => recoverableUpdateCount(campaign) || updateRecoveryMessage(campaign));
  if (needsRecovery) {
    const reserved = needsRecovery.summary?.cordoned ?? needsRecovery.assignments.filter((assignment) => assignment.cordoned).length;
    return {
      kind: "recover",
      tone: "error",
      title: `${needsRecovery.name} needs recovery`,
      detail: reserved
        ? `${reserved} host${reserved === 1 ? " is" : "s are"} reserved until rollback or recovery is verified.`
        : "Failed assignments must be recovered before these hosts can join another rollout.",
      campaignId: needsRecovery.id.toString(),
    };
  }
  const failedStage = campaigns.find((campaign) => campaignIsActive(campaign) && retryableStageCount(campaign));
  if (failedStage) {
    const failed = retryableStageCount(failedStage);
    return {
      kind: "recover",
      tone: "warn",
      title: `${failedStage.name} has ${failed} failed assignment${failed === 1 ? "" : "s"}`,
      detail: "Inspect the evidence, then retry the failed assignments or cancel the campaign.",
      campaignId: failedStage.id.toString(),
    };
  }
  const active = campaigns.find(campaignIsActive);
  if (active) {
    const counts = campaignAssignmentCounts(active);
    return {
      kind: "follow",
      tone: active.state === CampaignState.PAUSED ? "warn" : "progress",
      title: `${active.name} is ${active.state === CampaignState.PAUSED ? "paused" : "rolling out"}`,
      detail: `${counts.succeeded} of ${counts.total} proven healthy · ${campaignCountsLabel(counts)}.`,
      campaignId: active.id.toString(),
    };
  }
  if (!agents.length) {
    return { kind: "empty", tone: "idle", title: "No agents registered", detail: "Add an agent on the Fleet page before planning managed updates." };
  }
  if (!target || !authorityAvailable) {
    return {
      kind: "unavailable",
      tone: "warn",
      title: "Rollouts are unavailable",
      detail: !target
        ? "No trusted release target is available, so update control stays fail-closed. Public proxy traffic is unaffected."
        : "The command authority is not pinned, so update control stays fail-closed. Public proxy traffic is unaffected.",
    };
  }
  const enrolled = agents.filter((agent) => agent.updaterEnrolled);
  const behind = enrolled.filter((agent) => !agentIsAlreadyOnUpdateTarget(agent, target));
  const notEnrolled = agents.length - enrolled.length;
  if (!enrolled.length) {
    return {
      kind: "enroll",
      tone: "warn",
      title: `${notEnrolled} agent${notEnrolled === 1 ? " needs" : "s need"} updater enrollment`,
      detail: "Enroll a pinned rescue updater once per host. The live tunnel and its token are not changed.",
    };
  }
  if (behind.length) {
    return {
      kind: "plan",
      tone: "info",
      title: `${behind.length} managed agent${behind.length === 1 ? " is" : "s are"} not on ${target.version}`,
      detail: notEnrolled
        ? `Plan a rollout for managed hosts. ${notEnrolled} more need${notEnrolled === 1 ? "s" : ""} enrollment first.`
        : "Plan a rollout; the server previews route quorum and eligibility before anything starts.",
    };
  }
  if (notEnrolled) {
    return {
      kind: "enroll",
      tone: "warn",
      title: `${notEnrolled} agent${notEnrolled === 1 ? " needs" : "s need"} updater enrollment`,
      detail: `Every managed host already runs ${target.version}. Enroll the rest to include them in future rollouts.`,
    };
  }
  return { kind: "current", tone: "ok", title: `Fleet is on ${target.version}`, detail: "Every managed agent runs the trusted target." };
}

// Shared formatting for the managed-update surfaces -------------------------

export const UPDATER_FRESHNESS_WINDOW_MS = 2 * 60 * 1000;

export function shortUpdateDigest(value: string): string {
  return value ? `${value.slice(0, 10)}…${value.slice(-8)}` : "unavailable";
}

export function formatUpdateTimestamp(value: bigint): string {
  return value ? new Date(Number(value)).toLocaleString() : "—";
}

export function updaterIsFresh(agent: AgentUpdateOverviewAgent, nowMs = Date.now()): boolean {
  if (!agent.updaterEnrolled || !agent.updaterLastSeenAtUnixMillis) return false;
  const age = nowMs - Number(agent.updaterLastSeenAtUnixMillis);
  return age >= 0 && age <= UPDATER_FRESHNESS_WINDOW_MS;
}

export function updaterLastSeenLabel(agent: AgentUpdateOverviewAgent, nowMs = Date.now()): string {
  if (!agent.updaterLastSeenAtUnixMillis) return "worker has never checked in";
  const observed = new Date(Number(agent.updaterLastSeenAtUnixMillis));
  return updaterIsFresh(agent, nowMs)
    ? `worker checked in ${observed.toLocaleTimeString()}`
    : `worker stale since ${observed.toLocaleString()}`;
}

function enumLabel(value: string): string {
  return value.toLowerCase().replaceAll("_", " ");
}

export function campaignStateLabel(state: CampaignState): string {
  return CampaignState[state]?.toLowerCase().replaceAll("_", " ") ?? "unknown";
}

export function assignmentStateLabel(assignment: AgentUpdateAssignment): string {
  if (assignment.cordoned && assignment.desiredAction === Action.ROLLBACK) return "rollback pending";
  return enumLabel(AssignmentState[assignment.state] ?? "unknown");
}

export function assignmentActionLabel(action: Action): string {
  return enumLabel(Action[action] ?? "none");
}

export function assignmentEvidence(assignment: AgentUpdateAssignment): string {
  if (assignment.failureCode === "waiting_for_route_quorum") return `Waiting for route quorum · ${assignment.failureDetail}`;
  if (assignment.failureCode) return assignment.failureDetail || assignment.failureCode.replaceAll("_", " ");
  if (assignment.observedVersion) return `Observed ${assignment.observedVersion}${assignment.observedCommit ? ` · ${assignment.observedCommit.slice(0, 10)}` : ""}`;
  if (assignment.freshTunnelAtUnixMillis) return "Fresh tunnel observed; proving health";
  if (assignment.activatedAtUnixMillis) return "Activation attested; awaiting fresh tunnel";
  if (assignment.attestedBinarySha256) return `Binary ${shortUpdateDigest(assignment.attestedBinarySha256)}`;
  return "No execution evidence reported yet";
}
