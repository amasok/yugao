package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' || r >= 0x7f && r < 0xa0 || r == 0x202e {
			return true
		}
	}
	return false
}

// Names, files and texts with escapes never reach the CLI's text or JSON, nor MCP's; the
// bad names and file arguments are refused by both, the same way.
func TestAttackOpenspecCLIAndMCP(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("openspec/changes/add-x/proposal.md", "# p \x1b[31mred\x1b[0m \x1b]0;pwn\x07 end\n")
	r.Write("openspec/changes/add-x/tasks.md", "- [ ] 1.1 a\n")
	r.Write("openspec/changes/add-x/e\x1b[2Jvil.md", "evil name\n")
	r.Write("openspec/changes/add-x/not.txt", "txt\n")
	r.Write("secret.md", "SECRET\n")
	r.Commit("base")
	r.Feature("feat/x", "openspec/changes/add-x/tasks.md", "- [x] 1.1 \x1b[31ma\x1b[0m\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "x", "--body", "Implements openspec/changes/add-x/ and `nope` openspec/changes/../x/ \x1b[31m")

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
	mcpCall := func(args map[string]any) (string, bool) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_openspec", Arguments: args})
		if err != nil {
			return err.Error(), true
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String(), res.IsError
	}

	// Readable output: no control character in text mode, JSON mode or MCP.
	for _, args := range [][]string{
		{"openspec", "list"}, {"openspec", "show", "add-x"},
		{"openspec", "show", "add-x", "--file", "proposal.md"}, {"openspec", "show", "add-x", "--file", "tasks.md"},
	} {
		out, err := cliText(args...)
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		if hasControl(out) || strings.Contains(out, "\x1b") {
			t.Errorf("%v: a control character in %q", args, out)
		}
		jout, err := cliText(append(args, "--json")...)
		if err != nil || strings.ContainsAny(jout, "\x1b\x07") {
			t.Errorf("%v --json: %v %q", args, err, jout)
		}
	}
	for _, a := range []map[string]any{{}, {"name": "add-x"}, {"name": "add-x", "file": "proposal.md"}, {"name": "add-x", "file": "tasks.md"}} {
		out, isErr := mcpCall(a)
		if isErr || strings.ContainsAny(out, "\x1b\x07") {
			t.Errorf("get_openspec %v: error %v, %q", a, isErr, out)
		}
	}
	var list struct {
		Changes []struct{ Files []struct{ Path string } }
	}
	cliJSON(t, "", &list, "openspec", "list")
	for _, c := range list.Changes {
		for _, f := range c.Files {
			if strings.Contains(f.Path, "\x1b") || f.Path == "not.txt" {
				t.Errorf("listed %q", f.Path)
			}
		}
	}

	// Refused alike: a bad name, a file without a name, paths out of the folder.
	for _, tc := range []struct {
		cli []string
		mcp map[string]any
	}{
		{[]string{"openspec", "show", "..", "--file", "x.md"}, map[string]any{"name": "..", "file": "x.md"}},
		{[]string{"openspec", "show", "Add-X"}, map[string]any{"name": "Add-X"}},
		{[]string{"openspec", "show", strings.Repeat("a", 101)}, map[string]any{"name": strings.Repeat("a", 101)}},
		{[]string{"openspec", "show", "add-x/"}, map[string]any{"name": "add-x/"}},
		{[]string{"openspec", "show", "nope"}, map[string]any{"name": "nope"}},
		{[]string{"openspec", "show", "add-x", "--file", "../../../secret.md"}, map[string]any{"name": "add-x", "file": "../../../secret.md"}},
		{[]string{"openspec", "show", "add-x", "--file", "/secret.md"}, map[string]any{"name": "add-x", "file": "/secret.md"}},
		{[]string{"openspec", "show", "add-x", "--file", "not.txt"}, map[string]any{"name": "add-x", "file": "not.txt"}},
		{[]string{"openspec", "show", "add-x", "--file", "a/b/c/d/e/f.md"}, map[string]any{"name": "add-x", "file": "a/b/c/d/e/f.md"}},
		{[]string{"openspec", "show", "add-x", "--file", "tasks.md\n"}, map[string]any{"name": "add-x", "file": "tasks.md\n"}},
		{[]string{"openspec", "show", "add-x", "--file", "../x\x1b[31m.md"}, map[string]any{"name": "add-x", "file": "../x\x1b[31m.md"}},
	} {
		out, err := cliText(tc.cli...)
		if err == nil {
			t.Errorf("%v: CLI read: %q", tc.cli, out)
		}
		if strings.Contains(out+errString(err), "SECRET") || strings.Contains(out+errString(err), "\x1b") {
			t.Errorf("%v: the output has a secret or an escape: %q %v", tc.cli, out, err)
		}
		mo, isErr := mcpCall(tc.mcp)
		if !isErr || strings.Contains(mo, "SECRET") || strings.Contains(mo, "\x1b") {
			t.Errorf("%v: MCP isError %v %q", tc.mcp, isErr, mo)
		}
	}
	// The file argument without a name (CLI has no such form: the name is required; MCP is told).
	if out, isErr := mcpCall(map[string]any{"file": "proposal.md"}); !isErr {
		t.Errorf("MCP: a file without a name: %q", out)
	}
	var js map[string]any
	if out, _ := mcpCall(map[string]any{}); json.Unmarshal([]byte(out), &js) != nil {
		t.Errorf("MCP's list is not JSON: %q", out)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
