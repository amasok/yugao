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
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// A thread about the body is given the same by `yugao thread list --json` and MCP's
// list_threads: in the list without the title and body, read alone with them and their
// digest (#253, openspec/changes/archive/2026-12-23-body-threads design.md 5 章).
func TestBodyThreadIsTheSameInCLIAndMCP(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "三にする", "--body", "一行目\n二行目")

	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	texts := review.BodyTexts{Title: "三にする", Body: "一行目\n二行目"}
	th, _, err := user.Review.StartThread(ctx, actor.UserTUI, app.CommentInput{Body: "なぜ?", About: review.PartBody, Line: 2, Base: review.TextsDigest(texts)})
	if err != nil {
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

	type threads struct {
		Threads []struct{ About map[string]any }
	}
	where := map[string]any{"part": "body", "start_line": 2.0, "line": 2.0, "changed": false, "quote": "二行目"}
	alone := map[string]any{"title": texts.Title, "body": texts.Body, "base": review.TextsDigest(texts)}
	for k, v := range where {
		alone[k] = v
	}
	for _, c := range []struct {
		name string
		cli  []string
		mcp  map[string]any
		want map[string]any
	}{
		{"the list", nil, map[string]any{}, where},
		{"alone", []string{"--thread", string(th.ID)}, map[string]any{"thread": string(th.ID)}, alone},
	} {
		var byCLI, byMCP threads
		cliJSON(t, "", &byCLI, append([]string{"thread", "list"}, c.cli...)...)
		if err := json.Unmarshal([]byte(mcpCall(t, cs, "list_threads", c.mcp)), &byMCP); err != nil {
			t.Fatal(err)
		}
		if len(byCLI.Threads) != 1 || !reflect.DeepEqual(byCLI.Threads[0].About, c.want) {
			t.Errorf("%s: the CLI gives %+v", c.name, byCLI)
		}
		if !reflect.DeepEqual(byCLI, byMCP) {
			t.Errorf("%s: the CLI gives %+v, MCP %+v", c.name, byCLI, byMCP)
		}
	}
	if out, err := cliText("thread", "list"); err != nil || !strings.Contains(out, "PR の本文 2 行目") {
		t.Errorf("thread list: %v\n%s", err, out)
	}
}
