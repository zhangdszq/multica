CREATE TABLE issue_external_run (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    issue_id uuid NOT NULL,
    member_id uuid NOT NULL,
    source_key text NOT NULL UNIQUE,
    agent text NOT NULL,
    started_at timestamptz NOT NULL,
    completed_at timestamptz,
    status text NOT NULL DEFAULT 'running',
    steps jsonb NOT NULL DEFAULT '[]',
    reported_at timestamptz NOT NULL DEFAULT now()
);
