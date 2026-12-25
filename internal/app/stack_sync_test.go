package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// A sync records GitHub's stack of the pull request as that reading gave it, and takes it
// away when GitHub has it in none any more (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1).
// The trunk gone ahead of a GitHub stack is read off the snapshot's merge state.
func TestStackSyncRecordsGitHubStack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	stackOf := func() review.StackRef {
		t.Helper()
		var c review.Change
		if err := f.st.View(ctx, func(tx *store.Tx) error {
			var err error
			c, err = tx.Change(review.ChangeID(f.change))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return c.Stack
	}
	syncNow := func() {
		t.Helper()
		if _, err := f.sync.SyncPR(ctx, pubUser, f.change, SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	syncNow()
	if got := stackOf(); got != (review.StackRef{}) {
		t.Fatalf("a pull request in no stack: %+v", got)
	}
	want := review.StackRef{Number: 40, Position: 1, Size: 2}
	f.edit(1, func(r *review.PRRead) { r.Stack = want; r.Snapshot.MergeState = review.MergeStateBehind })
	syncNow()
	if got := stackOf(); got != want {
		t.Fatalf("stack %+v, want %+v", got, want)
	}
	// A change of one's own on it makes the two a stack: the bottom is behind its trunk.
	f.git.setBranch("feat/y", f.git.oid("feat/x"))
	f.git.commit("feat/y", "y 1")
	y, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Base: "feat/x", Title: "y"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.query.Detail(ctx, pubAgent, string(y.ID))
	if err != nil {
		t.Fatal(err)
	}
	s := d.Stack
	if s == nil || s.Size != 2 || s.Position != 2 || s.GitHub != 0 || s.Loose != 1 {
		t.Fatalf("%+v", s)
	}
	if lo := s.Layers[1]; lo.Stale != review.StaleTrunkMoved || lo.Number != 1 || lo.Section != readmodel.StackSectionMine || lo.State != readmodel.StackOpen {
		t.Errorf("the bottom: %+v", lo)
	}
	if s.Next != (readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1, Number: 1}) {
		t.Errorf("next: %+v", s.Next)
	}
	// GitHub has it in no stack any more.
	f.edit(1, func(r *review.PRRead) { r.Stack = review.StackRef{} })
	syncNow()
	if got := stackOf(); got != (review.StackRef{}) {
		t.Errorf("the stack stays: %+v", got)
	}
	if d, err = f.query.Detail(ctx, pubAgent, string(y.ID)); err != nil || d.Stack == nil || d.Stack.Layers[1].Stale != "" {
		t.Errorf("behind, in no GitHub stack: %+v, %v", d.Stack, err)
	}
}
