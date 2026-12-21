package mcpserver

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// Attacks on wait_for_request's change and lane and on release (openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 3.4・4.5, #242): the face chosen by the change with [mcp] repos, the lane's
// form, and control characters of who released and why.

const reqW = "req_01J00000000000000000000091"

// seedWeb writes a queued request of change into acme/web's store.
func (f *reposFix) seedWeb(t *testing.T, id, change string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(f.web.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,'reply','n','[]','x','queued','user:tui','2031-05-05T12:00:00.000000000Z','2031-05-05T12:00:00.000000000Z')`, id, change); err != nil {
		t.Fatal(err)
	}
}

// With [mcp] repos, the change names the repository: the home repository's wait does not
// see acme/web's request, and a change of another repository is refused, not waited for.
func TestReposAttackWaitChangeFace(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	f.seedWeb(t, reqW, f.webID)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var w readmodel.RequestWait
	mustCall(t, cs, "wait_for_request", map[string]any{"repo": "acme/web", "change": f.webID, "timeout_sec": 1}, &w)
	if len(w.Requests) != 1 || w.Requests[0].ID != reqW {
		t.Errorf("repo + change: %+v", w)
	}
	mustCall(t, cs, "wait_for_request", map[string]any{"repo": "acme/web", "timeout_sec": 1, "lane": "prj-x"}, &w)
	if len(w.Requests) != 0 {
		t.Errorf("a lane the change has not: %+v", w)
	}
	// acme/api (the home) has no such change: refused at once with a long timeout.
	for name, args := range map[string]map[string]any{
		"home repo, web's change": {"repo": "acme/api", "change": f.webID, "timeout_sec": 600},
		"no repo, web's change":   {"change": f.webID, "timeout_sec": 600},
		"web, a change not there": {"repo": "acme/web", "change": "pr:999", "timeout_sec": 600},
	} {
		if res := call(t, cs, "wait_for_request", args, nil); !res.IsError {
			t.Errorf("%s was taken", name)
		}
	}
	// The home's wait is not woken by web's request.
	mustCall(t, cs, "wait_for_request", map[string]any{"repo": "acme/api", "timeout_sec": 1}, &w)
	if len(w.Requests) != 0 {
		t.Errorf("acme/api woke for acme/web's request: %+v", w)
	}
	// A repo not allowed is refused.
	if res := call(t, cs, "wait_for_request", map[string]any{"repo": "acme/other", "change": f.webID, "timeout_sec": 600}, nil); !res.IsError {
		t.Error("a repo not allowed")
	}
}

// The lane's form is checked before the wait, and the server's own lane never narrows.
func TestRequestMCPAttackLaneForm(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "n")
	for _, l := range []string{"-bad", "a b", "a\x1b[31m", strings.Repeat("a", 300), "ＡＢ", "a\nb"} {
		if res := call(t, f.cs, "wait_for_request", map[string]any{"lane": l, "timeout_sec": 600}, nil); !res.IsError {
			t.Errorf("lane %q was taken", l)
		}
	}
	for _, c := range []string{"nope", "pr:0", "\x1b[31m", strings.Repeat("x", 5000)} {
		if res := call(t, f.cs, "wait_for_request", map[string]any{"change": c, "timeout_sec": 600}, nil); !res.IsError {
			t.Errorf("change %q was taken", c)
		}
	}
}

// Control characters in the writer that released and in the note do not reach the agent.
func TestRequestMCPAttackReleaseTermsafe(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	change := f.start(t)
	f.seedRequest(t, reqA, change, "reply", "queued", "[]", "n")
	mustCall(t, f.cs, "take_request", map[string]any{"request": reqA}, nil)
	res := call(t, f.cs, "finish_request", map[string]any{"request": reqA, "result": "release", "note": "\x1b[2Jwipe‮\x07 担当外"}, nil)
	if res.IsError {
		return // refusing such a note is fine
	}
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(f.repo.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE agent_requests SET taken_by = 'agent:mcp:'||char(27)||'[31mevil'||char(7) WHERE id = ?`, reqA); err != nil {
		t.Fatal(err)
	}
	var w readmodel.RequestWait
	mustCall(t, f.cs, "wait_for_request", map[string]any{"change": change, "timeout_sec": 1}, &w)
	if len(w.Requests) != 1 {
		t.Fatalf("%+v", w)
	}
	r := w.Requests[0]
	for _, s := range []string{r.ReleasedBy.String(), r.ResultNote.String()} {
		if strings.ContainsAny(s, "\x1b\x07‮") {
			t.Errorf("not clean: %q", s)
		}
	}
	if r.TakenBy != "" || r.ReleasedBy == "" {
		t.Errorf("taken_by %q released_by %q", r.TakenBy.String(), r.ReleasedBy.String())
	}
}
