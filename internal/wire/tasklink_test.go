package wire

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// The Asana task's link in the pull request's body (openspec/changes/archive/2026-12-05-asana-task-link
// design.md 7 章), end to end with the fake GitHub.

const taskGID = "1203455468597469"

func writeTask(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".asana.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// createdBody is the body of the one pull request made.
func (f *pubFixture) createdBody(t *testing.T) string {
	t.Helper()
	cs := f.pulls.Creates()
	if len(cs) != 1 {
		t.Fatalf("creates = %+v", cs)
	}
	return cs[0].Body
}

// The link is put at the end of the body, before the marker; the description is not
// changed.
func TestTaskLinkInTheBody(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"project": "p", "task": " `+taskGID+` "}`)
	p := f.prepare(t)
	link := "https://app.asana.com/0/0/" + taskGID
	if p.TaskLink != link || p.TaskNote != "" || p.TaskFrom != ".asana.json" || p.Body != "a.go の 2 行目" ||
		string(p.BodyWithTask) != "a.go の 2 行目\n\nAsana のタスク: "+link {
		t.Fatalf("preview = %+v", p)
	}
	in := approveInput(p)
	in.TaskLink = p.TaskLink
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	body := f.createdBody(t)
	if !strings.HasPrefix(body, "a.go の 2 行目\n\nAsana のタスク: "+link+"\n\n<!-- yugao:op=") {
		t.Errorf("body = %q", body)
	}
	if ov, err := f.s.Query.Overview(ctx, user, f.change); err != nil || ov.Body != "a.go の 2 行目" {
		t.Errorf("description = %q, %v", ov.Body, err)
	}
}

// Left out with t: no link.
func TestTaskLinkLeftOut(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "`+taskGID+`"}`)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if body := f.createdBody(t); strings.Contains(body, "app.asana.com") {
		t.Errorf("body = %q", body)
	}
}

// The .asana.json of the work tree the head is checked out in is read; the main work
// tree's is not, and nothing is read when the head is checked out nowhere.
func TestTaskLinkOfTheHeadsWorktree(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Switch("main")
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	if p := f.prepare(t); p.TaskLink != "" || p.TaskNote != "" {
		t.Errorf("checked out nowhere: %+v", p)
	}
	wt := filepath.Join(f.repo.Dir, ".worktrees", "feat-x")
	f.repo.Git("worktree", "add", "-q", wt, "feat/x")
	if p := f.prepare(t); p.TaskLink != "" || p.TaskNote != "" {
		t.Errorf("no file in the work tree: %+v", p)
	}
	writeTask(t, wt, `{"task": "222"}`)
	if p := f.prepare(t); p.TaskLink != "https://app.asana.com/0/0/222" || p.TaskFrom != ".worktrees/feat-x/.asana.json" {
		t.Errorf("work tree: %+v", p)
	}
}

// A file that may not be used says why, and the screen opens and approves all the same.
func TestTaskLinkUntrustedFile(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	outside := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(outside, []byte(`{"task": "1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.repo.Dir, ".asana.json")); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	if p.TaskLink != "" || !strings.HasPrefix(p.TaskNote, ".asana.json を読めません") {
		t.Errorf("link: %+v", p)
	}
	os.Remove(filepath.Join(f.repo.Dir, ".asana.json"))
	writeTask(t, f.repo.Dir, `{"task": "https://evil.example/x"}`)
	p = f.prepare(t)
	if p.TaskLink != "" || p.TaskNote != outbox.TaskBadGID.In(i18n.Ja) {
		t.Errorf("bad gid: %+v", p)
	}
	in := approveInput(p)
	in.TaskLink = "https://evil.example/x"
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
		t.Errorf("approve with a link not shown = %v", err)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
}

// The body has the task already: not put again.
func TestTaskLinkAlreadyInTheBody(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	body := "see https://app.asana.com/0/123/" + taskGID + "/f"
	if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	writeTask(t, f.repo.Dir, `{"task": "`+taskGID+`"}`)
	if p := f.prepare(t); p.TaskLink != "" || p.TaskNote != outbox.TaskInBody.In(i18n.Ja) {
		t.Errorf("preview = %+v", p)
	}
	writeTask(t, f.repo.Dir, `{"task": "`+taskGID[:5]+`"}`)
	if p := f.prepare(t); p.TaskLink == "" {
		t.Errorf("a part of the gid counted as the task: %+v", p)
	}
}

// The gid changed after the screen opened: nothing queued, ErrChanged.
func TestTaskLinkChangedAfterTheScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	p := f.prepare(t)
	writeTask(t, f.repo.Dir, `{"task": "222"}`)
	in := approveInput(p)
	in.TaskLink = p.TaskLink
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if ops := f.ops(t); len(ops) != 0 {
		t.Errorf("ops = %+v", ops)
	}
}

// After the approval, the file is not read again: the approved link is sent.
func TestTaskLinkApprovedIsSent(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	p := f.prepare(t)
	in := approveInput(p)
	in.TaskLink = p.TaskLink
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(f.repo.Dir, ".asana.json"))
	f.send(t)
	if body := f.createdBody(t); !strings.Contains(body, "Asana のタスク: https://app.asana.com/0/0/111\n\n<!-- yugao:op=") {
		t.Errorf("body = %q", body)
	}
}

// The approved link written over in the store: its signature does not match, held.
func TestTaskLinkRewrittenIsHeld(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	p := f.prepare(t)
	in := approveInput(p)
	in.TaskLink = p.TaskLink
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	db := f.rawDB(t)
	var id, payload string
	if err := db.QueryRow(`SELECT id, payload FROM outbox WHERE kind = 'create_pr'`).Scan(&id, &payload); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Fatal(err)
	}
	m["task_link"] = "https://app.asana.com/0/0/999"
	b, _ := json.Marshal(m)
	if _, err := db.Exec(`UPDATE outbox SET payload = ? WHERE id = ?`, string(b), id); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if len(f.pulls.Creates()) != 0 {
		t.Errorf("sent: %+v", f.pulls.Creates())
	}
	if s := f.states(t); !strings.Contains(s, "held") {
		t.Errorf("states = %s", s)
	}
}

// Left out, held, and approved again: still left out.
func TestTaskLinkLeftOutStaysOutWhenApprovedAgain(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	// The head moves on after the approval: held.
	f.repo.Write("a.go", "1\ntwo\nthree\n")
	f.repo.Commit("more")
	f.send(t)
	if s := f.states(t); !strings.Contains(s, "held") {
		t.Fatalf("states = %s", s)
	}
	p, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	if !p.TaskOff || p.TaskLink == "" {
		t.Errorf("approving again = %+v", p)
	}
	for _, c := range p.Changed {
		if c == "Asana のタスク" {
			t.Errorf("changed = %v", p.Changed)
		}
	}
}
