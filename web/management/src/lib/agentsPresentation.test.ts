import { describe, expect, test } from "bun:test";
import { create } from "@bufbuild/protobuf";
import {
  AgentUpdateAssignmentState as State,
  AgentUpdateCampaignState as CampaignState,
  AgentUpdateDesiredAction as Action,
  AgentUpdateCampaignSchema,
  AgentUpdateOverviewAgentSchema,
} from "@/gen/proto/p2pstream/v1/management_pb";
import { assignmentTone, campaignAssignmentCounts, campaignCountsLabel, campaignTone, updatesNextAction } from "./agentsPresentation";

const target = { version: "v2", commit: "c2" };
const agent = (id: number, fields: Record<string, unknown> = {}) => create(AgentUpdateOverviewAgentSchema, {
  agentId: BigInt(id), agentPublicId: `a${id}`, name: `Agent ${id}`, connected: true, updaterEnrolled: true, tunnelVersion: "v1", tunnelCommit: "c1", ...fields,
});

describe("agents presentation", () => {
  test("counts assignments by rollout phase and labels what is still waiting", () => {
    const campaign = create(AgentUpdateCampaignSchema, {
      state: CampaignState.RUNNING,
      assignments: [
        { id: 1n, state: State.SUCCEEDED },
        { id: 2n, state: State.HEALTHY_DWELL },
        { id: 3n, state: State.PENDING },
        { id: 4n, state: State.FAILED },
        { id: 5n, state: State.BLOCKED },
      ],
    });
    const counts = campaignAssignmentCounts(campaign);
    expect(counts).toEqual({ total: 5, succeeded: 1, inFlight: 1, failed: 2, pending: 1, cancelled: 0 });
    expect(campaignCountsLabel(counts)).toBe("1 in progress · 1 queued · 2 failed or blocked");
    expect(campaignCountsLabel(campaignAssignmentCounts({ assignments: [] }))).toBe("No assignments");
  });

  test("tones pair rollback and failure with attention states", () => {
    expect(assignmentTone(create(AgentUpdateCampaignSchema, { assignments: [{ state: State.FAILED, desiredAction: Action.ROLLBACK }] }).assignments[0]!)).toBe("warn");
    expect(assignmentTone(create(AgentUpdateCampaignSchema, { assignments: [{ state: State.BLOCKED }] }).assignments[0]!)).toBe("error");
    expect(assignmentTone(create(AgentUpdateCampaignSchema, { assignments: [{ state: State.STAGING }] }).assignments[0]!)).toBe("progress");
    const stranded = create(AgentUpdateCampaignSchema, { state: CampaignState.CANCELLED, assignments: [{ id: 1n, state: State.BLOCKED, cordoned: true }] });
    expect(campaignTone(stranded)).toBe("error");
    expect(campaignTone(create(AgentUpdateCampaignSchema, { state: CampaignState.COMPLETED }))).toBe("ok");
  });

  test("next action prefers recovery, then an active rollout, then planning", () => {
    const stranded = create(AgentUpdateCampaignSchema, {
      id: 9n, name: "Stranded", state: CampaignState.CANCELLED,
      assignments: [{ id: 1n, state: State.BLOCKED, cordoned: true, desiredAction: Action.NONE }],
    });
    const running = create(AgentUpdateCampaignSchema, {
      id: 10n, name: "Wave", state: CampaignState.RUNNING,
      assignments: [{ id: 2n, state: State.SUCCEEDED }, { id: 3n, state: State.STAGING }],
    });
    const base = { agents: [agent(1), agent(2)], target, authorityAvailable: true };
    expect(updatesNextAction({ ...base, campaigns: [running, stranded] })).toMatchObject({ kind: "recover", tone: "error", campaignId: "9" });
    expect(updatesNextAction({ ...base, campaigns: [running] })).toMatchObject({ kind: "follow", campaignId: "10", detail: "1 of 2 proven healthy · 1 in progress." });
    expect(updatesNextAction({ ...base, campaigns: [] })).toMatchObject({ kind: "plan", title: "2 managed agents are not on v2" });
  });

  test("next action explains fail-closed control, enrollment, and a current fleet", () => {
    expect(updatesNextAction({ agents: [agent(1)], campaigns: [], target: null, authorityAvailable: true }).kind).toBe("unavailable");
    expect(updatesNextAction({ agents: [agent(1)], campaigns: [], target, authorityAvailable: false }).kind).toBe("unavailable");
    expect(updatesNextAction({ agents: [agent(1, { updaterEnrolled: false })], campaigns: [], target, authorityAvailable: true }).kind).toBe("enroll");
    const current = agent(1, { tunnelVersion: "v2", tunnelCommit: "c2" });
    expect(updatesNextAction({ agents: [current], campaigns: [], target, authorityAvailable: true }).kind).toBe("current");
    expect(updatesNextAction({ agents: [current, agent(2, { updaterEnrolled: false })], campaigns: [], target, authorityAvailable: true }).kind).toBe("enroll");
    expect(updatesNextAction({ agents: [], campaigns: [], target, authorityAvailable: true }).kind).toBe("empty");
  });
});
