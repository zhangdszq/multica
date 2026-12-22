-- Name the person behind issues an agent created before migration 649.
--
-- 649 added requester_user_id for new issues only, so older ones assigned to an
-- agent show nobody in the "Accountable person" swimlanes. The run that created
-- each issue still records its top-of-chain human originator. Copy that value.
-- It is wider than ResolveIssueRequester, which also requires a direct request
-- in chat: a run delegated by another agent counts here too.
--
-- Filled issues also match their requester's "Created by me" filter. Existing
-- requesters are never rewritten, and issues whose run records no person, such
-- as autopilot ones, stay as they are. No wakeup or notification depends on this
-- column, and updated_at and revision are left alone. Re-running is a no-op.
UPDATE issue i
SET requester_user_id = t.originator_user_id
FROM agent_task_queue t
JOIN agent a ON a.id = t.agent_id
WHERE i.requester_user_id IS NULL
  AND i.creator_type = 'agent'
  AND i.assignee_type = 'agent'
  AND i.origin_type IN ('quick_create', 'agent_create')
  AND t.id = i.origin_id
  AND a.id = i.creator_id
  AND a.workspace_id = i.workspace_id
  AND EXISTS (SELECT 1 FROM "user" u WHERE u.id = t.originator_user_id);
