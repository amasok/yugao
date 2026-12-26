package wire

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The bases of a planned branch made on another worktree's, read before any store is
// opened, and the two started together from the screen's answer (openspec/changes/archive/
// 2026-12-25-stacked-prs tasks 7.1・7.2). A repository with no store gets none by the reading.
func TestPlannedBasesAndStart(t *testing.T) {
	t.Parallel()
	f, cs := plannedCross(t)
	web := filepath.Join(f.folder, "web")
	r := gitfixture.At(t, web)
	r.Git("worktree", "add", "-q", "-b", "feat/up", filepath.Join(".worktrees", "up"), "feat/search")
	up := gitfixture.At(t, filepath.Join(web, ".worktrees", "up"))
	up.Write("up.txt", "up\n")
	up.Commit("up 1")

	b, err := cs.PlannedBases(ctx, web, ".worktrees/up", "feat/up", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.List) != 2 || b.List[0].Branch != "feat/search" || b.List[0].Commits != 1 || !b.List[0].Sized || b.List[0].Added != 1 ||
		!b.List[1].Trunk || b.List[1].Commits != 2 || b.Title != "up 1" {
		t.Errorf("bases = %+v", b)
	}
	if below := b.Below("feat/search"); len(below) != 1 || below[0].Under != "main" {
		t.Errorf("to start together: %+v", below)
	}
	if _, err := Open(ctx, web, WithEnv(tenv(t)), WithoutMigrate()); err == nil {
		t.Error("reading the bases made a store")
	}
	if _, err := cs.PlannedBases(ctx, web, ".worktrees/up", "feat/search", nil); !errors.Is(err, app.ErrBranchChanged) {
		t.Errorf("another branch than the worktree's: %v", err)
	}
	// A base that is nowhere is refused before the store is made.
	if _, err := cs.OpenPlannedOn(ctx, web, ".worktrees/up", "feat/up", "no/such", true); err == nil {
		t.Error("started on a base that is nowhere")
	}
	// So is one in another case than its branch, which starting the review would refuse.
	if s, err := cs.OpenPlannedOn(ctx, web, ".worktrees/up", "feat/up", "feat/SEARCH", true); err == nil {
		s.Close()
		t.Error("opened to start on a base in another case")
	}
	assertNoYugaoDir(t, web)

	s, err := cs.OpenPlannedOn(ctx, web, ".worktrees/up", "feat/up", "feat/search", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, started, err := s.Review.StartStack(ctx, actor.UserTUI, app.StartStackInput{
		StartInput: app.StartInput{Head: "feat/up", Base: "feat/search", Title: "feat/up"},
		Lower:      []app.StartInput{{Head: "feat/search", Base: "main", Title: "feat/search"}}})
	if err != nil || len(started) != 1 || c.BaseBranch != "feat/search" || c.BaseOID != r.OID("feat/search") {
		t.Errorf("started %v, %+v, %v", started, c, err)
	}
}
