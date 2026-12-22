package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao approval show --json` and MCP's get_approval of the same change give the same
// output but for read_at (openspec/changes/archive/2026-12-07-approval-show design-output.md 4 章 入口にならない).
func TestApprovalShowAndGetApprovalAreTheSame(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", e2eOrigin)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "三にする <b>‮")

	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	read, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "読みました", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(ctx, actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	// A draft of the user's not handed off: neither entry shows it.
	if _, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "まだ渡さない下書き", Path: "a.go", Line: 4}); err != nil {
		t.Fatal(err)
	}

	agent, err := wire.OpenMCP(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	srv := &mcpserver.Server{Review: agent.Review, Query: agent.Query, Approval: agent.Approval, Version: "test"}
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
		{[]string{"approval", "show"}, map[string]any{}},
		{[]string{"approval", "show", "feat/x"}, map[string]any{"change": "feat/x"}},
		{[]string{"approval", "show", started.Change.ID}, map[string]any{"change": started.Change.ID}},
	} {
		var fromCLI map[string]any
		cliJSON(t, "", &fromCLI, tc.cliArgs...)
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_approval", Arguments: tc.mcpArgs})
		if err != nil || res.IsError {
			t.Fatalf("get_approval %v: %v %v", tc.mcpArgs, err, res)
		}
		var text strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		var fromMCP map[string]any
		if err := json.Unmarshal([]byte(text.String()), &fromMCP); err != nil {
			t.Fatal(err)
		}
		if fromCLI["status"] != "ok" || fromCLI["read_at"] == nil || fromMCP["read_at"] == nil {
			t.Fatalf("%v: cli %v", tc.cliArgs, fromCLI)
		}
		delete(fromCLI, "read_at")
		delete(fromMCP, "read_at")
		if !reflect.DeepEqual(fromCLI, fromMCP) {
			t.Errorf("%v differ:\ncli: %v\nmcp: %v", tc.cliArgs, fromCLI, fromMCP)
		}
		if strings.Contains(text.String(), "まだ渡さない下書き") {
			t.Errorf("%v shows the draft", tc.cliArgs)
		}
	}

	// A commit linked after an accepted plan names it in both (openspec/changes/local-canvas
	// design-publish.md 1.1), the one before it does not.
	id := string(read.ID)
	if _, err := agent.Review.DraftReplyFor(ctx, "agent:mcp:x", id, "", "三を直す", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.AcceptPlan(ctx, actor.UserTUI, "", id, "三を直す", 1); err != nil {
		t.Fatal(err)
	}
	if err := user.Review.TakeBack(ctx, actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", "1\n2\nTHREE\n4\n5\n")
	r.Commit("fix\n\nYugao-Thread: " + id)
	type commits struct {
		Screens []struct {
			Push *struct{ Commits []map[string]any }
		}
	}
	var fromCLI, fromMCP commits
	cliJSON(t, "", &fromCLI, "approval", "show")
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_approval", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("get_approval: %v %v", err, res)
	}
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &fromMCP); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromCLI, fromMCP) || len(fromCLI.Screens) != 1 || fromCLI.Screens[0].Push == nil {
		t.Fatalf("cli %+v\nmcp %+v", fromCLI, fromMCP)
	}
	cm := fromCLI.Screens[0].Push.Commits
	if len(cm) != 2 || cm[0]["plans"] != nil || !reflect.DeepEqual(cm[1]["plans"], []any{map[string]any{"thread": id, "version": 1.0}}) {
		t.Errorf("commits = %v", cm)
	}
}
