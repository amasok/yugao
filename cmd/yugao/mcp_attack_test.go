package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// The same threads read through MCP's list_threads and `yugao thread list --json` have the
// same keys and values (spec: 同じスレッドを 2 つの入り口で読む).
func TestMCPAndCLIShowTheSameThreads(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "t")

	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	a, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "一つ目 <b>‮", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "全体へ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(ctx, actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	// A draft the agent must not see on either side, and an agent reply (from the CLI).
	if _, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "下書き", Path: "a.go", Line: 4}); err != nil {
		t.Fatal(err)
	}
	var rep struct{}
	cliJSON(t, "返事\n", &rep, "thread", "reply", string(a.ID), "--body-file", "-")
	if _, err := user.Review.Resolve(ctx, actor.UserTUI, string(a.ID)); err != nil {
		t.Fatal(err)
	}

	agent, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	srv := &mcpserver.Server{Review: agent.Review, Query: agent.Query, Version: "test"}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "x", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	for _, tc := range []struct {
		cliArgs []string
		mcpArgs map[string]any
	}{
		{[]string{"thread", "list"}, map[string]any{}},
		{[]string{"thread", "list", "--state", "all"}, map[string]any{"state": "all"}},
		{[]string{"thread", "list", "--state", "resolved"}, map[string]any{"state": "resolved"}},
		{[]string{"thread", "list", "--needs-agent"}, map[string]any{"needs_agent": true}},
	} {
		var fromCLI map[string]any
		cliJSON(t, "", &fromCLI, tc.cliArgs...)
		tc.mcpArgs["change"] = started.Change.ID
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_threads", Arguments: tc.mcpArgs})
		if err != nil || res.IsError {
			t.Fatalf("list_threads %v: %v %v", tc.mcpArgs, err, res)
		}
		var fromMCP map[string]any
		var text strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		if err := json.Unmarshal([]byte(text.String()), &fromMCP); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fromCLI["threads"], fromMCP["threads"]) {
			t.Errorf("%v differ:\ncli: %v\nmcp: %v", tc.cliArgs, fromCLI["threads"], fromMCP["threads"])
		}
		if strings.Contains(text.String(), "下書き") {
			t.Errorf("%v shows the draft", tc.cliArgs)
		}
	}
}

// review wait: exit 0 at once when it is already the agent's turn; a bad --timeout is 1.
func TestReviewWaitYourTurnAndBadTimeouts(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "one\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "t")
	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	if _, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "x", Path: "a.go", Line: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(ctx, actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"review", "wait", "--timeout", "1800", "--json"})
	if err := root.Execute(); err != nil || time.Since(began) > 900*time.Millisecond {
		t.Fatalf("exit %d (%v) after %v", cli.ExitCode(err), err, time.Since(began))
	}
	var res struct{ Status string }
	if json.Unmarshal(out.Bytes(), &res) != nil || res.Status != "your_turn" {
		t.Fatalf("out = %s", out.String())
	}
	for _, bad := range []string{"-1", "-0", "99999999999", "abc", "1.5", ""} {
		var o, e bytes.Buffer
		root := newRoot(&o, &e)
		root.SetArgs([]string{"review", "wait", "--timeout", bad})
		if err := root.Execute(); cli.ExitCode(err) != 1 {
			t.Errorf("--timeout %q: exit %d, %v", bad, cli.ExitCode(err), err)
		}
	}
}
