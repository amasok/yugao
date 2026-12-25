package wire

import (
	"encoding/json"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// The rewrite's proposal through the MCP server on a published change (openspec/changes/
// pr-edit design-ui.md 5 章・8 章「出力の形」「MCP」): update_description puts a proposal by
// agent:mcp:<name> and sends nothing to GitHub; get_review shows GitHub's text and the
// proposal; get_approval version 2 has the edit_pr screen, version 1 hides it; discard
// takes it away.
func TestUpdateDescriptionThroughTheMCPAfterThePR(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	m := f.openMCP(t)
	show, err := OpenApproval(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Approval: show, Version: "test"})
	call := func(name string, args map[string]any, v any) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		if res.IsError {
			t.Fatalf("%s: %s", name, sb.String())
		}
		if err := json.Unmarshal([]byte(sb.String()), v); err != nil {
			t.Fatalf("%s: %v: %s", name, err, sb.String())
		}
	}
	from := len(f.fake.Queries())

	var dr readmodel.DetailResult
	d := &dr.Change
	call("get_review", map[string]any{"change": f.change}, &dr)
	if d.PR == nil || !d.PR.External || d.PREdit != nil {
		t.Fatalf("pr = %+v", d.PR)
	}
	body := d.PR.Body.String() + "\nRefs: x"
	var r readmodel.DescribeResult
	call("update_description", map[string]any{"change": f.change, "body": body}, &r)
	if r.Edit == nil || !r.Edit.SetBody || r.Edit.Body.String() != body || r.Edit.Author != "agent:mcp:claude-code" ||
		r.NextAction == "" {
		t.Fatalf("describe = %+v", r)
	}
	if _, mutations := queriesOf(f, from); mutations != 0 {
		t.Errorf("%d mutations reached GitHub", mutations)
	}
	dr = readmodel.DetailResult{}
	call("get_review", map[string]any{"change": f.change}, &dr)
	if d.PREdit == nil || d.PREdit.Body.String() != body || d.PREdit.Stale {
		t.Errorf("pr_edit = %+v", d.PREdit)
	}

	var a2, a1 readmodel.Approval
	call("get_approval", map[string]any{"change": f.change}, &a2)
	s := screenOf(t, a2, readmodel.ScreenEdit)
	x := sendOf(s, "update_pr")
	if a2.SchemaVersion != 3 || x == nil || x.Author != "agent:mcp:claude-code" || x.Edit == nil || !x.Edit.Before.BodyExternal {
		t.Errorf("v2 = %+v", s)
	}
	call("get_approval", map[string]any{"change": f.change, "schema_version": 1}, &a1)
	if a1.SchemaVersion != 1 || a1.HiddenScreens != 1 {
		t.Errorf("v1 = %+v", a1)
	}
	for _, sc := range a1.Screens {
		if sc.Kind == readmodel.ScreenEdit {
			t.Errorf("v1 has edit_pr")
		}
	}

	r = readmodel.DescribeResult{}
	call("update_description", map[string]any{"change": f.change, "discard": true}, &r)
	if r.Edit != nil || r.NextAction != "" {
		t.Errorf("after discard = %+v", r)
	}
	if _, mutations := queriesOf(f, from); mutations != 0 {
		t.Errorf("%d mutations reached GitHub", mutations)
	}
}
