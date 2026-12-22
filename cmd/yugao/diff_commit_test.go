package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// The CLI and MCP give each file of the diff since the last review the same commit: the one
// that changed it (openspec/changes/local-canvas specs/agent-interface).
func TestDiffCommitSameInCLIAndMCP(t *testing.T) {
	r := mcpRepo(t)
	r.Feature("feat/x", "a.go", "1\n2\n")
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "x")
	user, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	if _, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "3 も", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	want := map[string]readmodel.FileCommit{}
	r.Write("a.go", "1\n2\n3\n")
	want["a.go"] = readmodel.FileCommit{OID: r.Commit("change a"), Subject: "change a"}
	r.Write("日本語.go", "x\n")
	want["日本語.go"] = readmodel.FileCommit{OID: r.Commit("add b"), Subject: "add b"}
	cliJSON(t, "", &readmodel.RequestResult{}, "review", "request")

	var fromCLI, fromMCP readmodel.Diff
	cliJSON(t, "", &fromCLI, "diff", "--range", "since_review")

	srv, _, err := startMCP(t, env.OS(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "diff", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_diff", Arguments: map[string]any{
		"change": string(started.Change.ID), "range": "since_review"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fromMCP); err != nil {
		t.Fatal(err)
	}
	commits := func(d readmodel.Diff) map[string]readmodel.FileCommit {
		out := map[string]readmodel.FileCommit{}
		for _, f := range d.Files {
			if f.Commit != nil {
				out[f.Path.String()] = *f.Commit
			}
		}
		return out
	}
	if got := commits(fromCLI); !reflect.DeepEqual(got, want) {
		t.Errorf("CLI: %+v, want %+v", got, want)
	}
	if got := commits(fromMCP); !reflect.DeepEqual(got, want) {
		t.Errorf("MCP: %+v, want %+v", got, want)
	}
}
