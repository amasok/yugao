package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// get_status {author} (openspec/changes/archive/2026-12-10-cross-organize/design.md 6 章): @me keeps the
// user's changes, a login another's rows only, and a value of another form is an
// argument's error.
func TestGetStatusAuthor(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var me readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"author": "@me"}, &me)
	if me.Filter == nil || me.Filter.Author != readmodel.AuthorMe || me.Filter.Repo != "" ||
		len(me.Repos) != 1 || len(me.Repos[0].Rows) != 1 || me.Repos[0].Rows[0].ChangeID != id {
		t.Fatalf("@me = %+v", me)
	}
	var alice readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"author": "alice"}, &alice)
	if alice.Filter == nil || alice.Filter.Author != "alice" || len(alice.Repos) != 0 || alice.Totals.Changes != 0 {
		t.Fatalf("alice = %+v", alice)
	}
	for _, bad := range []string{"-x", "a b", "x[bot]", strings.Repeat("a", 40), "\x1b[31m"} {
		if res := call(t, cs, "get_status", map[string]any{"author": bad}, nil); !res.IsError {
			t.Errorf("author %q = %s", bad, text(res))
		}
	}

	// Check get_status tool description mentions reviews.mine and starting in TUI.
	toolsRes, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range toolsRes.Tools {
		if tool.Name == "get_status" && (!strings.Contains(tool.Description, "reviews.mine") || !strings.Contains(tool.Description, "TUI")) {
			t.Errorf("get_status description missing mine/TUI: %s", tool.Description)
		}
	}
}
