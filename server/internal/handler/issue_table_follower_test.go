package handler

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestIssueTableGroupsAgentIssuesByFollower(t *testing.T) {
	projectID, _ := seedStatusCategoryFixture(t)
	ctx := context.Background()
	const (
		agentID     = "00000000-0000-4000-8000-00000000a001"
		otherAgent  = "00000000-0000-4000-8000-00000000a002"
		creatorID   = "00000000-0000-4000-8000-00000000b001"
		requesterID = "00000000-0000-4000-8000-00000000b002"
	)
	for title, set := range map[string]string{
		"cat-a": "assignee_type='agent', assignee_id='" + agentID + "', creator_id='" + creatorID + "'",
		"cat-b": "assignee_type='agent', assignee_id='" + agentID + "', creator_type='agent', creator_id='" + agentID + "', requester_user_id='" + requesterID + "'",
		"cat-c": "assignee_type='member', assignee_id='" + requesterID + "', creator_id='" + creatorID + "'",
		"cat-d": "assignee_type='agent', assignee_id='" + otherAgent + "', creator_type='agent', creator_id='" + otherAgent + "'",
	} {
		if _, err := testPool.Exec(ctx, "UPDATE issue SET "+set+" WHERE project_id=$1 AND title=$2", projectID, title); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO issue (workspace_id, title, status, priority, creator_type, creator_id, position, number, project_id)
		SELECT workspace_id, 'cat-e', 'todo', 'none', 'member', creator_id, 5, number + 100000, project_id
		FROM issue WHERE project_id=$1 AND title='cat-a'`, projectID); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"follower:member:" + creatorID:   {"cat-a"},
		"follower:member:" + requesterID: {"cat-b", "cat-c"},
		"follower:agent:" + otherAgent:   {"cat-d"},
		"follower:unassigned":            {"cat-e"},
	}
	query := statusCategoryQuery(projectID)
	spec := issueTableGroupSpec{Kind: "compound", Primary: "follower", Secondary: "status"}
	var groups issueTableGroupsResponse
	testutil.Call(t, testHandler.ListIssueTableGroups,
		newRequest(http.MethodPost, "/api/issues/table/groups", issueTableGroupsRequest{
			Query: query, Group: spec, Page: issueTablePageRequest{Limit: 100},
		})).Want(http.StatusOK).JSON(&groups)
	if len(groups.Groups) != len(want) {
		t.Fatalf("lanes = %+v, want %v", groups.Groups, want)
	}
	for _, lane := range groups.Groups {
		if lane.Value.Kind != "follower" || lane.Count != int64(len(want[lane.Key])) {
			t.Fatalf("lane %s: kind=%s count=%d, want %v", lane.Key, lane.Value.Kind, lane.Count, want[lane.Key])
		}
		var titles []string
		for _, cell := range lane.SecondaryGroups {
			if cell.Count == 0 {
				continue
			}
			var rows issueTableRowsResponse
			testutil.Call(t, testHandler.ListIssueTableRows,
				newRequest(http.MethodPost, "/api/issues/table/rows", issueTableRowsRequest{
					Query: query, Group: spec, GroupKey: &cell.Key, Page: issueTablePageRequest{Limit: 50},
				})).Want(http.StatusOK).JSON(&rows)
			if int64(len(rows.Rows)) != cell.Count {
				t.Fatalf("cell %s: rows=%d count=%d", cell.Key, len(rows.Rows), cell.Count)
			}
			for _, row := range rows.Rows {
				titles = append(titles, row.Issue.Title)
			}
		}
		slices.Sort(titles)
		if !slices.Equal(titles, want[lane.Key]) {
			t.Fatalf("lane %s = %v, want %v", lane.Key, titles, want[lane.Key])
		}
	}
}
