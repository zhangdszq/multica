import { describe, expect, it } from "vitest";
import { issueFollower } from "./follower";

const base = {
  assignee_type: "agent" as const,
  assignee_id: "agent-1",
  creator_type: "member" as const,
  creator_id: "creator",
  requester_id: null,
};

describe("issueFollower", () => {
  it("follows an agent's issue to the person behind it", () => {
    expect(issueFollower(base)).toEqual({ type: "member", id: "creator" });
    const byAgent = { ...base, creator_type: "agent" as const, creator_id: "agent-1" };
    expect(issueFollower({ ...byAgent, requester_id: "requester" })).toEqual({ type: "member", id: "requester" });
    expect(issueFollower(byAgent)).toEqual({ type: "agent", id: "agent-1" });
  });

  it("keeps people, squads and unassigned issues as they are", () => {
    expect(issueFollower({ ...base, assignee_type: "member", assignee_id: "owner" })).toEqual({ type: "member", id: "owner" });
    expect(issueFollower({ ...base, assignee_type: "squad", assignee_id: "squad" })).toEqual({ type: "squad", id: "squad" });
    expect(issueFollower({ ...base, assignee_type: null, assignee_id: null })).toBeNull();
  });
});
