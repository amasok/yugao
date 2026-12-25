package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// list_approvals (openspec/changes/archive/2026-12-14-approval-list design.md 1 章, design-output.md 5 章
// MCP): the shape of `yugao approval list --json` run inside the repository, the
// server's repository only, read only, said to be read only, counted as no write.
func TestListApprovals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	// Another repository with a change of its own, registered next to the server's.
	other := newFixture(t, "claude-code", "1\n2\n3\nfour\n5\n")
	otherID := other.start(t)
	reg := workspace.NewRegistry(xdg.ConfigDir(f.env), env.Get(f.env, "HOME"))
	for _, e := range []workspace.Entry{{GitHub: "acme/api", Path: f.repo.Dir}, {GitHub: "acme/other", Path: other.repo.Dir}} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	s, err := wire.OpenMCP(ctx, f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	cs := connect(t, f.srv, "claude-code")

	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	if l.SchemaVersion != 3 || l.Mode != readmodel.StatusRepo || len(l.Repos) != 1 || l.Repos[0].Scope != "acme/api" ||
		l.Repos[0].Status != readmodel.CrossOK || l.Note != "" || len(l.Approvals) == 0 {
		t.Fatalf("list = %+v", l)
	}
	found := false
	for _, it := range l.Approvals {
		if it.ChangeID == id {
			found = true
		}
		if it.ChangeID == otherID || it.Scope == "acme/other" || it.CheckedGit {
			t.Errorf("item = %+v", it)
		}
	}
	if !found {
		t.Errorf("the change %s is not listed: %+v", id, l.Approvals)
	}

	// The same as the CLI's `approval list --json` inside the repository, but for read_at.
	cli, err := wire.OpenApprovalList(ctx, f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	direct, err := cli.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	direct.ReadAt = l.ReadAt
	x, _ := json.Marshal(l)
	y, _ := json.Marshal(direct)
	if string(x) != string(y) {
		t.Errorf("list_approvals = %s\napproval list = %s", x, y)
	}
	for _, w := range []string{f.repo.Dir, other.repo.Dir, "acme/other", otherID, env.Get(f.env, "HOME"), "fingerprint"} {
		if strings.Contains(string(x), w) {
			t.Errorf("list_approvals shows %q: %s", w, x)
		}
	}

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, tl := range tools.Tools {
		if tl.Name != "list_approvals" {
			continue
		}
		seen = true
		// Only the schema's version and the lane's filter (#221), and they may be left out
		// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 5 章): no path, folder or repository.
		in, _ := json.Marshal(tl.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		_ = json.Unmarshal(in, &schema)
		if !strings.Contains(tl.Description, "読むだけ") || tl.Annotations == nil || !tl.Annotations.ReadOnlyHint ||
			len(schema.Properties) != 2 || schema.Properties["schema_version"] == nil || schema.Properties["lane"] == nil ||
			len(schema.Required) != 0 {
			t.Errorf("list_approvals = %+v, input %s", tl, in)
		}
	}
	if !seen {
		t.Error("no list_approvals")
	}

	// The hour's writes used up (more than 700 calls would meet): list_approvals is still
	// answered (it is no write), and the store does not change.
	db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
	before := fileSum(t, db)
	for f.srv.writes.take(f.srv.Now(), writesPerHour) {
	}
	if res := call(t, cs, "add_comment", map[string]any{"change": id, "body": "x"}, nil); !res.IsError {
		t.Fatalf("the writes are not used up: %s", text(res))
	}
	for i := range 5 {
		if res := call(t, cs, "list_approvals", map[string]any{}, nil); res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if fileSum(t, db) != before {
		t.Error("yugao.db changed")
	}
}

// A server outside any registration lists its changes without a scope or web_path, and
// says why in note (design-output.md 2.2).
func TestListApprovalsUnregistered(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	cs := connect(t, f.srv, "claude-code")
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &l)
	if l.Mode != readmodel.StatusRepo || l.Note == "" || len(l.Repos) != 1 || l.Repos[0].Scope != "" || len(l.Approvals) != 1 ||
		l.Approvals[0].ChangeID != id || l.Approvals[0].Scope != "" || l.Approvals[0].WebPath != "" {
		t.Fatalf("list = %+v", l)
	}
}

// A server given no list says so as the tool's error.
func TestListApprovalsNone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	if res := call(t, f.cs, "list_approvals", map[string]any{}, nil); !res.IsError {
		t.Errorf("no list = %s", text(res))
	}
}

// schema_version (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章): 1 is written as asked;
// anything but 1 and 2 is an input error.
func TestListApprovalsSchemaVersion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	cs := connect(t, f.srv, "claude-code")
	var l readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{"schema_version": 1}, &l)
	if l.SchemaVersion != 1 || len(l.Approvals) != 1 {
		t.Errorf("v1 = %+v", l)
	}
	if res := call(t, cs, "list_approvals", map[string]any{"schema_version": 7}, nil); !res.IsError ||
		!strings.Contains(text(res), "schema_version") {
		t.Errorf("schema_version 7 = %s", text(res))
	}
}

// update_description's discard is not given with title or body (design-ui.md 5 章), and
// before the pull request is made there is no proposal to take away.
func TestUpdateDescriptionDiscard(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if res := call(t, f.cs, "update_description", map[string]any{"change": id, "discard": true, "title": "x"}, nil); !res.IsError ||
		!strings.Contains(text(res), "discard") {
		t.Errorf("discard with title = %s", text(res))
	}
	if res := call(t, f.cs, "update_description", map[string]any{"change": id, "discard": true}, nil); !res.IsError {
		t.Errorf("discard before the PR = %s", text(res))
	}
	var r readmodel.DescribeResult
	mustCall(t, f.cs, "update_description", map[string]any{"change": id, "title": "新しい題"}, &r)
	if r.Change.Title != "新しい題" || r.Edit != nil || r.NextAction != "" {
		t.Errorf("before the PR = %+v", r)
	}
}

// A server that cannot read the list says so in its language (#230): the error is a pair.
func TestListApprovalsUnavailableInServerLang(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		srv := &Server{Agent: f.srv.Agent, Version: "test", Lang: l}
		res := call(t, connect(t, srv, "claude-code"), "list_approvals", map[string]any{}, nil)
		if want := i18n.Message(l, i18n.Errorf(tNoApprovalList)); !res.IsError || !strings.Contains(text(res), want) {
			t.Errorf("%v: %s (want %q)", l, text(res), want)
		}
	}
	if got := i18n.Message(i18n.En, errNoApprovalList); got != "This server cannot read the list of approvals waiting" {
		t.Errorf("en = %q", got)
	}
}
