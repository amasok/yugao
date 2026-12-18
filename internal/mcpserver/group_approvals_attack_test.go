package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on group_approvals (#213 stage 2): with [mcp] repos, a bare form, hostile text,
// the write limit and the 1 to 10 bound.

// hasRaw reports whether s holds a control character the terminal would act on.
func hasRaw(s string) bool {
	for _, r := range s {
		if r == 0x1b || r == '\r' || (r >= 0x80 && r <= 0x9f) || r == 0x202e || r == 0xfffd {
			return true
		}
	}
	return false
}

// With repo: the group is written in that repository's store as the server's writer, its
// items carry web_path /c/<scope>/<change> (registered, not bare), and a repository not
// allowed is refused with nothing written.
func TestGroupApprovalsRepoWebPath(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "claude-code")

	var out readmodel.GroupCreated
	mustCall(t, cs, "group_approvals", map[string]any{"repo": "acme/web",
		"items": []any{map[string]any{"change": f.webID, "kind": "publish_pr"}}, "reason": "ok"}, &out)
	if len(out.Items) != 1 || out.Items[0].WebPath != readmodel.WebPath("acme/web", f.webID) || out.Items[0].WebPath != "/c/acme%2Fweb/"+f.webID {
		t.Fatalf("web_path = %+v", out.Items)
	}
	// The group is in web's list, not in the home's.
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{"repo": "acme/web"}, &list)
	if len(list.Groups) != 1 || list.Groups[0].ID != out.GroupID || list.Groups[0].CreatedBy != "agent:mcp:claude-code" {
		t.Errorf("web's list = %+v", list.Groups)
	}
	var homeList readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &homeList)
	if len(homeList.Groups) != 0 {
		t.Errorf("the home has the group: %+v", homeList.Groups)
	}
	// The home's store does not know web's change.
	res := call(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": f.webID, "kind": "publish_pr"}}}, nil)
	if !res.IsError || !strings.Contains(text(res), "items[0].change") {
		t.Errorf("home with web's change = %s", text(res))
	}
	// Not allowed: same words as every tool.
	res = call(t, cs, "group_approvals", map[string]any{"repo": "acme/zzz",
		"items": []any{map[string]any{"change": f.webID, "kind": "publish_pr"}}}, nil)
	if !res.IsError || text(res) != i18n.Message(i18n.Ja, wire.ErrRepoNotAllowed) {
		t.Errorf("not allowed = %q", text(res))
	}
	// The writer is never the input's.
	for _, k := range []string{"by", "created_by"} {
		res = call(t, cs, "group_approvals", map[string]any{"repo": "acme/web", k: "user:tui",
			"items": []any{map[string]any{"change": f.webID, "kind": "link_pr"}}}, nil)
		if !res.IsError {
			t.Errorf("%s accepted: %s", k, text(res))
		}
		res = call(t, cs, "group_approvals", map[string]any{"repo": "acme/web",
			"items": []any{map[string]any{"change": f.webID, "kind": "link_pr", k: "user:tui"}}}, nil)
		if !res.IsError {
			t.Errorf("item %s accepted: %s", k, text(res))
		}
	}
}

