package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What the row asked for (a change, another person's PR) follows a bare repository's
// worktree chosen when its store is migrated first (y) or made first (y): it is not lost
// on the way (design-tui.md 3 章).
func TestBareWorktreeChoiceKeepsTheRequest(t *testing.T) {
	t.Parallel()
	asked := enterReq{change: "c-7", pr: 12, label: "#12", expect: "o/n"}
	row := readmodel.WorktreeRow{Dir: termsafe.VisibleText("main"), Branch: termsafe.VisibleText("main"),
		Open: termsafe.VisibleText("/w/main")}
	for _, st := range []string{readmodel.CrossOlder, readmodel.CrossNoData} {
		var how WorktreeEnter
		c := newCrossAll(context.Background(), CrossOptions{
			EnterWorktree: func(_ context.Context, _, _ string, h WorktreeEnter) (Options, func() error, error) {
				how = h
				return Options{}, nil, nil
			}})

		l := readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{row}, GitDir: termsafe.VisibleText(".git"),
			Store: readmodel.CrossRepo{Status: st, Version: 1}}
		_ = c.wtChosen("k", l, row, wtFollow{req: asked})
		var cmd tea.Cmd
		switch st {
		case readmodel.CrossOlder:
			if c.mig == nil {
				t.Fatal("older: no migration asked")
			}
			cmd = c.migKey("y")
		case readmodel.CrossNoData:
			if c.confirm == nil {
				t.Fatal("none: no confirmation")
			}
			cmd = c.confirm.yes()
		}
		if cmd == nil {
			t.Fatalf("%s: y did not go in", st)
		}
		em, ok := cmd().(enteredMsg)
		if !ok {
			t.Fatalf("%s: not an enteredMsg", st)
		}
		got := em.req
		if got.change != asked.change || got.pr != asked.pr || got.label != asked.label || got.expect != asked.expect {
			t.Errorf("%s: the request became %+v, want %+v", st, got, asked)
		}
		if got.wt != "/w/main" || got.name != "k" {
			t.Errorf("%s: wt %q name %q", st, got.wt, got.name)
		}
		if st == readmodel.CrossOlder && (!how.Migrate || how.From != 1) {
			t.Errorf("older: how = %+v", how)
		}
		if st == readmodel.CrossNoData && !how.Create {
			t.Errorf("none: how = %+v", how)
		}
	}
}
