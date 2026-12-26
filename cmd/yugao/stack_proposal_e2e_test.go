package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// An agent's proposal of the stack (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md), put with
// the CLI and with MCP: both have the same form, refuse the same, and send nothing; the user
// sees it as the first check of the row in the TUI, and y sends what the row says.
func TestStackProposalEndToEnd(t *testing.T) {
	x := newE2E(t)
	t.Setenv("YUGAO_LANG", "ja")
	i18n.SetDefaultForTests(t, i18n.Ja)
	ctx := context.Background()
	hub := x.fake.ServeStackMakes(x.pulls)
	s := x.open(t, false)

	// feat/x is #1, in no stack; feat/y goes on it.
	x.cli(t, "review", "start", "--title", "Spell two", "--body", "Line 2 of a.go")
	if _, err := s.Publish.ApproveAll(ctx, actor.UserTUI, app.SendSelection{Screens: seenList(t, s, "feat/x").Screens()}); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Publish.Send(ctx); err != nil || res.PRNumber != 1 {
		t.Fatalf("send = %+v, %v", res, err)
	}
	x.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = x.repo.OID("feat/x") })
	x.repo.Git("checkout", "-q", "-b", "feat/y", "feat/x")
	x.repo.Write("b.go", "1\n")
	head := x.repo.Commit("add b.go")
	x.cli(t, "review", "start", "--base", "feat/x", "--title", "Add b", "--body", "b.go")
	x.pulls.EditReview(2, func(d *fakegithub.ReviewData) { d.HeadOID = head })

	cs := x.mcpSession(t, i18n.Ja)
	tool := func(name string, args map[string]any, out any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError == (out != nil) {
			t.Fatalf("%s %v: %+v", name, args, res.Content)
		}
		if out != nil {
			b, _ := json.Marshal(res.StructuredContent)
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatal(err)
			}
		}
		return res
	}
	cli := func(out any, args ...string) {
		t.Helper()
		if err := json.Unmarshal([]byte(x.cli(t, append(args, "--json")...)), out); err != nil {
			t.Fatal(err)
		}
	}
	// same is p without who put it and when, and how it reads.
	same := func(p *readmodel.ProposedStack) string {
		t.Helper()
		if p == nil {
			return "none"
		}
		if !strings.HasPrefix(p.By.String(), "agent:") || p.At.IsZero() {
			t.Errorf("proposed by %q at %v", p.By, p.At)
		}
		return p.Choice + " on " + p.Base.String()
	}
	stack := func() readmodel.SendRow {
		t.Helper()
		l := seenList(t, s, "feat/y")
		i := slices.IndexFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowStack })
		if i < 0 {
			t.Fatalf("no row of the stack in %+v", l.Rows)
		}
		return l.Rows[i]
	}
	if r := stack(); r.Picked || r.Agent {
		t.Fatalf("with no proposal: %+v", r)
	}

	// Refused, all or nothing.
	for name, args := range map[string]map[string]any{
		"another value": {"change": "feat/y", "stack": "#364", "title": "Mine"},
		"empty":         {"change": "feat/y", "stack": "", "title": "Mine"},
		"with discard":  {"change": "feat/y", "stack": "new", "discard": true},
		"made already":  {"change": "feat/x", "stack": "none", "title": "Mine"},
	} {
		if res := tool("update_description", args, nil); !res.IsError {
			t.Errorf("%s: %+v", name, res.Content)
		}
	}
	for _, args := range [][]string{
		{"review", "describe", "feat/y", "--stack", "#364", "--title", "Mine"},
		{"review", "describe", "feat/y", "--stack", "new", "--discard"},
		{"review", "describe", "feat/x", "--stack", "none", "--title", "Mine"},
	} {
		if out, _, err := run(t, args...); err == nil {
			t.Errorf("%v: %s", args, out)
		}
	}
	var got struct{ Change readmodel.ChangeDetail }
	if cli(&got, "review", "show", "feat/y"); got.Change.ProposedStack != nil || got.Change.Title != "Add b" {
		t.Fatalf("after the refusals: %+v", got.Change)
	}

	// Each way puts the same, and each reads the other's.
	for _, choice := range []string{"none", "new"} {
		var byCLI, byMCP readmodel.DescribeResult
		cli(&byCLI, "review", "describe", "feat/y", "--stack", choice)
		var seen struct{ Change readmodel.ChangeDetail }
		tool("get_review", map[string]any{"change": "feat/y"}, &seen)
		tool("update_description", map[string]any{"change": "feat/y", "stack": choice}, &byMCP)
		cli(&got, "review", "show", "feat/y")
		want := choice + " on feat/x"
		if a, b, c, d := same(byCLI.ProposedStack), same(seen.Change.ProposedStack), same(byMCP.ProposedStack), same(got.Change.ProposedStack); a != want || b != want || c != want || d != want {
			t.Errorf("%s: CLI %s, get_review %s, MCP %s, review show %s", choice, a, b, c, d)
		}
		if r := stack(); r.Picked != (choice == "new") || r.Agent != r.Picked || !r.Advice.Used() {
			t.Errorf("%s: row = %+v", choice, r)
		}
	}
	if out := x.cli(t, "review", "describe", "feat/y", "--stack", "clear"); !strings.Contains(out, "stack の案はありません") {
		t.Errorf("clear: %q", out)
	}
	if r := stack(); r.Picked || r.Advice.Choice != "" {
		t.Errorf("cleared: %+v", r)
	}
	if out := x.cli(t, "review", "describe", "feat/y", "--stack", "new", "--title", "Add b.go"); !strings.Contains(out, "Add b.go") || !strings.Contains(out, "新しい stack を作る (base feat/x)") {
		t.Errorf("new: %q", out)
	}
	if res, err := s.Publish.Send(ctx); err != nil || len(hub.Asks()) != 0 || len(x.pulls.Creates()) != 1 {
		t.Fatalf("the proposal alone sent: %+v, %v", res, err)
	}
	seenList(t, s, "feat/y")

	r := x.startTUI(t, s, i18n.Ja)
	r.waitFor("feat/y → feat/x")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("[✓] stack      #1 と stack にする (2 枚)")
	r.waitFor("agent の案 ・ #1 とこの PR で、新しい stack を作ります")
	r.waitFor("全部見ました")
	r.keyUntil("y", "送るものはありません。")
	if asks := hub.Asks(); len(asks) != 1 || asks[0].AddTo != 0 || !slices.Equal(asks[0].Pulls, []int{1, 2}) {
		t.Errorf("asked %+v", asks)
	}
	got.Change = readmodel.ChangeDetail{}
	if cli(&got, "review", "show", "feat/y"); got.Change.ProposedStack != nil || got.Change.State != "published" {
		t.Errorf("once made: %+v", got.Change)
	}
}
