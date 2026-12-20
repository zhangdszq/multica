package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/service"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type externalSource struct {
	Offline  bool   `json:"offline,omitempty"`
	Agent    string `json:"agent"`
	MemberID string `json:"member_id"`
}

type externalStep struct {
	Revision string `json:"revision,omitempty"`
	Order    int    `json:"order"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
}

type externalReport struct {
	Project   string         `json:"project"`
	Workspace string         `json:"workspace"`
	Member    string         `json:"member"`
	Key       string         `json:"key"`
	Agent     string         `json:"agent"`
	Status    string         `json:"status"`
	Start     int64          `json:"start"`
	End       int64          `json:"end"`
	Steps     []externalStep `json:"steps"`
}

var revisionPattern = regexp.MustCompile("^[0-9a-f]{7,12}$")
var externalKey = regexp.MustCompile("^[0-9a-f]{64}$")
var stepLabels = map[string]string{
	"search": "Search", "edit": "Edit files", "command": "Command", "test": "Test", "commit": "Git commit", "build": "Build",
}

func (p externalReport) tooEarly(now time.Time) bool {
	latest := now.Add(5 * time.Minute).UnixMilli()
	return p.Start > latest || p.End > latest || slices.ContainsFunc(p.Steps, func(s externalStep) bool { return s.End > latest })
}

func (p externalReport) valid(now time.Time) bool {
	if !externalKey.MatchString(p.Key) || !slices.Contains([]string{"Codex", "Claude Code", "Cursor", "Grok", "OpenCode", "Antigravity", "Kiro", "Pi", "Muse", "fx", "Replay", "Agent"}, p.Agent) ||
		!slices.Contains([]string{"running", "completed", "failed", "cancelled"}, p.Status) || len(p.Steps) > 128 {
		return false
	}
	if p.Start < now.AddDate(0, -1, 0).UnixMilli() || (p.Status == "running") != (p.End == 0) || p.End != 0 && p.End < p.Start {
		return false
	}
	for _, s := range p.Steps {
		if s.Revision != "" && (s.Kind != "commit" || s.Status != "completed" || !revisionPattern.MatchString(s.Revision)) {
			return false
		}
		if s.Order < 0 || s.Order > 1000000000000 || stepLabels[s.Kind] == "" || !slices.Contains([]string{"completed", "failed", "cancelled"}, s.Status) ||
			s.Start < p.Start || s.End < s.Start || p.End != 0 && s.End > p.End {
			return false
		}
	}
	return true
}

func (h *Handler) ExternalIssueRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	workspace, id := uuidToString(issue.WorkspaceID), uuidToString(issue.ID)
	member, ok := h.requireWorkspaceRole(w, r, workspace, "issue not found", "owner", "admin", "member")
	if !ok {
		return
	}
	user := uuidToString(member.UserID)
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"version": 1, "workspace": workspace, "issue": id, "member": user, "project": uuidToString(issue.ProjectID)})
		return
	}
	var p externalReport
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	decoder.DisallowUnknownFields()
	now := time.Now()
	if decoder.Decode(&p) != nil || decoder.Decode(new(any)) != io.EOF || !p.valid(now) {
		writeError(w, 400, "invalid execution report")
		return
	}
	if p.Project != uuidToString(issue.ProjectID) || p.Member != user || p.Workspace != workspace || chi.URLParam(r, "id") != id {
		writeError(w, 403, "execution binding changed")
		return
	}
	if p.tooEarly(now) {
		writeError(w, http.StatusTooEarly, "execution timestamp ahead of server clock")
		return
	}
	fail := func() { writeError(w, 500, "failed to save execution") }
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	if _, err = q.LockIssueForWrite(ctx, db.LockIssueForWriteParams{ID: issue.ID, WorkspaceID: issue.WorkspaceID}); err != nil {
		fail()
		return
	}
	current, err := q.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: issue.ID, WorkspaceID: issue.WorkspaceID})
	if err != nil || current.ProjectID != issue.ProjectID {
		writeError(w, 409, "issue changed")
		return
	}
	start := pgtype.Timestamptz{Time: time.UnixMilli(p.Start), Valid: true}
	err = q.CreateExternalRun(ctx, db.CreateExternalRunParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID, MemberID: member.UserID, SourceKey: p.Key, Agent: p.Agent, StartedAt: start})
	if err != nil {
		fail()
		return
	}
	run, err := q.LockExternalRun(ctx, db.LockExternalRunParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID, MemberID: member.UserID, SourceKey: p.Key})
	if isNotFound(err) {
		writeError(w, 409, "execution binding changed")
		return
	}
	if err != nil {
		fail()
		return
	}
	if run.Agent != p.Agent || run.StartedAt.Time.UnixMilli() != p.Start {
		writeError(w, 409, "execution changed")
		return
	}
	var steps []externalStep
	if json.Unmarshal(run.Steps, &steps) != nil {
		fail()
		return
	}
	merged, ok := mergeExternalSteps(steps, p.Steps)
	if !ok {
		writeError(w, 409, "conflicting execution steps")
		return
	}
	if run.Status != "running" {
		if run.Status != p.Status || run.CompletedAt.Time.UnixMilli() != p.End || len(merged) != len(steps) {
			writeError(w, 409, "execution already finished")
			return
		}
		w.WriteHeader(204)
		return
	}
	for _, step := range merged {
		if p.End != 0 && step.End > p.End {
			writeError(w, 409, "execution time changed")
			return
		}
	}
	data, _ := json.Marshal(merged)
	end := pgtype.Timestamptz{Time: time.UnixMilli(p.End), Valid: p.End != 0}
	err = q.UpdateExternalRun(ctx, db.UpdateExternalRunParams{ID: run.ID, Steps: data, CompletedAt: end, Status: p.Status})
	if err != nil || tx.Commit(ctx) != nil {
		fail()
		return
	}
	// Realtime carries only an invalidation. Readers re-authorize against the issue.
	if h.Bus != nil && (len(steps) != len(merged) || run.Status != p.Status || len(steps) == 0 || time.Since(run.ReportedAt.Time) > externalTimeout) {
		h.Bus.Publish(events.Event{Type: "external_run:updated", WorkspaceID: workspace, IssueProjectKnown: true, IssueProjectID: uuidToString(issue.ProjectID), ActorType: "member", ActorID: user,
			Payload: map[string]string{"issue_id": id, "task_id": uuidToString(run.ID)}})
	}
	w.WriteHeader(204)
}

func mergeExternalSteps(saved, incoming []externalStep) ([]externalStep, bool) {
	byOrder := make(map[int]externalStep, len(saved))
	for _, s := range saved {
		byOrder[s.Order] = s
	}
	for _, s := range incoming {
		if prev, ok := byOrder[s.Order]; ok {
			if prev != s {
				return nil, false
			}
			continue
		}
		byOrder[s.Order] = s
		saved = append(saved, s)
	}
	if len(saved) > 2048 {
		return nil, false
	}
	slices.SortFunc(saved, func(a, b externalStep) int { return a.Order - b.Order })
	return saved, true
}

const externalTimeout = 5 * time.Minute

func (h *Handler) appendExternalRuns(w http.ResponseWriter, r *http.Request, issue db.Issue, resp []AgentTaskResponse) ([]AgentTaskResponse, bool) {
	workspace := uuidToString(issue.WorkspaceID)
	member, ok := h.requireWorkspaceMember(w, r, workspace, "issue not found")
	if !ok {
		return nil, false
	}
	if !roleAllowed(member.Role, "member", "admin", "owner") {
		return resp, true
	}
	includeChildren := r.URL.Query().Get("scope") == "subtree"
	hidden, err := h.hiddenProjects(r, workspace)
	if err != nil {
		writeError(w, 500, "failed to check project access")
		return nil, false
	}
	rows, err := h.Queries.ListExternalRuns(r.Context(), db.ListExternalRunsParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID, IncludeChildren: includeChildren})
	if err != nil {
		writeError(w, 500, "failed to load executions")
		return nil, false
	}
	native := len(resp)
	for _, row := range rows {
		if !hidden.CanSeeProject(row.ProjectID) {
			continue
		}
		var identifier, title string
		if includeChildren {
			identifier = service.IssueIdentifier(row.IssuePrefix, row.IssueNumber)
			title = row.IssueTitle
		}
		// A closed desktop cannot report a stop. Expire its display lease without
		// preventing a delayed, authoritative final report from catching up.
		offline := row.Status == "running" && time.Since(row.ReportedAt.Time) > externalTimeout
		if offline {
			row.Status = "cancelled"
			row.CompletedAt = row.ReportedAt
		}
		resp = append(resp, AgentTaskResponse{ID: uuidToString(row.ID), IssueID: uuidToString(row.IssueID), IssueIdentifier: identifier, IssueTitle: title, WorkspaceID: workspace, Kind: "external",
			External: &externalSource{Offline: offline, Agent: row.Agent, MemberID: uuidToString(row.MemberID)}, Status: row.Status, CreatedAt: timestampToString(row.StartedAt),
			StartedAt: timestampToNanoPtr(row.StartedAt), CompletedAt: timestampToNanoPtr(row.CompletedAt)})
	}
	if native > 0 && len(resp) > native {
		slices.SortStableFunc(resp, func(a, b AgentTaskResponse) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
	}
	return resp, true
}

func (h *Handler) listExternalMessages(w http.ResponseWriter, r *http.Request, id pgtype.UUID) {
	workspace := ctxWorkspaceID(r.Context())
	member, ok := h.requireWorkspaceRole(w, r, workspace, "task not found", "owner", "admin", "member")
	if !ok {
		return
	}
	run, err := h.Queries.GetExternalRun(r.Context(), db.GetExternalRunParams{ID: id, WorkspaceID: member.WorkspaceID})
	if isNotFound(err) {
		writeError(w, 404, "task not found")
		return
	}
	if err != nil {
		writeError(w, 500, "failed to load execution")
		return
	}
	issue := uuidToString(run.IssueID)
	if _, ok := h.loadIssueForUser(w, r, issue); !ok {
		return
	}
	since := -1
	if raw := r.URL.Query().Get("since"); raw != "" {
		since, err = strconv.Atoi(raw)
		if err != nil {
			writeError(w, 400, "invalid since parameter")
			return
		}
	}
	// Parallel steps can finish out of order. Until sealed, a high-water
	// cursor can skip late steps. Native readers always fetch the full snapshot.
	if run.Status == "running" && since > 1 {
		writeError(w, http.StatusConflict, "read live external executions without a cursor")
		return
	}
	var steps []externalStep
	if json.Unmarshal(run.Steps, &steps) != nil {
		writeError(w, 500, "failed to load execution")
		return
	}
	messages := make([]protocol.TaskMessagePayload, 0, len(steps)*2+1)
	add := func(m protocol.TaskMessagePayload) {
		if m.Seq > since {
			m.IssueID = issue
			m.TaskID = uuidToString(id)
			messages = append(messages, m)
		}
	}
	add(protocol.TaskMessagePayload{Seq: 1, Type: "text", Content: "T3 · " + run.Agent, CreatedAt: timestampToString(run.StartedAt)})
	for _, step := range steps {
		seq := step.Order*2 + 2
		call := strconv.Itoa(seq)
		tool := stepLabels[step.Kind]
		if step.Revision != "" {
			tool += " " + step.Revision
		}
		add(protocol.TaskMessagePayload{Seq: seq, CallID: call, Type: "tool_use", Tool: tool, CreatedAt: time.UnixMilli(step.Start).UTC().Format(time.RFC3339Nano)})
		add(protocol.TaskMessagePayload{Seq: seq + 1, CallID: call, Type: "tool_result", Tool: tool, Output: fmt.Sprintf("%s · %d ms", step.Status, step.End-step.Start), CreatedAt: time.UnixMilli(step.End).UTC().Format(time.RFC3339Nano)})
	}
	writeJSON(w, 200, messages)
}
