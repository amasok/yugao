package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// yugao agent say --thread and agent messages --thread (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 5 章): the same shape as post_message's and list_messages' thread; a
// thread with --path and --line is refused, and one not there is not found.
func TestAgentThreadFlags(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "t")
	var commented struct{ Thread struct{ ID string } }
	cliJSON(t, "", &commented, "thread", "comment", "--path", "a.go", "--line", "3", "--body", "ここ")
	th := commented.Thread.ID
	if !strings.HasPrefix(th, "th_") {
		t.Fatalf("thread comment gave %q", th)
	}
	run := func(args ...string) (string, error) {
		var out, errOut bytes.Buffer
		root := newRoot(&out, &errOut)
		root.SetArgs(args)
		err := root.Execute()
		return out.String(), err
	}
	var said struct {
		ChangeID string `json:"change_id"`
		Message  struct {
			ID, Thread, Path string
			Line             int
		}
	}
	cliJSON(t, "", &said, "agent", "say", "答え", "--thread", th)
	if said.Message.Thread != th || said.Message.Path != "a.go" || said.Message.Line != 3 || said.ChangeID != started.Change.ID {
		t.Errorf("say --thread = %+v", said)
	}
	if _, err := run("agent", "say", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("agent", "say", "x", "--thread", th, "--path", "a.go", "--line", "3"); err == nil {
		t.Error("--thread with --path and --line was taken")
	}
	if _, err := run("agent", "messages", "--thread", "th_01J0000000000000000000ZZZZ"); err == nil {
		t.Error("a thread not there was read")
	}
	var ms struct{ Messages []struct{ ID, Thread string } }
	cliJSON(t, "", &ms, "agent", "messages", "--thread", th)
	if len(ms.Messages) != 1 || ms.Messages[0].ID != said.Message.ID {
		t.Errorf("messages --thread = %+v", ms.Messages)
	}
	// The text form names the thread of each message.
	out, err := run("agent", "messages")
	if err != nil || !strings.Contains(out, th) {
		t.Errorf("text form: %v\n%s", err, out)
	}
	var all struct{ Messages []json.RawMessage }
	cliJSON(t, "", &all, "agent", "messages")
	if len(all.Messages) != 2 {
		t.Errorf("all messages = %d", len(all.Messages))
	}
}
