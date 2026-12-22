import type { Issue, IssueAssigneeType } from "../types";

/**
 * Who follows up on an issue: its assignee, or the person behind it when the
 * assignee is an agent. An issue an agent created belongs to the member it
 * acted for. Keep this in step with issueFollowerGroupExpr on the server,
 * which decides the lanes and their counts.
 */
export function issueFollower(
  issue: Pick<
    Issue,
    "assignee_type" | "assignee_id" | "creator_type" | "creator_id" | "requester_id"
  >,
): { type: IssueAssigneeType; id: string } | null {
  if (!issue.assignee_type || !issue.assignee_id) return null;
  if (issue.assignee_type === "agent") {
    if (issue.creator_type === "member") return { type: "member", id: issue.creator_id };
    if (issue.requester_id) return { type: "member", id: issue.requester_id };
  }
  return { type: issue.assignee_type, id: issue.assignee_id };
}
