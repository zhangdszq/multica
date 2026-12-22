package migrations

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestIssueRequesterBackfillCopiesOnlyRecordedPeople(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("integration test requires Postgres at DATABASE_URL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// Temporary tables shadow the real ones for this connection only.
	if _, err := conn.Exec(ctx, `
		CREATE TEMP TABLE "user" (id UUID);
		CREATE TEMP TABLE agent (id UUID, workspace_id UUID);
		CREATE TEMP TABLE agent_task_queue (id UUID, agent_id UUID, originator_user_id UUID);
		CREATE TEMP TABLE issue (name TEXT, workspace_id UUID, creator_type TEXT, creator_id UUID,
			assignee_type TEXT, origin_type TEXT, origin_id UUID, requester_user_id UUID);
		INSERT INTO "user" VALUES ('00000000-0000-4000-8000-0000000000a1'), ('00000000-0000-4000-8000-0000000000a2');
		INSERT INTO agent VALUES
			('00000000-0000-4000-8000-0000000000b1', '00000000-0000-4000-8000-0000000000c1'),
			('00000000-0000-4000-8000-0000000000b2', '00000000-0000-4000-8000-0000000000c2');
		INSERT INTO agent_task_queue VALUES
			('00000000-0000-4000-8000-0000000000d1', '00000000-0000-4000-8000-0000000000b1', '00000000-0000-4000-8000-0000000000a1'),
			('00000000-0000-4000-8000-0000000000d2', '00000000-0000-4000-8000-0000000000b1', NULL),
			('00000000-0000-4000-8000-0000000000d3', '00000000-0000-4000-8000-0000000000b1', '00000000-0000-4000-8000-0000000000a9'),
			('00000000-0000-4000-8000-0000000000d4', '00000000-0000-4000-8000-0000000000b2', '00000000-0000-4000-8000-0000000000a1');
		INSERT INTO issue
		SELECT name, '00000000-0000-4000-8000-0000000000c1', creator, '00000000-0000-4000-8000-0000000000b1',
			assignee, origin, ('00000000-0000-4000-8000-0000000000' || run)::uuid, requester::uuid
		FROM (VALUES
			('filled quick',    'agent',  'agent',  'quick_create', 'd1', NULL),
			('filled delegated','agent',  'agent',  'agent_create', 'd1', NULL),
			('has requester',   'agent',  'agent',  'agent_create', 'd1', '00000000-0000-4000-8000-0000000000a2'),
			('no person',       'agent',  'agent',  'agent_create', 'd2', NULL),
			('unknown user',    'agent',  'agent',  'agent_create', 'd3', NULL),
			('other workspace', 'agent',  'agent',  'agent_create', 'd4', NULL),
			('autopilot',       'agent',  'agent',  'autopilot',    'd1', NULL),
			('person assigned', 'agent',  'member', 'agent_create', 'd1', NULL),
			('person created',  'member', 'agent',  'agent_create', 'd1', NULL)
		) v(name, creator, assignee, origin, run, requester);
	`); err != nil {
		t.Fatal(err)
	}
	for run, want := range []int64{2, 0} {
		tag, err := conn.Exec(ctx, readMigrationFile(t, "864_issue_requester_backfill.up.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() != want {
			t.Fatalf("run %d changed %d issues, want %d", run+1, tag.RowsAffected(), want)
		}
	}
	var names string
	if err := conn.QueryRow(ctx, `SELECT string_agg(name || '=' || right(requester_user_id::text, 2), ',' ORDER BY name)
		FROM issue WHERE requester_user_id IS NOT NULL`).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if want := "filled delegated=a1,filled quick=a1,has requester=a2"; names != want {
		t.Fatalf("requesters = %s, want %s", names, want)
	}
}
