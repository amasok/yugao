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

// The stack of a change (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.3) in a real repository:
// `review show --json`, `status --json`, get_review and get_status give the same stack,
// the lines without --json say where the change is and what is next, and a change in no
// stack has no stack in its JSON.
func TestStackTheSameFromCLIAndMCP(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	r.Git("switch", "-c", "feat/y")
	r.Write("a.go", "1\ntwo\nthree\n")
	r.Commit("y")
	r.Git("switch", "main")
	r.Git("switch", "-c", "feat/alone")
	r.Write("b.go", "b\n")
	r.Commit("alone")
	t.Chdir(r.Dir)
	type started struct{ Change struct{ ID string } }
	var x, y, alone started
	cliJSON(t, "", &x, "review", "start", "--title", "x", "--head", "feat/x")
	cliJSON(t, "", &y, "review", "start", "--title", "y", "--head", "feat/y", "--base", "feat/x")
	cliJSON(t, "", &alone, "review", "start", "--title", "alone", "--head", "feat/alone")

	type shown struct {
		Change map[string]json.RawMessage `json:"change"`
	}
	var show shown
	cliJSON(t, "", &show, "review", "show", "feat/y")
	var st struct {
		Trunk    string
		Size     int
		Position int
		Loose    int
		GitHub   int `json:"github"`
		Layers   []struct {
			Position int
			ChangeID string `json:"change_id"`
			Head     string
			Section  string
			Link     string
			State    string
			Here     bool
			Stale    string
		}
		Next struct {
			Kind  string
			Layer int
		}
	}
	if err := json.Unmarshal(show.Change["stack"], &st); err != nil {
		t.Fatalf("review show --json has no stack: %v\n%s", err, show.Change["stack"])
	}
	if st.Trunk != "main" || st.Size != 2 || st.Position != 2 || st.Loose != 1 || st.GitHub != 0 || len(st.Layers) != 2 {
		t.Fatalf("stack = %+v", st)
	}
	if top, bottom := st.Layers[0], st.Layers[1]; top.ChangeID != y.Change.ID || !top.Here || top.Link != "base" || top.Section != "local" || top.State != "before_pr" ||
		bottom.ChangeID != x.Change.ID || bottom.Here || bottom.Link != "" || bottom.Head != "feat/x" || top.Stale != "" || bottom.Stale != "" {
		t.Errorf("layers = %+v", st.Layers)
	}
	if st.Next.Kind != "publish" || st.Next.Layer != 1 {
		t.Errorf("next = %+v", st.Next)
	}
	var one shown
	cliJSON(t, "", &one, "review", "show", "feat/alone")
	if _, has := one.Change["stack"]; has {
		t.Errorf("a change in no stack has one: %s", one.Change["stack"])
	}

	// status: the rows of the two layers have the same stack, each seen from its layer.
	var status struct {
		Repos []struct {
			Rows []struct {
				ChangeID string          `json:"change_id"`
				Stack    json.RawMessage `json:"stack"`
			}
		}
	}
	cliJSON(t, "", &status, "status")
	rows := map[string]json.RawMessage{}
	for _, repo := range status.Repos {
		for _, row := range repo.Rows {
			rows[row.ChangeID] = row.Stack
		}
	}
	same := func(a, b json.RawMessage) bool {
		var va, vb any
		return json.Unmarshal(a, &va) == nil && json.Unmarshal(b, &vb) == nil && reflect.DeepEqual(va, vb)
	}
	if len(rows) != 3 || !same(rows[y.Change.ID], show.Change["stack"]) || len(rows[x.Change.ID]) == 0 || len(rows[alone.Change.ID]) != 0 {
		t.Errorf("status rows:\n%s\nreview show:\n%s", rows, show.Change["stack"])
	}

	// The lines without --json.
	for _, args := range [][]string{{"review", "show", "feat/y"}, {"status"}} {
		out, _, err := run(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"重なり 2/2 (土台 main・base でつないだだけのつなぎ目 1)", "次: 1 段目の PR を出す"} {
			if !strings.Contains(out, want) {
				t.Errorf("yugao %s has no %q:\n%s", strings.Join(args, " "), want, out)
			}
		}
	}
	if out, _, err := run(t, "review", "show", "feat/alone"); err != nil || strings.Contains(out, "重なり") {
		t.Errorf("a change in no stack: %v\n%s", err, out)
	}

	// The MCP server gives the same.
	ctx := context.Background()
	s, err := wire.OpenMCP(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := &mcpserver.Server{Review: s.Review, Query: s.Query, Approval: s.Approval, Version: "test"}
	setHome(srv, s)
	sv, ct := mcp.NewInMemoryTransports()
	ss, err := srv.New().Connect(ctx, sv, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "x", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	var got shown
	if err := json.Unmarshal([]byte(mcpCall(t, cs, "get_review", map[string]any{"change": "feat/y"})), &got); err != nil {
		t.Fatal(err)
	}
	if !same(got.Change["stack"], show.Change["stack"]) {
		t.Errorf("get_review:\n%s\nreview show:\n%s", got.Change["stack"], show.Change["stack"])
	}
	status.Repos = nil
	if err := json.Unmarshal([]byte(mcpCall(t, cs, "get_status", nil)), &status); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, repo := range status.Repos {
		for _, row := range repo.Rows {
			n++
			if !same(row.Stack, rows[row.ChangeID]) && !(len(row.Stack) == 0 && len(rows[row.ChangeID]) == 0) {
				t.Errorf("get_status %s:\n%s\nstatus:\n%s", row.ChangeID, row.Stack, rows[row.ChangeID])
			}
		}
	}
	if n != 3 {
		t.Errorf("get_status has %d rows", n)
	}
}
