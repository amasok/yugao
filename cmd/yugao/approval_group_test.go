package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao approval group --file` and MCP's group_approvals (#213, openspec/changes/
// approval-groups design-store.md 3 章, design-ui.md 3 章): one answer but for the group's
// id, one refusal; the file read as a regular file of 64 KiB at most; the exit codes; the
// group in approval list's and approval show's lines.
func TestApprovalGroupCLIAndMCP(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "三にする")
	id := started.Change.ID

	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	agent, err := wire.OpenMCP(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	srv := &mcpserver.Server{Agent: agent.Agent(), Approval: agent.Approval, ApprovalList: agent.ApprovalList, Version: "test"}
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
	callMCP := func(args map[string]any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "group_approvals", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String(), res.IsError
	}
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// The same refusals, worded alike; the input's form is exit code 2, a screen that
	// does not open 1.
	for _, tc := range []struct {
		json string
		code int
	}{
		{`{"items": [{"change": "` + id + `", "kind": "nope"}]}`, 2},
		{`{"items": [{"change": "` + id + `", "kind": "publish_pr"}], "reason": "a\u001bb"}`, 2},
		{`{"items": [{"change": "` + id + `", "kind": "publish_pr"}, {"change": "feat/x", "kind": "publish_pr"}]}`, 2},
		{`{"items": [{"change": "` + id + `", "kind": "merge_pr"}]}`, 1},
	} {
		out, err := cliText("approval", "group", "--file", write("bad.json", tc.json))
		if cli.ExitCode(err) != tc.code {
			t.Errorf("%s: exit %d (%v), want %d", tc.json, cli.ExitCode(err), err, tc.code)
		}
		var args map[string]any
		if err := json.Unmarshal([]byte(tc.json), &args); err != nil {
			t.Fatal(err)
		}
		msg, isErr := callMCP(args)
		if !isErr || err == nil || err.Error() != msg || !strings.Contains(out, msg) || strings.Contains(out, "\x1b") {
			t.Errorf("%s: cli %q (%v), mcp %q", tc.json, out, err, msg)
		}
	}

	// The file: over 64 KiB, a FIFO, a symbolic link, a folder, unknown keys, no --file:
	// refused with 2 before anything is read of the store.
	big := write("big.json", `{"items": [], "reason": "`+strings.Repeat("a", 64<<10)+`"}`)
	good := write("good.json", `{"items": [{"change": "`+id+`", "kind": "publish_pr", "group": "req-7"}], "reason": "出してください‮"}`)
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo.json")
	hasFIFO, err := mkfifo(fifo)
	if err != nil {
		t.Fatal(err)
	}
	refused := [][]string{
		{"--file", big}, {"--file", link}, {"--file", dir},
		{"--file", write("extra.json", `{"items": [], "by": "user:tui"}`)},
		{"--file", write("two.json", `{"items": []} {}`)}, {},
	}
	if hasFIFO {
		refused = append(refused, []string{"--file", fifo})
	}
	for _, args := range refused {
		out, err := cliText(append([]string{"approval", "group"}, args...)...)
		if cli.ExitCode(err) != 2 || strings.Contains(out, dir) {
			t.Errorf("%v: exit %d %q", args, cli.ExitCode(err), out)
		}
	}
	var lst struct{ Groups []any }
	cliJSON(t, "", &lst, "approval", "list")
	if len(lst.Groups) != 0 {
		t.Fatalf("a refused call made a group: %v", lst.Groups)
	}

	// Standard input over 64 KiB is refused too.
	var out1, errOut1 strings.Builder
	root := newRoot(&out1, &errOut1)
	root.SetIn(strings.NewReader(`{"items": [], "reason": "` + strings.Repeat("a", 64<<10) + `"}`))
	root.SetArgs([]string{"approval", "group", "--file", "-"})
	if err := root.Execute(); cli.ExitCode(err) != 2 {
		t.Errorf("stdin over 64 KiB: %v", err)
	}

	// The same answer from the CLI (standard input) and MCP but for group_id; the user
	// discards the first for the second to be made.
	var fromCLI map[string]any
	data, _ := os.ReadFile(good)
	cliJSON(t, string(data), &fromCLI, "approval", "group", "--file", "-")
	gid, _ := fromCLI["group_id"].(string)
	text, err := cliText("approval", "list")
	if err != nil || !strings.Contains(text, "◆ 組 "+gid[:8]) || !strings.Contains(text, "(理由あり)") || !strings.Contains(text, "(req-7)") ||
		strings.Contains(text, "出してください") {
		t.Errorf("approval list = %v %s", err, text)
	}
	text, err = cliText("approval", "show", id)
	if err != nil || !strings.Contains(text, "組 "+gid[:8]+" の [1] (req-7)") || !strings.Contains(text, "│ 出してください⟨U+202E⟩") ||
		!strings.Contains(text, "agent:cli が書いた文") {
		t.Errorf("approval show = %v %s", err, text)
	}
	if err := user.Groups.Discard(ctx, actor.UserTUI, gid, 0); err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(data, &args); err != nil {
		t.Fatal(err)
	}
	msg, isErr := callMCP(args)
	var fromMCP map[string]any
	if isErr || json.Unmarshal([]byte(msg), &fromMCP) != nil {
		t.Fatalf("group_approvals = %s", msg)
	}
	delete(fromCLI, "group_id")
	delete(fromMCP, "group_id")
	if !reflect.DeepEqual(fromCLI, fromMCP) {
		t.Errorf("differ:\ncli: %v\nmcp: %v", fromCLI, fromMCP)
	}

	// The text: the group's id, its items and who approves.
	if err := user.Groups.Discard(ctx, actor.UserTUI, fromMCPID(t, msg), 0); err != nil {
		t.Fatal(err)
	}
	text, err = cliText("approval", "group", "--file", good)
	if err != nil || !strings.Contains(text, "(1 件、理由あり)") || !strings.Contains(text, "[1] "+id+" publish_pr (req-7)") {
		t.Errorf("approval group = %v %s", err, text)
	}
}

func fromMCPID(t *testing.T, msg string) string {
	t.Helper()
	var v struct {
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal([]byte(msg), &v); err != nil {
		t.Fatal(err)
	}
	return v.GroupID
}