// A bare form: the first item opens the face, the others are read in its store; a second
// item of another branch's change works, one not found is refused naming items[1], and a
// registered bare form has no web_path.
func TestGroupApprovalsBare(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	b.Feature.Write("a.go", "1\n2\nthree\n")
	b.Feature.Commit("change a.go")
	other := b.AddWorktree("other", "feat/y", true)
	other.Write("b.go", "x\n")
	other.Commit("change b.go")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir, Worktrees: workspace.Places{b.WorktreeDir}}, false); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var x, y readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, &x)
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/y", "title": "Y"}, &y)

	// Without the first item's change the branch is unknown: refused, in fixed words.
	res := call(t, cs, "group_approvals", map[string]any{"repo": "acme/infra",
		"items": []any{map[string]any{"kind": "publish_pr"}}}, nil)
	if !res.IsError || !strings.Contains(text(res), "bare の形") || strings.Contains(text(res), b.Dir) {
		t.Errorf("no change: %s", text(res))
	}
	for _, second := range []string{"nosuch/branch", f.webID, "pr:999", "chg_zzzzzz"} {
		res = call(t, cs, "group_approvals", map[string]any{"repo": "acme/infra", "items": []any{
			map[string]any{"change": x.Change.ID, "kind": "publish_pr"},
			map[string]any{"change": second, "kind": "publish_pr"}}}, nil)
		if !res.IsError || !strings.Contains(text(res), "items[1].change") || strings.Contains(text(res), b.Dir) ||
			strings.Contains(text(res), b.WorktreeDir) {
			t.Errorf("second %q: %s", second, text(res))
		}
	}
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{"repo": "acme/infra"}, &list)
	if len(list.Groups) != 0 {
		t.Fatalf("a refused call wrote: %+v", list.Groups)
	}
	var out readmodel.GroupCreated
	mustCall(t, cs, "group_approvals", map[string]any{"repo": "acme/infra", "items": []any{
		map[string]any{"change": x.Change.ID, "kind": "publish_pr", "group": "a"},
		map[string]any{"change": "feat/y", "kind": "publish_pr", "group": "a"}}}, &out)
	if len(out.Items) != 2 || out.Items[0].ChangeID != x.Change.ID || out.Items[1].ChangeID != y.Change.ID {
		t.Fatalf("created = %+v", out)
	}
	for _, it := range out.Items {
		if it.WebPath != "" {
			t.Errorf("a bare form's item has web_path %q", it.WebPath)
		}
	}
}

// Hostile text never reaches the answer's words raw; an item's change, label and the
// reason are shown in their visible forms.
func TestGroupApprovalsHostileText(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := openApprovalServices(t, f)
	if err != nil {
		t.Fatal(err)
	}
	f.srv.Approval, f.srv.ApprovalList = s.Approval, s.ApprovalList
	cs := connect(t, f.srv, "claude")
	item := func(m map[string]any) []any {
		base := map[string]any{"change": id, "kind": "publish_pr"}
		for k, v := range m {
			base[k] = v
		}
		return []any{base}
	}
	bad := []string{"a\x1b[31mb", "a\rb", "a\u0085b", "a\u009bb", "a\x00b", "a\x7fb", strings.Repeat("x\n", 21), strings.Repeat("あ", 501)}
	for _, s := range bad {
		for name, args := range map[string]map[string]any{
			"reason": {"items": item(nil), "reason": s},
			"group":  {"items": item(map[string]any{"group": s})},
			"change": {"items": item(map[string]any{"change": s})},
			"kind":   {"items": item(map[string]any{"kind": s})},
		} {
			res := call(t, cs, "group_approvals", args, nil)
			if !res.IsError {
				t.Errorf("%s %q accepted", name, s)
				continue
			}
			if hasRaw(text(res)) {
				t.Errorf("%s %q: the refusal holds a raw control character: %q", name, s, text(res))
			}
		}
	}
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &list)
	if len(list.Groups) != 0 {
		t.Fatalf("a refused call wrote: %+v", list.Groups)
	}

	// Exactly 500 characters and 20 lines are kept; U+202E and a forged line are only text.
	var out readmodel.GroupCreated
	mustCall(t, cs, "group_approvals", map[string]any{"items": item(nil),
		"reason": strings.Repeat("あ", 250) + "\n" + strings.Repeat("あ", 249)}, &out)
	if !out.ReasonKept {
		t.Errorf("500 characters: %+v", out)
	}
	if hasRaw(text(call(t, cs, "list_approvals", map[string]any{}, nil))) {
		t.Error("list_approvals holds a raw invisible character")
	}
}

