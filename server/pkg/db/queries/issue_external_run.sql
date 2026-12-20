-- name: CreateExternalRun :exec
INSERT INTO issue_external_run (workspace_id, issue_id, member_id, source_key, agent, started_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (source_key) DO NOTHING;

-- name: LockExternalRun :one
SELECT * FROM issue_external_run
WHERE source_key = $1 AND workspace_id = $2 AND issue_id = $3 AND member_id = $4
FOR UPDATE;

-- name: UpdateExternalRun :exec
UPDATE issue_external_run SET status = $2, steps = $3, completed_at = $4, reported_at = now()
WHERE id = $1;

-- name: ListExternalRuns :many
WITH RECURSIVE subtree(id) AS (
    SELECT root.id FROM issue root
    WHERE root.id = sqlc.arg(issue_id) AND root.workspace_id = sqlc.arg(workspace_id)
    UNION
    SELECT child.id FROM issue child
    JOIN subtree parent ON child.parent_issue_id = parent.id
    WHERE sqlc.arg(include_children)::boolean AND child.workspace_id = sqlc.arg(workspace_id)
)
SELECT r.id, r.issue_id, r.member_id, r.agent, r.started_at, r.completed_at, r.status, r.reported_at,
       i.project_id, i.title AS issue_title, i.number AS issue_number, w.issue_prefix
FROM issue_external_run r
JOIN subtree ON subtree.id = r.issue_id
JOIN issue i ON i.id = r.issue_id AND i.workspace_id = r.workspace_id
JOIN workspace w ON w.id = i.workspace_id
WHERE r.workspace_id = sqlc.arg(workspace_id)
ORDER BY r.started_at DESC, r.id;

-- name: GetExternalRun :one
SELECT * FROM issue_external_run WHERE id = $1 AND workspace_id = $2;
