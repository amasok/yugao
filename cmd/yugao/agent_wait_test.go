package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// yugao agent wait [<change>] --lane narrows the wait (openspec/changes/agent-watch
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
}
