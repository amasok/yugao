package main

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// A lower layer rewritten: `review show` and `status` say the same reason
// (openspec/changes/archive/2026-12-25-stacked-prs tasks.md 3: the same from every entry).
func TestStackStaleSameAttack(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	r.Git("switch", "-c", "feat/y")
	r.Write("b.go", "y\n")
	r.Commit("y")
	t.Chdir(r.Dir)
	type started struct{ Change struct{ ID string } }
	var x, y started
	cliJSON(t, "", &x, "review", "start", "--title", "x", "--head", "feat/x")
	cliJSON(t, "", &y, "review", "start", "--title", "y", "--head", "feat/y", "--base", "feat/x")
	type layer struct {
		ChangeID string `json:"change_id"`
		Stale    string
	}
	type shown struct {
		Change struct {
			Stack struct{ Layers []layer }
		}
	}
	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	// reread has the change read again, as the agent's request for a review does.
	reread := func(branch, path string, line int) {
		t.Helper()
		if _, err := user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Change: branch, Body: "c", Path: path, Line: line}); err != nil {
			t.Fatal(err)
		}
		if _, err := user.Review.HandOff(ctx, actor.UserTUI, branch); err != nil {
			t.Fatal(err)
		}
		var v any
		cliJSON(t, "", &v, "review", "request", branch, "--message", "m")
	}
	// The first reading records the lower head in y's history.
	reread("feat/y", "b.go", 1)

	r.Git("switch", "feat/x")
	r.Git("commit", "--amend", "-m", "x rewritten")
	r.Git("switch", "main")
	reread("feat/x", "a.go", 2)
	var show shown
	cliJSON(t, "", &show, "review", "show", "feat/y")
	var status struct {
		Repos []struct {
			Rows []struct {
				ChangeID string `json:"change_id"`
				Stack    struct{ Layers []layer }
			}
		}
	}
	cliJSON(t, "", &status, "status")

	staleOfY := func(ls []layer) string {
		for _, l := range ls {
			if l.ChangeID == y.Change.ID {
				return l.Stale
			}
		}
		t.Fatalf("y is not among %+v", ls)
		return ""
	}
	want := staleOfY(show.Change.Stack.Layers)
	if want != "lower_rewritten" {
		t.Errorf("review show: stale %q, want lower_rewritten", want)
	}
	for _, repo := range status.Repos {
		for _, row := range repo.Rows {
			if row.ChangeID == y.Change.ID {
				if got := staleOfY(row.Stack.Layers); got != want {
					t.Errorf("status says %q, review show %q", got, want)
				}
			}
		}
	}
}
