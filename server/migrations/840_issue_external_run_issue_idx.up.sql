CREATE INDEX CONCURRENTLY IF NOT EXISTS issue_external_run_issue_idx ON issue_external_run (workspace_id, issue_id, started_at DESC);
