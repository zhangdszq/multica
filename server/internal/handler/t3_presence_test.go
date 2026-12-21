package handler

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestT3Presence(t *testing.T) {
	f := newPrivateProjectFixture(t)
	post := func(member, session, status string, code int) {
		p := map[string]string{"workspace": testWorkspaceID, "member": member, "project": f.projectID, "session": session, "status": status}
		req := withURLParam(asUser(newRequest("POST", "/api/issues/"+f.secretIssue+"/t3-presence", p), f.insider), "id", f.secretIssue)
		testutil.Call(t, testHandler.SetT3Presence, req).Want(code)
	}
	check := func(viewer, want string) {
		t.Helper()
		var list []t3Activity
		testutil.Call(t, testHandler.ListT3Presence, asUser(newRequest("GET", "/api/issues/t3-presence", nil), viewer)).Want(200).JSON(&list)
		got := ""
		for _, entry := range list {
			if entry.Issue == f.secretIssue {
				if got != "" || entry.Member != f.insider || entry.Identifier == "" {
					t.Fatalf("unexpected member or duplicate: %+v", entry)
				}
				got = entry.Status
			}
		}
		if got != want {
			t.Fatalf("want %q got %q", want, got)
		}
	}
	first, second := uuid.NewString(), uuid.NewString()
	post(f.outsider, first, "running", 403)
	post(f.insider, first, "chat", 400)
	extra := map[string]string{"workspace": testWorkspaceID, "member": f.insider, "project": f.projectID, "session": first, "status": "running", "prompt": "private"}
	req := withURLParam(asUser(newRequest("POST", "/api/issues/"+f.secretIssue+"/t3-presence", extra), f.insider), "id", f.secretIssue)
	testutil.Call(t, testHandler.SetT3Presence, req).Want(400)
	check(f.insider, "")
	post(f.insider, first, "waiting", 204)
	check(f.insider, "waiting")
	post(f.insider, second, "running", 204)
	check(f.insider, "running")
	check(f.outsider, "")
	post(f.insider, second, "idle", 204)
	check(f.insider, "waiting")
	post(f.insider, first, "idle", 204)
	check(f.insider, "")
	post(f.insider, first, "running", 204)
	dbfx.Exec(t, "UPDATE issue SET project_id=NULL WHERE id=$1", f.secretIssue)
	check(f.insider, "")
	post(f.insider, first, "running", 403)
}

func TestT3PresenceLeaseExpiry(t *testing.T) {
	s := NewT3PresenceStore(nil)
	now := time.Now()
	l := t3Lease{Issue: "issue", Member: "member", Session: "session"}
	for _, tc := range []struct {
		at    int
		renew bool
		want  int
	}{{0, true, 1}, {30, true, 1}, {90, false, 1}, {120, false, 0}} {
		at := now.Add(time.Duration(tc.at) * time.Second)
		if tc.renew {
			if err := s.update(t.Context(), "workspace", l, "running", at); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.active(t.Context(), "workspace", at)
		if err != nil || len(got) != tc.want {
			t.Fatalf("after %d seconds: %v, %v", tc.at, got, err)
		}
	}
}