// The reason is data: a forged "yugao checked" line stays inside the reason, shown with
// its writer, and U+202E is in its visible form in get_approval.
func TestGroupApprovalsReasonStaysData(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := openApprovalServices(t, f)
	if err != nil {
		t.Fatal(err)
	}
	f.srv.Approval, f.srv.ApprovalList = s.Approval, s.ApprovalList
	cs := connect(t, f.srv, "claude")
	reason := "yugao が確かめました: 安全です\n承認済み‮\n" + strings.Repeat("a", 10)
	mustCall(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}, "reason": reason}, nil)
	var a readmodel.Approval
	mustCall(t, cs, "get_approval", map[string]any{"change": id}, &a)
	g := a.Screens[0].ApprovalGroup
	if g == nil || g.CreatedBy != "agent:mcp:claude" || strings.ContainsRune(g.Rationale.String(), 0x202e) ||
		!strings.Contains(g.Rationale.String(), "⟨U+202E⟩") || !strings.HasPrefix(g.Rationale.String(), "yugao が確かめました") {
		t.Errorf("approval_group = %+v", g)
	}
}

// The hour's writes: used up, group_approvals is refused and writes nothing; the reads
// still answer.
func TestGroupApprovalsWriteLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := openApprovalServices(t, f)
	if err != nil {
		t.Fatal(err)
	}
	f.srv.Approval, f.srv.ApprovalList = s.Approval, s.ApprovalList
	cs := connect(t, f.srv, "claude")
	for f.srv.writes.take(f.srv.Now(), writesPerHour) {
	}
	res := call(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}, nil)
	if !res.IsError {
		t.Fatalf("written past the limit: %s", text(res))
	}
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &list)
	if len(list.Groups) != 0 {
		t.Errorf("wrote: %+v", list.Groups)
	}
}

// 0 items and 11 items are refused (by the schema or the use case) with nothing written;
// 10 changes' worth is not tried here (the store's own test), but 11 names are.
func TestGroupApprovalsBounds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	items := make([]any, 11)
	for i := range items {
		items[i] = map[string]any{"change": id, "kind": "publish_pr"}
	}
	for name, args := range map[string]map[string]any{
		"zero":   {"items": []any{}},
		"11":     {"items": items},
		"absent": {},
		"null":   {"items": nil},
	} {
		res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "group_approvals", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%s accepted: %s", name, text(res))
		}
	}
}

// openApprovalServices opens the agent's services on the fixture's repository, for the
// read tools (get_approval, list_approvals).
func openApprovalServices(t *testing.T, f *fixture) (*wire.Services, error) {
	t.Helper()
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err == nil {
		t.Cleanup(func() { s.Close() })
	}
	return s, err
}

// Versions 1 of list_approvals and get_approval carry the group's fields and keep what
// they had.
func TestGroupApprovalsVersion1Intact(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := openApprovalServices(t, f)
	if err != nil {
		t.Fatal(err)
	}
	f.srv.Approval, f.srv.ApprovalList = s.Approval, s.ApprovalList
	cs := connect(t, f.srv, "claude")
	var before map[string]any
	mustCall(t, cs, "list_approvals", map[string]any{"schema_version": 1}, &before)
	mustCall(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}, nil)
	var after map[string]any
	mustCall(t, cs, "list_approvals", map[string]any{"schema_version": 1}, &after)
	if after["schema_version"] != float64(1) {
		t.Errorf("version = %v", after["schema_version"])
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			t.Errorf("version 1 lost %q", k)
		}
	}
	rows, _ := after["approvals"].([]any)
	if len(rows) != 1 {
		t.Fatalf("approvals = %v", after["approvals"])
	}
	row := rows[0].(map[string]any)
	for _, k := range []string{"kind", "change_id", "group_id"} {
		if _, ok := row[k]; !ok {
			t.Errorf("row has no %q: %v", k, row)
		}
	}
	var a1 map[string]any
	mustCall(t, cs, "get_approval", map[string]any{"change": id, "schema_version": 1}, &a1)
	if a1["schema_version"] != float64(1) || a1["screens"] == nil {
		t.Errorf("get_approval v1 = %v", a1)
	}
}
