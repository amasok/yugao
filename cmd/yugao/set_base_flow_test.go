package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao review start` tells the bases and `review base --set` changes the base, on a real
// repository (openspec/changes/archive/2026-12-25-stacked-prs tasks 7.3・7.4): the base left out is the
// default branch as before, the thread's line that the lower layer brought goes out of
// date on the new base and the other stays, and no ref moves.
func TestCLIReviewBase(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/low", "low.go", "low\n")
	r.Branch("feat/top")
	r.Write("top.go", "top\n")
	r.Commit("top 1")
	r.Git("worktree", "add", "-q", filepath.Join(t.TempDir(), "low"), "feat/low")
	t.Chdir(r.Dir)

	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "top", "--json")
	id := started.Change.ID
	if c := started.BaseCandidates; started.Change.Base != "main" || len(c) != 1 || c[0].Branch != "feat/low" || c[0].Commits != 1 {
		t.Fatalf("started on %s, candidates %+v", started.Change.Base, c)
	}

	ctx := context.Background()
	s, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	threads := map[string]string{}
	for _, path := range []string{"low.go", "top.go"} {
		th, err := s.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Change: id, Body: "ここ", Path: path, Line: 1})
		if err != nil {
			t.Fatal(err)
		}
		threads[path] = string(th.ID)
	}
	refs := r.Git("for-each-ref") + r.Git("symbolic-ref", "HEAD") + r.Git("status", "--porcelain")
	var set readmodel.SetBaseResult
	cliJSON(t, "", &set, "review", "base", "--set", "feat/low", "--json")
	if set.Change.ID != id || set.Change.Base != "feat/low" || set.Change.BaseOID != r.OID("feat/low") {
		t.Errorf("set: %+v", set.Change)
	}
	for path, outdated := range map[string]bool{"low.go": true, "top.go": false} {
		th, err := s.Query.Thread(ctx, actor.UserTUI, threads[path])
		if err != nil {
			t.Fatal(err)
		}
		if th.Anchor == nil || th.Anchor.Outdated != outdated {
			t.Errorf("%s: %+v, want outdated %v", path, th.Anchor, outdated)
		}
	}
	if got := r.Git("for-each-ref") + r.Git("symbolic-ref", "HEAD") + r.Git("status", "--porcelain"); got != refs {
		t.Errorf("git changed:\n%s\nwas\n%s", got, refs)
	}

	// For people: the line of the start that names the nearer base, and the result.
	if err := s.Review.Close(ctx, actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}
	text, err := cliText("review", "start", "--title", "top again")
	if err != nil || !strings.Contains(text, "もっと近い base の候補: feat/low (コミット 1)") || !strings.Contains(text, "--set <候補>") {
		t.Errorf("start: %v\n%s", err, text)
	}
	if text, err = cliText("review", "base", "--set", "feat/low"); err != nil || !strings.Contains(text, "base を feat/low にしました") {
		t.Errorf("base: %v\n%s", err, text)
	}
	for _, args := range [][]string{{"review", "base"}, {"review", "base", "--set", ""}, {"review", "base", "--set", "--all"},
		{"review", "base", "--set", "feat/top"}, {"review", "base", "--set", "no/such"}} {
		if _, err := cliText(args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
