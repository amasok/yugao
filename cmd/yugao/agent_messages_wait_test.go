package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// yugao agent messages --wait waits for the user's message (openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 2.3): the time up is exit code 3 with status timeout and the cursor, the
// user's message ends it, --wait 0 is the read as it was, out of range is refused at once.
func TestAgentMessagesWait(t *testing.T) {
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

	if _, err := run("agent", "say", "the agent's own"); err != nil {
		t.Fatal(err)
	}
	// Empty of the user's: the time is up, exit 3, the cursor is the last message.
	m, out, err := read("--wait", "1")
	if cli.ExitCode(err) != cli.ExitTimeout || m.Status != "timeout" || !strings.HasPrefix(m.Cursor, "msg_") || len(m.Messages) != 0 {
		t.Fatalf("timeout: exit %d %v: %s", cli.ExitCode(err), err, out)
	}
	cursor := m.Cursor
	// The text form says the cursor in the error.
	if _, err := run("agent", "messages", "--wait", "1"); cli.ExitCode(err) != cli.ExitTimeout || !strings.Contains(err.Error(), cursor) {
		t.Errorf("text timeout: %v", err)
	}
	// Out of range and an after not there are refused at once (exit 1, as agent wait's
	// --timeout), not waited for.
	start := time.Now()
	for _, w := range []string{"-1", "601"} {
		if _, err := run("agent", "messages", "--wait", w); cli.ExitCode(err) != 1 || !strings.Contains(err.Error(), "--wait") {
			t.Errorf("--wait %s: exit %d: %v", w, cli.ExitCode(err), err)
		}
	}
	if _, err := run("agent", "messages", "--after", "msg_01J00000000000000000000000", "--wait", "600"); cli.ExitCode(err) != 1 || !strings.Contains(err.Error(), "--after") {
		t.Errorf("an after not there: exit %d: %v", cli.ExitCode(err), err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the refusals waited %v", d)
	}
	// --wait 0 is the read as it was: no status, no cursor.
	if _, out, err := read("--wait", "0"); err != nil || strings.Contains(out, `"status"`) || strings.Contains(out, `"cursor"`) {
		t.Errorf("--wait 0: %s %v", out, err)
	}

	// The user said something (written as the store's file can be): the wait from the
	// cursor returns it.
	db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(r.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const said = "msg_01J00000000000000000000009"
	if _, err := db.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES (?,?,'user:tui','say','ねえ','2031-05-05T12:00:00Z')`,
		said, started.Change.ID); err != nil {
		t.Fatal(err)
	}
	m, out, err = read("--after", cursor, "--wait", "5")
	if err != nil || m.Status != "said" || m.Cursor != said || len(m.Messages) != 1 || m.Messages[0].Body != "ねえ" {
		t.Errorf("said: %s %v", out, err)
	}
}
