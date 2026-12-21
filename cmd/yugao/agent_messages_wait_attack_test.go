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

// --wait's edges: 1 is the least that waits, start reads from the beginning, a user's
// message said before the call is returned at once from start but not from now.
func TestAgentMessagesWaitAttackEdges(t *testing.T) {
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
	type msgs struct {
		Status   string
		Cursor   string
		Messages []struct{ ID, Body string }
	}
	read := func(args ...string) (msgs, string, error) {
		out, err := run(append([]string{"agent", "messages", "--json"}, args...)...)
		var m msgs
		_ = json.Unmarshal([]byte(out), &m)
		return m, out, err
	}
	// An empty conversation: the cursor is start.
	m, out, err := read("--wait", "1")
	if cli.ExitCode(err) != cli.ExitTimeout || m.Status != "timeout" || m.Cursor != "start" {
		t.Fatalf("empty: exit %d: %s", cli.ExitCode(err), out)
	}
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(r.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const said = "msg_01J00000000000000000000008"
	if _, err := db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES (?,?,'user:web','request','q','2031-05-05T12:00:00Z')`,
		said, started.Change.ID); err != nil {
		t.Fatal(err)
	}
	// From now: what was said before is not returned.
	m, out, err = read("--wait", "1")
	if cli.ExitCode(err) != cli.ExitTimeout || m.Cursor != said || len(m.Messages) != 0 {
		t.Fatalf("from now: exit %d: %s", cli.ExitCode(err), out)
	}
	// From the start: returned at once, exit 0.
	m, out, err = read("--after", "start", "--wait", "1")
	if err != nil || m.Status != "said" || m.Cursor != said || len(m.Messages) != 1 {
		t.Fatalf("start: %s %v", out, err)
	}
	// "START" and a non-id are refused, not waited for.
	for _, a := range []string{"START", "x", "msg_"} {
		if _, err := run("agent", "messages", "--after", a, "--wait", "600"); cli.ExitCode(err) != 1 || !strings.Contains(err.Error(), "--after") {
			t.Errorf("--after %q: exit %d %v", a, cli.ExitCode(err), err)
		}
	}
	for _, w := range []string{"abc", "1.5", "", "9999999999999999999"} {
		if _, err := run("agent", "messages", "--wait", w); err == nil || cli.ExitCode(err) == cli.ExitTimeout {
			t.Errorf("--wait %q: %v", w, err)
		}
	}
}
