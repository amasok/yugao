package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// yugao agent wait [<change>] --lane narrows the wait (openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 3.1): it takes the change and the lane, refuses a change not there before
// waiting and a lane not of its form with exit code 2; agent finish takes --result release
// and refuses it without a note.
func TestAgentWaitNarrowed(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "one\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "t")

	run := func(args ...string) (string, error) {
		var out, errOut bytes.Buffer
		root := newRoot(&out, &errOut)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	for _, args := range [][]string{
		{"agent", "wait", started.Change.ID, "--lane", "prj-a", "--timeout", "1", "--json"},
		{"--lane", "prj-a", "agent", "wait", "--timeout", "1", "--json"},
	} {
		out, err := run(args...)
		if cli.ExitCode(err) != cli.ExitTimeout {
			t.Fatalf("%v: exit %d: %v", args, cli.ExitCode(err), err)
		}
		var res struct{ Status string }
		if json.Unmarshal([]byte(out), &res) != nil || res.Status != "timeout" {
			t.Errorf("%v: out = %s", args, out)
		}
	}
	if _, err := run("agent", "wait", "--lane", "-bad", "--timeout", "1"); cli.ExitCode(err) != 2 {
		t.Errorf("a lane not of its form: exit %d: %v", cli.ExitCode(err), err)
	}
	if _, err := run("agent", "wait", "pr:999", "--timeout", "600"); err == nil || cli.ExitCode(err) == cli.ExitTimeout {
		t.Errorf("a change not there: exit %d: %v", cli.ExitCode(err), err)
	}
	if _, err := run("agent", "wait", "a", "b", "--timeout", "1"); err == nil {
		t.Error("two changes were taken")
	}
	_, err := run("agent", "finish", "req_01J00000000000000000000000", "--result", "release")
	if err == nil || !strings.Contains(err.Error(), "note") {
		t.Errorf("release with no note: %v", err)
	}

	// A request queued on the change of lane prj-a (written as the store's file can be):
	// --lane prj-a returns it, --lane prj-b does not; taken and released, it is queued
	// again with released_by, and only a narrowed wait returns it.
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(r.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const id = "req_01J00000000000000000000001"
	if _, err := db.Exec(`UPDATE changes SET lane = 'prj-a' WHERE id = ?`, started.Change.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,'reply','n','[]','x','queued','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, id, started.Change.ID); err != nil {
		t.Fatal(err)
	}
	type wait struct {
		Status   string
		Requests []struct {
			ID         string
			ReleasedBy string `json:"released_by"`
		}
	}
	waitFor := func(args ...string) (wait, error) {
		out, err := run(append([]string{"agent", "wait", "--timeout", "1", "--json"}, args...)...)
		var w wait
		_ = json.Unmarshal([]byte(out), &w)
		return w, err
	}
	if w, err := waitFor("--lane", "prj-a"); err != nil || len(w.Requests) != 1 || w.Requests[0].ID != id {
		t.Errorf("--lane prj-a: %+v %v", w, err)
	}
	if w, err := waitFor("--lane", "prj-b"); cli.ExitCode(err) != cli.ExitTimeout || len(w.Requests) != 0 {
		t.Errorf("--lane prj-b: %+v %v", w, err)
	}
	if _, err := run("agent", "take", id, "--json"); err != nil {
		t.Fatal(err)
	}
	out, err := run("agent", "finish", id, "--result", "release", "--note", "担当外", "--json")
	if err != nil || !strings.Contains(out, `"state": "queued"`) || !strings.Contains(out, `"released_by": "agent:cli"`) {
		t.Errorf("release: %s %v", out, err)
	}
	if w, err := waitFor(); cli.ExitCode(err) != cli.ExitTimeout || len(w.Requests) != 0 {
		t.Errorf("a released request to a wait not narrowed: %+v %v", w, err)
	}
	if w, err := waitFor(started.Change.ID); err != nil || len(w.Requests) != 1 || w.Requests[0].ReleasedBy != "agent:cli" {
		t.Errorf("a released request to a narrowed wait: %+v %v", w, err)
	}
}
