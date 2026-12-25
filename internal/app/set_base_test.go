package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What a change may be stacked on, changing its base before its pull request, and starting
// layers together (openspec/changes/archive/2026-12-25-stacked-prs tasks 7), on the fake git: main, feat/x (a
// change), feat/y (a change on it), and what the tests put over them.

// branchOn makes branch with one commit on on's head.
func (f *stackFix) branchOn(branch, on string) string {
	f.git.setBranch(branch, f.git.oid(on))
	return f.git.commit(branch, branch+" の題")
}

func (f *stackFix) text(s string) termsafe.Text { return termsafe.TextOf(s) }

// entries are the store's layers, as the cross-repo view has them.
func (f *stackFix) entries(t *testing.T) []readmodel.StackEntry {
	t.Helper()
	var out []readmodel.StackEntry
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		var err error
		out, err = stackEntries(tx, f.clock.Now(), nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func near(b readmodel.BaseChoices) string {
	var out []string
	for _, c := range b.Near() {
		out = append(out, fmt.Sprintf("%s %d", c.Branch, c.Commits))
	}
	return strings.Join(out, ", ")
}

// The candidates are the branches in the middle of the head's history that are a change's
// or checked out in a worktree, the nearest first; the trunk is last and never among those
// told to the agents.
func TestBaseCandidatesNearestFirst(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.branchOn("feat/z", "feat/y")
	f.git.commit("feat/z", "z 2")
	f.git.worktrees = map[string]bool{"feat/z": true}
	f.branchOn("feat/w", "feat/z")
	f.git.setBranch("old/tag", f.git.oid("feat/y")) // no change, no worktree
	f.git.setBranch("same", f.git.oid("feat/w"))    // the head itself
	f.git.worktrees["same"] = true
	b, err := PlannedBases(context.Background(), f.git, "feat/w", f.entries(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := near(b); got != "feat/z 1, feat/y 3, feat/x 4" {
		t.Errorf("candidates: %s", got)
	}
	last := b.List[len(b.List)-1]
	if !last.Trunk || last.Branch != "main" || last.Commits != 5 {
		t.Errorf("the last = %+v", last)
	}
	// What is under each: a change's own base, else the next candidate; only feat/z is not
	// in yugao.
	for branch, under := range map[string]string{"feat/z": "feat/y", "feat/y": "feat/x", "feat/x": "main"} {
		c, _ := b.Of(f.text(branch))
		if c.Under.String() != under || c.Known() != (branch != "feat/z") {
			t.Errorf("%s: %+v", branch, c)
		}
	}
	if below := b.Below(f.text("feat/z")); len(below) != 1 || below[0].Branch != "feat/z" {
		t.Errorf("to start together: %+v", below)
	}
	if below := b.Below(f.text("feat/y")); len(below) != 0 {
		t.Errorf("under a change: %+v", below)
	}
}

// At most five, and a name git's check refuses is none.
func TestBaseCandidatesLimit(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.git.worktrees = map[string]bool{}
	on := "feat/y"
	for i := range 8 {
		b := fmt.Sprintf("s/%d", i)
		f.branchOn(b, on)
		f.git.worktrees[b] = true
		on = b
	}
	f.git.setBranch("-evil", f.git.oid("s/6"))
	f.git.worktrees["-evil"] = true
	b, err := PlannedBases(context.Background(), f.git, "s/7", f.entries(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := near(b); got != "s/6 1, s/5 2, s/4 3, s/3 4, s/2 5" {
		t.Errorf("candidates: %s", got)
	}
}

// The lower layer rebased is not in the history any more: no candidate, the trunk only.
func TestBaseCandidatesLowerRebased(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.git.setBranch("feat/x", f.git.oid("main"))
	f.git.commit("feat/x", "x rebased")
	b, err := PlannedBases(context.Background(), f.git, "feat/y", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Near()) != 0 || len(b.List) != 1 || !b.List[0].Trunk {
		t.Errorf("choices = %+v", b.List)
	}
	// Seen from the change, its base now is there, marked, and is none of the agents'.
	c, err := f.query.BaseChoices(context.Background(), pubUser, string(f.y.ID), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.List) != 2 || !c.List[0].Current || !c.List[0].Far || c.List[0].Branch != "feat/x" || len(c.Near()) != 0 {
		t.Errorf("the change's = %+v", c.List)
	}
	if _, ok := c.Nearer(); ok {
		t.Error("a base not in the history is told as nearer")
	}
}

// The base now is told as git has it, with no change nor worktree of its own: in its place
// by nearness with its title, also when five are nearer; one with nothing past the trunk is
// in the history, though none of the candidates.
func TestBaseChoicesCurrentPlainBranch(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.branchOn("feat/plain", "feat/y")
	f.branchOn("feat/top", "feat/plain")
	f.git.setBranch("feat/empty", f.git.oid("main"))
	top := f.start(t, "feat/top", "feat/plain")
	choices := func() readmodel.BaseChoices {
		b, err := f.query.BaseChoices(context.Background(), pubUser, string(top.ID), true)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := choices()
	if c := b.List[0]; c.Branch != "feat/plain" || !c.Current || c.Far || c.Commits != 1 || c.Title != "feat/plain の題" {
		t.Errorf("the base now = %+v", c)
	}
	if got := near(b); got != "feat/plain 1, feat/y 2, feat/x 3" {
		t.Errorf("candidates: %s", got)
	}

	on := "feat/top"
	f.git.worktrees = map[string]bool{}
	for i := range 6 {
		s := fmt.Sprintf("s/%d", i)
		f.branchOn(s, on)
		f.git.worktrees[s], on = true, s
	}
	far := f.start(t, "s/5", "feat/plain")
	top = far
	if got := near(choices()); got != "s/4 1, s/3 2, s/2 3, s/1 4, feat/plain 7" {
		t.Errorf("with the base now the sixth or more: %s", got)
	}
	if _, err := f.review.SetBase(context.Background(), pubUser, string(far.ID), "feat/empty"); err != nil {
		t.Fatal(err)
	}
	c, ok := choices().Of(f.text("feat/empty"))
	if !ok || !c.Current || !c.Far || !c.InHistory {
		t.Errorf("a base with nothing past the trunk = %+v", c)
	}
}

// The lower layer rebased here and not pushed yet is a candidate: the remote's branch is
// out of the history, the local one is in its middle.
func TestBaseCandidatesUnpushedRewrite(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.git.setTracking("origin/feat/x", f.git.oid("feat/x"))
	f.git.setBranch("feat/x", f.git.oid("main"))
	f.git.commit("feat/x", "x again")
	f.branchOn("feat/new", "feat/x")
	b, err := PlannedBases(context.Background(), f.git, "feat/new", f.entries(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := near(b); got != "feat/x 1" || !b.List[0].Unpushed || !b.List[0].Sized {
		t.Errorf("candidates: %s, %+v", got, b.List)
	}
	if b.List[len(b.List)-1].Unpushed {
		t.Error("the trunk is marked")
	}
}

// base_candidates has the branch and the commits only.
func TestBaseCandidateJSON(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(readmodel.ChangeResult{BaseCandidates: []readmodel.BaseCandidate{
		{Branch: "feat/x", Commits: 2, Title: "t", ChangeID: "c", Number: 3, Under: "main", Current: true}}})
	if err != nil || !strings.Contains(string(b), `"base_candidates":[{"branch":"feat/x","commits":2}]`) {
		t.Errorf("%s %v", b, err)
	}
	if b, _ := json.Marshal(readmodel.ChangeResult{}); strings.Contains(string(b), "base_candidates") {
		t.Errorf("none: %s", b)
	}
}

// The agent and the user change the base before the pull request: the merge base, the
// lower layer's head and the places of the threads are read again.
func TestSetBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.branchOn("feat/z", "feat/y")
	z := f.start(t, "feat/z", "")
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(z.ID), Body: "42", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		by          actor.Actor
		base, under string
	}{{pubAgent, "feat/y", f.git.oid("feat/y")}, {pubUser, "feat/x", x}} {
		c, err := f.review.SetBase(ctx, tc.by, string(z.ID), tc.base)
		if err != nil {
			t.Fatalf("%s: %v", tc.base, err)
		}
		got := f.change(t, z.ID)
		if got.BaseBranch != tc.base || got.BaseOID != tc.under || got.UnderOID != tc.under || got.UnderRewritten || c.BaseOID != got.BaseOID ||
			got.HeadOID != f.git.oid("feat/z") {
			t.Errorf("on %s: %+v", tc.base, got)
		}
	}
	// (The fake's diff from another base than the trunk's has no a.go.)
	d, err := f.query.Thread(ctx, pubUser, string(th.ID))
	if err != nil {
		t.Fatal(err)
	}
	if d.Anchor == nil || !d.Anchor.Outdated {
		t.Errorf("the thread's place was not read again: %+v", d)
	}
	// Back on the trunk; no lower layer is kept.
	if _, err := f.review.SetBase(ctx, pubUser, string(z.ID), "main"); err != nil {
		t.Fatal(err)
	}
	if got := f.change(t, z.ID); got.BaseBranch != "main" || got.BaseOID != z.BaseOID {
		t.Errorf("back on main: %+v", got)
	}
}

// The base it has already writes nothing.
func TestSetBaseSameWritesNothing(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	before := f.change(t, f.y.ID)
	if _, err := f.review.SetBase(context.Background(), pubAgent, string(f.y.ID), "feat/x"); err != nil {
		t.Fatal(err)
	}
	if after := f.change(t, f.y.ID); !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("written: %v -> %v", before.UpdatedAt, after.UpdatedAt)
	}
}

// What is refused, with nothing written: a pull request, a closed change, a base stacked on
// the change, its own branch, a name git refuses, one that is nowhere, one that leaves no
// commit, and none.
func TestSetBaseRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name, base string
		prep       func(t *testing.T, f *stackFix)
		want       error
	}{
		{"published", "main", func(t *testing.T, f *stackFix) { f.pullOf(t, f.y.ID, 7, review.PROpen, f.git.oid("feat/y")) }, review.ErrBasePublished},
		{"closed", "main", func(t *testing.T, f *stackFix) {
			if err := f.review.Close(ctx, pubUser, string(f.y.ID)); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"stacked on it", "feat/z", func(t *testing.T, f *stackFix) {
			f.branchOn("feat/z", "feat/y")
			f.start(t, "feat/z", "feat/y")
		}, nil},
		{"its own branch", "feat/y", nil, review.ErrSameBranch},
		{"an option", "--upload-pack=x", nil, nil},
		{"a path up", "../../x", nil, nil},
		{"nowhere", "no/such", nil, nil},
		{"no commit left", "feat/same", func(_ *testing.T, f *stackFix) { f.git.setBranch("feat/same", f.git.oid("feat/y")) }, review.ErrNoCommits},
		{"none", "", nil, errSetBaseNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newStackFix(t)
			if tc.prep != nil {
				tc.prep(t, f)
			}
			before := f.change(t, f.y.ID)
			for _, by := range []actor.Actor{pubAgent, pubUser} {
				_, err := f.review.SetBase(ctx, by, string(f.y.ID), tc.base)
				if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
					t.Errorf("%s: err = %v", by, err)
				}
			}
			if after := f.change(t, f.y.ID); after.BaseBranch != before.BaseBranch || after.BaseOID != before.BaseOID || after.UnderOID != before.UnderOID {
				t.Errorf("written: %+v", after)
			}
		})
	}
}

// Nobody changes the base under an approval not finished, and a confirmation screen opened
// on the base before does not approve.
func TestSetBaseAndApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stacked := func(t *testing.T) *pubFix {
		f := newPubFix(t)
		f.git.setBranch("feat/low", f.git.oid("feat/x"))
		f.git.setTracking("origin/feat/low", f.git.oid("feat/x"))
		f.git.commit("feat/x", "over low")
		return f
	}
	f := stacked(t)
	f.approve(t)
	for _, by := range []actor.Actor{pubAgent, pubUser} {
		if _, err := f.review.SetBase(ctx, by, f.change, "feat/low"); !errors.Is(err, ErrSetBaseUnfinished) {
			t.Errorf("%s with an approval: err = %v", by, err)
		}
	}
	f = stacked(t)
	in := pubApproveInput(f.prepare(t))
	if _, err := f.review.SetBase(ctx, pubAgent, f.change, "feat/low"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, in); !errors.Is(err, ErrChanged) {
		t.Errorf("approved on the base before: err = %v", err)
	}
}

// A refresh that read the change before its base was changed does not write over it, though
// the head and the merge base are the same.
func TestSetBaseAgainstARefresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.git.setBranch("feat/x2", f.git.oid("feat/x")) // the same merge base
	f.git.commit("feat/y", "y 2")
	p, err := refreshPlanOn(ctx, testStore{f.st}, f.git, "origin", f.y.ID, nil, "")
	if err != nil || !p.write {
		t.Fatalf("plan %+v, %v", p, err)
	}
	if _, err := f.review.SetBase(ctx, pubAgent, string(f.y.ID), "feat/x2"); err != nil {
		t.Fatal(err)
	}
	p.from.HeadOID = f.change(t, f.y.ID).HeadOID // (only the base differs)
	err = testStore{f.st}.Update(ctx, func(tx Tx) error { return p.apply(tx, pubAgent, f.clock.Now()) })
	if !errors.Is(err, errRetry) {
		t.Errorf("the plan of the base before was written: %v", err)
	}
}

// Layers started together: from the bottom up, each on its base; one that is there already
// is passed over; the first failure ends it and what was started stays.
func TestStartStack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.branchOn("feat/a", "feat/y")
	f.branchOn("feat/b", "feat/a")
	in := StartStackInput{StartInput: StartInput{Head: "feat/b", Base: "feat/a", Title: "b"},
		Lower: []StartInput{{Head: "feat/y", Base: "feat/x", Title: "y"}, {Head: "feat/a", Base: "feat/y", Title: "a"}}}
	c, started, err := f.review.StartStack(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadBranch != "feat/b" || c.BaseBranch != "feat/a" || c.CreatedBy != pubUser || strings.Join(started, ",") != "feat/a" {
		t.Errorf("change %+v, started %v", c, started)
	}

	f = newStackFix(t)
	f.branchOn("feat/a", "feat/y")
	f.branchOn("feat/b", "feat/a")
	in.Lower = []StartInput{{Head: "feat/a", Base: "feat/y", Title: "a"}, {Head: "feat/gone", Base: "feat/a", Title: "gone"}}
	_, started, err = f.review.StartStack(ctx, pubUser, in)
	if err == nil || strings.Join(started, ",") != "feat/a" {
		t.Errorf("started %v, err %v", started, err)
	}
	heads := map[string]bool{}
	for _, e := range f.entries(t) {
		heads[e.Node.Head] = true
	}
	if !heads["feat/a"] || heads["feat/b"] {
		t.Errorf("in the store: %v", heads)
	}
	in.Lower = make([]StartInput, review.MaxBaseCandidates+1)
	if _, _, err := f.review.StartStack(ctx, pubUser, in); err == nil {
		t.Error("more layers than the screen offers")
	}
}
