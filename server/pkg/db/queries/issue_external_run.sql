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
SELECT id, member_id, agent, started_at, completed_at, status, reported_at
FROM issue_external_run WHERE workspace_id = $1 AND issue_id = $2
ORDER BY started_at DESC;

-- name: GetExternalRun :one
SELECT * FROM issue_external_run WHERE id = $1 AND workspace_id = $2;
