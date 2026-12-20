package handler

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestExternalIssueRun(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	parent := dbfx.Issue(t, "parent", nil)
	id := dbfx.Issue(t, "external run", testutil.Cols{"status": "todo", "parent_issue_id": parent})
	t.Cleanup(func() { dbfx.Exec(t, "DELETE FROM issue_external_run WHERE issue_id=$1", id) })
	now := time.Now().UnixMilli() - 5000
	step := externalStep{Order: 9, Kind: "test", Status: "completed", Start: now, End: now + 1000}
	p := externalReport{Key: fmt.Sprintf("%x", sha256.Sum256([]byte(id))), Workspace: testWorkspaceID, Member: testUserID, Agent: "Codex", Start: now, Status: "running", Steps: []externalStep{step}}
	send := func(payload any, code int) {
		req := withURLParam(newRequest("POST", "/api/issues/"+id+"/t3-runs", payload), "id", id)
		testutil.Call(t, testHandler.ExternalIssueRun, req).Want(code)
	}
	reqBinding := withURLParam(newRequest("GET", "/api/issues/"+id+"/t3-runs", nil), "id", id)
	var binding map[string]any
	testutil.Call(t, testHandler.ExternalIssueRun, reqBinding).Want(200).JSON(&binding)
	if binding["issue"] != id || binding["member"] != testUserID || binding["version"] != float64(1) {
		t.Fatalf("wrong binding %v", binding)
	}
	future := p
	future.Start = now + 600000
	future.Steps = nil
	send(future, http.StatusTooEarly)
	send(p, 204)
	send(p, 204)
	dbfx.Exec(t, "UPDATE issue_external_run SET reported_at=now()-interval '6 minutes' WHERE issue_id=$1", id)
	parentRuns := runsRequest(t, parent, "scope=subtree&external=t3")
	if len(parentRuns) != 1 || parentRuns[0].IssueID != id || parentRuns[0].IssueIdentifier == "" || parentRuns[0].External == nil || !parentRuns[0].External.Offline {
		t.Fatalf("missing offline descendant %v", parentRuns)
	}
	if len(runsRequest(t, parent, "external=t3")) != 0 {
		t.Fatal("child appeared on parent timeline")
	}
	p.Steps[0].Revision = "deadbee"
	send(p, 400)
	p.Steps[0].Kind = "commit"
	p.Steps[0].Revision = "private branch"
	send(p, 400)
	p.Steps[0].Revision = ""
	p.Steps[0].Kind = "private command"
	send(p, 400)
	p.Steps[0].Kind = "edit"
	send(p, 409)
	p.Steps[0].Order = 3
	p.Member = id
	send(p, 403)
	p.Member = testUserID
	send(p, 204)
	p.End = now + 2000
	p.Status = "completed"
	send(p, 204)
	send(p, 204)
	p.Status = "failed"
	send(p, 409)
	list := func(query string) []AgentTaskResponse {
		var tasks []AgentTaskResponse
		req := withURLParam(newRequest("GET", "/api/issues/"+id+"/task-runs"+query, nil), "id", id)
		testutil.Call(t, testHandler.ListTasksByIssue, req).Want(200).JSON(&tasks)
		return tasks
	}
	if len(list("")) != 0 || len(list("?external=t3&active=true")) != 0 {
		t.Fatal("execution leaked into scheduled tasks")
	}
	tasks := list("?external=t3&view=timeline")
	if len(tasks) != 1 || tasks[0].External == nil || tasks[0].External.MemberID != testUserID || tasks[0].Status != "completed" || tasks[0].External.Offline {
		t.Fatalf("unexpected history: %+v", tasks)
	}
	task := tasks[0].ID
	req := withURLParam(newRequest("GET", "/api/tasks/"+task+"/messages", nil), "taskId", task)
	req = req.WithContext(middleware.SetMemberContext(req.Context(), testWorkspaceID, db.Member{}))
	var messages []protocol.TaskMessagePayload
	testutil.Call(t, testHandler.ListTaskMessagesByUser, req).Want(http.StatusOK).JSON(&messages)
	if len(messages) != 5 || messages[1].Tool != "Edit files" || messages[3].Tool != "Test" {
		t.Fatalf("unexpected messages: %+v", messages)
	}
}

func TestExternalIssueRunLimits(t *testing.T) {
	now := time.Now()
	report := externalReport{Key: fmt.Sprintf("%064d", 1), Start: now.UnixMilli(), Agent: "Codex", Status: "running"}
	if !report.valid(now) {
		t.Fatal("valid report rejected")
	}
	report.Start = now.Add(6 * time.Minute).UnixMilli()
	if !report.tooEarly(now) || report.tooEarly(now.Add(2*time.Minute)) {
		t.Fatal("expected retryable future report")
	}
	report.Start = now.AddDate(0, -2, 0).UnixMilli()
	if report.valid(now) {
		t.Fatal("expired report accepted")
	}
	steps := make([]externalStep, 2048)
	for i := range steps {
		steps[i].Order = i
	}
	if _, ok := mergeExternalSteps(steps, steps[:1]); !ok {
		t.Fatal("duplicate exceeds step limit")
	}
	if _, ok := mergeExternalSteps(steps, []externalStep{{Order: 2048}}); ok {
		t.Fatal("accepted excess steps")
	}
}
