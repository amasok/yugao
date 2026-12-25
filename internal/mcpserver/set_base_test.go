package mcpserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// start_review tells the bases, and set_base changes the base as the agent
// (openspec/changes/archive/2026-12-25-stacked-prs tasks 7.3・7.4): the schema takes no writer, a call is one
// of the hour's writes, and the result is {"change": …}.
func TestSetBase(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	r := f.repo
	r.Git("worktree", "add", "-q", "-b", "feat/z", filepath.Join(t.TempDir(), "z"), "feat/x")
	z := strings.TrimSpace(r.Git("commit-tree", "-p", "feat/x", "-m", "z 1", "main^{tree}"))
	r.Git("update-ref", "refs/heads/feat/z", z)
	x := f.start(t)

	var out readmodel.ChangeResult
	mustCall(t, f.cs, "start_review", map[string]any{"head": "feat/z", "title": "z"}, &out)
	if c := out.BaseCandidates; out.Change.Base != "main" || len(c) != 1 || c[0].Branch != "feat/x" || c[0].Commits != 1 {
		t.Fatalf("started on %s, candidates %+v", out.Change.Base, c)
	}
	before := len(f.srv.writes.calls)
	var set readmodel.SetBaseResult
	mustCall(t, f.cs, "set_base", map[string]any{"change": out.Change.ID, "base": "feat/x"}, &set)
	if set.Change.ID != out.Change.ID || set.Change.Base != "feat/x" || set.Change.BaseOID != r.OID("feat/x") {
		t.Errorf("set: %+v", set.Change)
	}
	if got := len(f.srv.writes.calls); got != before+1 {
		t.Errorf("%d writes counted", got-before)
	}
	for name, args := range map[string]map[string]any{
		"no base":        {"change": out.Change.ID},
		"empty":          {"change": out.Change.ID, "base": ""},
		"a writer":       {"change": out.Change.ID, "base": "main", "by": "user:tui"},
		"an option":      {"change": out.Change.ID, "base": "--all"},
		"a control char": {"change": out.Change.ID, "base": "ma\x1b[2Jin"},
		"stacked on it":  {"change": x, "base": "feat/z"},
	} {
		if res := call(t, f.cs, "set_base", args, nil); !res.IsError {
			t.Errorf("%s: %s", name, text(res))
		}
	}
	got, err := f.user.Query.Summary(context.Background(), actor.UserTUI, out.Change.ID)
	if err != nil || got.Base != "feat/x" {
		t.Errorf("after the refusals: %+v, %v", got, err)
	}
}
