package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// cliJSON runs the command in the current directory and decodes its JSON output.
func cliJSON(t *testing.T, stdin string, v any, args ...string) {
	t.Helper()
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(append(args, "--json"))
	if err := root.Execute(); err != nil {
		t.Fatalf("yugao %s: %v\n%s", strings.Join(args, " "), err, errOut.String())
	}
	if err := json.Unmarshal(out.Bytes(), v); err != nil {
		t.Fatalf("yugao %s: %v\n%s", strings.Join(args, " "), err, out.String())
	}
}

// The first flow with the CLI for the agent's part, and the use cases as the TUI calls
// them (user:tui) for the user's: start → comment → hand off → reply → request → resolve
// (stages.md 1-1). The CLI writes as agent:cli whatever the environment says.
func TestCLIFlow(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	t.Setenv("CLAUDECODE", "")
	os.Unsetenv("CLAUDECODE")

	var started struct {
		Change struct {
			ID, Head, Turn string
		}
		NextAction string `json:"next_action"`
	}
	cliJSON(t, "", &started, "review", "start", "--title", "三を漢字に")
	if started.Change.Head != "feat/x" || started.Change.Turn != "user" || started.NextAction == "" {
		t.Fatalf("start = %+v", started)
	}

	user, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	uth, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "数字にそろえて", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}

	var listed struct {
		Threads []struct {
			ID         string
			NeedsAgent bool `json:"needs_agent"`
			Comments   []struct {
				Author     string
				AuthorKind string `json:"author_kind"`
				Body       string
			}
		}
	}
	cliJSON(t, "", &listed, "thread", "list", "--needs-agent")
	if len(listed.Threads) != 1 || listed.Threads[0].ID != string(uth.ID) || listed.Threads[0].Comments[0].AuthorKind != "user" {
		t.Fatalf("thread list = %+v", listed)
	}

	var replied struct {
		Comment struct{ Author, Body string }
	}
	cliJSON(t, "user:tui: 直しました\n", &replied, "thread", "reply", string(uth.ID[len(uth.ID)-6:]), "--body-file", "-")
	if replied.Comment.Author != "agent:cli" || !strings.Contains(replied.Comment.Body, "直しました") {
		t.Fatalf("reply = %+v", replied)
	}
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("fix")

	var requested struct {
		Change   struct{ Turn string }
		Warnings []string
	}
	cliJSON(t, "", &requested, "review", "request", "--message", "直しました")
	if requested.Change.Turn != "user" || requested.Warnings == nil {
		t.Fatalf("request = %+v", requested)
	}
	if _, err := user.Review.Resolve(context.Background(), actor.UserTUI, string(uth.ID)); err != nil {
		t.Fatal(err)
	}
	var all struct {
		Threads []struct{ State string }
	}
	cliJSON(t, "", &all, "thread", "list", "--state", "all")
	if len(all.Threads) != 1 || all.Threads[0].State != "resolved" {
		t.Fatalf("threads = %+v", all)
	}
	if _, err := os.Stat(filepath.Join(r.CommonDir(), "yugao", "yugao.db")); err != nil {
		t.Errorf("store: %v", err)
	}
}

// An input error names its flag; nothing is written.
func TestCLIErrors(t *testing.T) {
	r := gitfixture.New(t)
	r.Feature("feat/x", "a.go", "a\n")
	t.Chdir(r.Dir)
	_, errOut, err := run(t, "review", "start", "--title", "a\nb")
	if err == nil || !strings.Contains(errOut, "--title: 題は 1 行・256 字までです") {
		t.Errorf("start = %v, %q", err, errOut)
	}
	_, errOut, err = run(t, "thread", "list")
	if err == nil || !strings.Contains(errOut, "<change>") {
		t.Errorf("list without a review = %v, %q", err, errOut)
	}
}
