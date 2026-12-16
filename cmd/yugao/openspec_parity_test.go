package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao openspec list|show --json` and MCP's get_openspec give the same output
// (openspec/changes/archive/2026-12-17-tui-redesign specs/agent-interface: CLI と MCP が同じ形).
func TestOpenspecCLIAndMCPAreTheSame(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("openspec/changes/add-x/proposal.md", "# p\n")
	r.Write("openspec/changes/add-x/tasks.md", "- [ ] 1.1 a\n- [ ] 1.2 b\n")
	r.Commit("base")
	r.Feature("feat/x", "openspec/changes/add-x/tasks.md", "- [x] 1.1 a\n- [ ] 1.2 b\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "x", "--body", "Implements openspec/changes/add-x/")

	ctx := context.Background()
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
		{[]string{"openspec", "list"}, map[string]any{}},
		{[]string{"openspec", "show", "add-x"}, map[string]any{"name": "add-x"}},
		{[]string{"openspec", "show", "add-x", started.Change.ID, "--file", "tasks.md"},
			map[string]any{"change": started.Change.ID, "name": "add-x", "file": "tasks.md"}},
	} {
		var fromCLI map[string]any
		cliJSON(t, "", &fromCLI, append(tc.cliArgs, "--json")...)
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_openspec", Arguments: tc.mcpArgs})
		if err != nil || res.IsError {
			t.Fatalf("get_openspec %v: %v %v", tc.mcpArgs, err, res)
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
		if changes, _ := fromCLI["changes"].([]any); len(changes) != 1 {
			t.Fatalf("%v: cli %v", tc.cliArgs, fromCLI)
		}
		if !reflect.DeepEqual(fromCLI, fromMCP) {
			t.Errorf("%v differ:\ncli: %v\nmcp: %v", tc.cliArgs, fromCLI, fromMCP)
		}
	}
	var withFile struct {
		File struct {
			Text  string
			Tasks struct {
				Ticked []string `json:"ticked_here"`
			}
		}
	}
	cliJSON(t, "", &withFile, "openspec", "show", "add-x", "--file", "tasks.md", "--json")
	if !strings.Contains(withFile.File.Text, "[x] 1.1 a") || len(withFile.File.Tasks.Ticked) != 1 {
		t.Errorf("tasks.md = %+v", withFile.File)
	}
}
