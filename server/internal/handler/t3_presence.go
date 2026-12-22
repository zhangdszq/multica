package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/redis/go-redis/v9"
)

const t3TTL = 90 * time.Second

// Each observing window owns a random lease. Never store a T3 thread ID,
// prompt, tool event or transcript, or turn presence into an issue activity.
type t3Lease struct {
	Issue   string `json:"issue"`
	Project string `json:"project"`
	Member  string `json:"member"`
	Session string `json:"session"`
}

type T3PresenceStore struct {
	redis redis.UniversalClient
	mu    sync.Mutex
	local map[string]map[t3Lease]t3Beat
}

type t3Beat struct {
	status  string
	expires time.Time
}

func NewT3PresenceStore(client redis.UniversalClient) *T3PresenceStore {
	return &T3PresenceStore{redis: client, local: make(map[string]map[t3Lease]t3Beat)}
}

func (s *T3PresenceStore) update(ctx context.Context, workspace string, lease t3Lease, status string, now time.Time) error {
	if s.redis != nil {
		key := "multica:t3-presence:" + workspace
		data, _ := json.Marshal(lease)
		_, err := s.redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
			pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(now.UnixMilli(), 10))
			pipe.ZRem(ctx, key, "running"+string(data), "waiting"+string(data))
			if status != "idle" {
				pipe.ZAdd(ctx, key, redis.Z{Score: float64(now.Add(t3TTL).UnixMilli()), Member: status + string(data)})
				pipe.ZRemRangeByRank(ctx, key, 0, -4097)
				pipe.Expire(ctx, key, t3TTL)
			}
			return nil
		})
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.local[workspace]
	if status == "idle" {
		delete(entries, lease)
		if len(entries) == 0 {
			delete(s.local, workspace)
		}
		return nil
	}
	if entries == nil {
		entries = make(map[t3Lease]t3Beat)
		s.local[workspace] = entries
	}
	if _, exists := entries[lease]; !exists && len(entries) >= 4096 {
		return nil
	}
	beat := t3Beat{status, now.Add(t3TTL)}
	entries[lease] = beat
	time.AfterFunc(t3TTL, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.local[workspace][lease] == beat {
			delete(s.local[workspace], lease)
			if len(s.local[workspace]) == 0 {
				delete(s.local, workspace)
			}
		}
	})
	return nil
}

type t3Activity struct {
	Issue      string `json:"issue"`
	Project    string `json:"project"`
	Member     string `json:"member"`
	Status     string `json:"status"`
	Identifier string `json:"identifier,omitempty"`
	Title      string `json:"title,omitempty"`
}

func (s *T3PresenceStore) active(ctx context.Context, workspace string, now time.Time) ([]t3Activity, error) {
	// One active session takes precedence over another waiting for approval.
	byMember := make(map[t3Lease]string)
	add := func(lease t3Lease, status string) {
		lease.Session = ""
		if byMember[lease] != "running" {
			byMember[lease] = status
		}
	}
	if s.redis != nil {
		items, err := s.redis.ZRangeByScore(ctx, "multica:t3-presence:"+workspace, &redis.ZRangeBy{Min: "(" + strconv.FormatInt(now.UnixMilli(), 10), Max: "+inf"}).Result()
		if err != nil {
			return nil, err
		}
		for _, v := range items {
			var lease t3Lease
			if len(v) > 7 && (v[:7] == "running" || v[:7] == "waiting") && json.Unmarshal([]byte(v[7:]), &lease) == nil {
				add(lease, v[:7])
			}
		}
	} else {
		s.mu.Lock()
		for lease, beat := range s.local[workspace] {
			if beat.expires.After(now) {
				add(lease, beat.status)
			}
		}
		s.mu.Unlock()
	}
	result := make([]t3Activity, 0, len(byMember))
	for l, status := range byMember {
		result = append(result, t3Activity{Issue: l.Issue, Project: l.Project, Member: l.Member, Status: status})
	}
	return result, nil
}

func (h *Handler) SetT3Presence(w http.ResponseWriter, r *http.Request) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	workspace := uuidToString(issue.WorkspaceID)
	member, ok := h.requireWorkspaceRole(w, r, workspace, "issue not found", "owner", "admin", "member")
	if !ok {
		return
	}
	var p struct {
		Workspace string `json:"workspace"`
		Member    string `json:"member"`
		Project   string `json:"project"`
		Session   string `json:"session"`
		Status    string `json:"status"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || (p.Status != "running" && p.Status != "waiting" && p.Status != "idle") {
		writeError(w, 400, "invalid presence")
		return
	}
	session, ok := parseUUIDOrBadRequest(w, p.Session, "session")
	if !ok {
		return
	}
	lease := t3Lease{uuidToString(issue.ID), uuidToString(issue.ProjectID), uuidToString(member.UserID), uuidToString(session)}
	if p.Workspace != workspace || p.Member != lease.Member || p.Project != lease.Project || chi.URLParam(r, "id") != lease.Issue {
		writeError(w, 403, "presence binding changed")
		return
	}
	if err := h.T3Presence.update(r.Context(), workspace, lease, p.Status, time.Now()); err != nil {
		writeError(w, 503, "presence unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListT3Presence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	workspace := h.resolveWorkspaceID(r)
	member, ok := h.requireWorkspaceRole(w, r, workspace, "workspace not found", "owner", "admin", "member")
	if !ok {
		return
	}
	active, err := h.T3Presence.active(r.Context(), workspace, time.Now())
	if err != nil {
		writeError(w, 503, "presence unavailable")
		return
	}
	if len(active) == 0 {
		writeJSON(w, 200, active)
		return
	}
	hidden, ok := h.requestHiddenProjects(w, r, workspace)
	if !ok {
		return
	}
	// Recheck the current project and membership on every read, including
	// moves and deletions that happened between two heartbeats.
	data, _ := json.Marshal(active)
	rows, err := h.DB.Query(r.Context(), `
 SELECT i.id::text,i.project_id,a.member::text,a.status,w.issue_prefix,i.number,i.title
 FROM jsonb_to_recordset($2::jsonb) AS a(issue uuid,project text,member uuid,status text)
 JOIN issue i ON i.id=a.issue AND i.workspace_id=$1 AND coalesce(i.project_id::text,'')=a.project
 JOIN workspace w ON w.id=i.workspace_id
 JOIN member m ON m.workspace_id=i.workspace_id AND m.user_id=a.member AND m.role IN ('owner','admin','member')
 ORDER BY i.number, a.member`, member.WorkspaceID, data)
	if err != nil {
		writeError(w, 500, "cannot read presence")
		return
	}
	defer rows.Close()
	visible := make([]t3Activity, 0, len(active))
	for rows.Next() {
		var a t3Activity
		var project pgtype.UUID
		var prefix string
		var number int32
		if rows.Scan(&a.Issue, &project, &a.Member, &a.Status, &prefix, &number, &a.Title) != nil {
			writeError(w, 500, "cannot read presence")
			return
		}
		if hidden.CanSeeProject(project) {
			a.Project = uuidToString(project)
			a.Identifier = service.IssueIdentifier(prefix, number)
			visible = append(visible, a)
		}
	}
	if rows.Err() != nil {
		writeError(w, 500, "cannot read presence")
		return
	}
	writeJSON(w, 200, visible)
}
