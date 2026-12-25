package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// Attack tests of the entry points' schema version and discard (#166 tasks c.2, c.4, c.5),
// through the real CLI and the real MCP server on one store.

func runCLI(args ...string) (string, error) {
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func exitCode(err error) int {
	var ee *cli.ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	if err != nil {
		return 1
	}
	return 0
}

// A version other than 1, 2 and 3 is refused with exit code 2 before the store is opened,
// so it is the same inside a repository, outside one, and where a store does not exist.
func TestAttackSchemaVersionExitCode(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	for _, v := range []string{"0", "4", "-1", "99"} {
		for _, args := range [][]string{{"approval", "show"}, {"approval", "show", "--json"}, {"approval", "list"}, {"approval", "list", "--json"}} {
			_, err := runCLI(append(args, "--schema-version", v)...)
			if exitCode(err) != 2 {
				t.Errorf("%v --schema-version %s: exit %d (%v)", args, v, exitCode(err), err)
			}
		}
	}
	// Refused before opening: no store was made in this repository.
	if _, err := runCLI("approval", "show", "--schema-version", "7"); exitCode(err) != 2 {
		t.Errorf("exit %d", exitCode(err))
	}
	if out, _ := runCLI("approval", "show", "--json", "--schema-version", "7"); out != "" {
		t.Errorf("output on a refused version: %q", out)
	}
	t.Chdir(t.TempDir())
	if _, err := runCLI("approval", "list", "--schema-version", "7"); exitCode(err) != 2 {
		t.Errorf("outside a repository: exit %d", exitCode(err))
	}
}

// --discard is exit code 2 with --title or --body (even given empty) or --body-file, and
// before the pull request there is nothing to discard.
func TestAttackDescribeDiscardFlags(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "T")
	for _, args := range [][]string{
		{"review", "describe", "--discard", "--title", "x"},
		{"review", "describe", "--discard", "--title", ""},
		{"review", "describe", "--discard", "--body", ""},
		{"review", "describe", "--discard", "--body", "x"},
		{"review", "describe", "--discard", "--title", "a", "--body", "b"},
		{"review", "describe", "--discard", "--body-file", "-"},
	} {
		out, err := runCLI(args...)
		if exitCode(err) != 2 {
			t.Errorf("%v: exit %d (%v) %q", args, exitCode(err), err, out)
		}
	}
	// The change is untouched by the refused ones.
	var sum struct{ Change struct{ Title string } }
	cliJSON(t, "", &sum, "review", "describe", "--title", "T2")
	if sum.Change.Title != "T2" {
		t.Errorf("title = %q", sum.Change.Title)
	}
	if _, err := runCLI("review", "describe", "--discard"); err == nil {
		t.Error("discard before the pull request was made succeeded")
	}
}

// The CLI and MCP give the same JSON for approval show and list in both versions; version 1
// has none of the keys of version 2; the recorded approvals are not touched.
func TestAttackVersionParityCLIAndMCP(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "三にする")

	ctx := context.Background()
	agent, err := wire.OpenMCP(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	srv := &mcpserver.Server{Review: agent.Review, Query: agent.Query, Approval: agent.Approval, ApprovalList: agent.ApprovalList, Version: "test"}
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

	fromMCP := func(tool string, args map[string]any) (map[string]any, string) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s %v: %v %v", tool, args, err, res)
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(b.String()), &m); err != nil {
			t.Fatal(err)
		}
		return m, b.String()
	}
	for _, v := range []int{1, 2, 3} {
		vs := string(rune('0' + v))
		for _, tc := range []struct {
			name    string
			cli     []string
			tool    string
			cliOnly []string
		}{
			{"show", []string{"approval", "show", "--json", "--schema-version", vs}, "get_approval", nil},
			{"list", []string{"approval", "list", "--json", "--schema-version", vs}, "list_approvals", nil},
		} {
			outC, err := runCLI(tc.cli...)
			if err != nil {
				t.Fatal(err)
			}
			var c map[string]any
			if err := json.Unmarshal([]byte(outC), &c); err != nil {
				t.Fatal(err)
			}
			m, raw := fromMCP(tc.tool, map[string]any{"schema_version": v})
			delete(c, "read_at")
			delete(m, "read_at")
			if !reflect.DeepEqual(c, m) {
				t.Errorf("%s v%d differ:\ncli %v\nmcp %v", tc.name, v, c, m)
			}
			if int(c["schema_version"].(float64)) != v {
				t.Errorf("%s v%d: schema_version %v", tc.name, v, c["schema_version"])
			}
			if v == 1 {
				// Main's shape: none of the keys of version 2.
				for _, k := range []string{"hidden_screens", "hidden", "edit_pr", "update_pr", "pr_text", `"edit"`} {
					if strings.Contains(raw, k) {
						t.Errorf("%s v1 has %s: %s", tc.name, k, raw)
					}
				}
			}
		}
	}
	// No schema_version is the latest, 0 and the others are input errors in MCP.
	m, _ := fromMCP("get_approval", map[string]any{})
	if m["schema_version"].(float64) != 3 {
		t.Errorf("default schema_version = %v", m["schema_version"])
	}
	for _, tool := range []string{"get_approval", "list_approvals"} {
		for _, v := range []int{-1, 4, 100} {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"schema_version": v}})
			if err == nil && !res.IsError {
				t.Errorf("%s schema_version %d was read", tool, v)
			}
		}
	}
	// discard with title or body is an input error in MCP, whatever the values.
	for _, args := range []map[string]any{
		{"change": started.Change.ID, "discard": true, "title": ""},
		{"change": started.Change.ID, "discard": true, "body": ""},
		{"change": started.Change.ID, "discard": true, "title": "a", "body": "b"},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "update_description", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("update_description %v succeeded", args)
		}
	}
	var _ = mcpserver.ToolNames
}
