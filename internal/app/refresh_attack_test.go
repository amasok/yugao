package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The fix commits and the diffs of a change, attacked, on refGit and the real store.

// Many trailers (more than the cap) and hostile values: few warnings, none with a raw
// control or direction character, and nothing is linked.
func TestAttackManyTrailers(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	var many []string
	for i := 0; i < 6000; i++ {
		many = append(many, fmt.Sprintf("th_\x1b[31m‮%05d", i))
	}
	f.fix("fix", many...)
	w := f.request(t)
	if len(w) == 0 || len(w) > 25 {
		t.Fatalf("%d warnings", len(w))
	}
	for _, x := range w {
		if strings.ContainsAny(x, "\x1b‮") {
			t.Fatalf("raw control character: %q", x)
		}
	}
	if got := f.thread(t, string(f.th.ID)).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
}

// One commit names more threads than the per-thread cap allows commits: the cap holds.
func TestAttackLinkCap(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	for i := 0; i < review.MaxLinksPerThread+5; i++ {
		f.fix(fmt.Sprintf("fix %d", i), string(f.th.ID))
	}
	f.request(t)
	if n := len(f.thread(t, string(f.th.ID)).FixCommits); n != review.MaxLinksPerThread {
		t.Errorf("links = %d, want %d", n, review.MaxLinksPerThread)
	}
}

// A trailer on a commit before the merge-base, or on a commit that was never in the range,
// is not linked.
func TestAttackTrailerOutsideRange(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	f.git.commit("main", "on main", string(f.th.ID))
	f.fix("plain")
	f.request(t)
	if got := f.thread(t, string(f.th.ID)).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
}

// amend: the oid changes. A trailer link follows; if the trailer is dropped it goes; an
// explicit link is lost, and not lost again once the old commit is back in the range.
func TestAttackAmendAndComeBack(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	before := f.git.oid("feat/x")
	old := f.fix("fix", string(f.th.ID))
	if _, err := f.review.MarkAddressed(context.Background(), pubAgent, string(f.th.ID), []string{old}, ""); err != nil {
		t.Fatal(err)
	}
	// Both a trailer link and an explicit link to the same oid cannot exist: one row per
	// (thread, oid). Whichever came first stays.
	if l := f.thread(t, string(f.th.ID)).FixCommits; len(l) != 1 {
		t.Fatalf("links = %+v", l)
	}
	f.git.setBranch("feat/x", before)
	amended := f.fix("fix without trailer")
	f.refresh(t)
	l := f.links(t, string(f.th.ID))
	if fc, ok := l[old]; ok && fc.Source == "trailer" {
		t.Errorf("a trailer link to a commit that left the range stayed: %+v", l)
	}
	if _, ok := l[amended]; ok {
		t.Errorf("a commit without a trailer was linked: %+v", l)
	}
	// Come back: the old commit is the head again.
	f.git.setBranch("feat/x", old)
	f.refresh(t)
	for oid, fc := range f.links(t, string(f.th.ID)) {
		if fc.Lost {
			t.Errorf("%s is still lost after coming back: %+v", oid, fc)
		}
	}
}

// Explicit link: lost on amend, found again on reset.
func TestAttackExplicitLostAndFound(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	before := f.git.oid("feat/x")
	old := f.fix("fix")
	if _, err := f.review.MarkAddressed(context.Background(), pubAgent, string(f.th.ID), []string{old}, ""); err != nil {
		t.Fatal(err)
	}
	f.git.setBranch("feat/x", before)
	f.fix("fix v2")
	f.refresh(t)
	if fc := f.links(t, string(f.th.ID))[old]; !fc.Lost || fc.Source != "explicit" {
		t.Fatalf("not lost: %+v", fc)
	}
	f.git.setBranch("feat/x", old)
	f.refresh(t)
	if fc := f.links(t, string(f.th.ID))[old]; fc.Lost {
		t.Fatalf("still lost: %+v", fc)
	}
}

// mark_addressed: the user may not; a commit of another change's range; duplicates make
// one link; a commit already linked to another thread is fine for this one. (A branch
// named like an oid is gitrepo's ResolveCommit's: wire's TestAttackMarkAddressedMore.)
func TestAttackMarkAddressedMore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	fix := f.fix("fix")
	if _, err := f.review.MarkAddressed(ctx, pubUser, string(f.th.ID), []string{fix}, ""); err == nil {
		t.Error("the user marked a thread addressed")
	}
	if got := f.thread(t, string(f.th.ID)); got.State != "open" || len(got.FixCommits) != 0 {
		t.Errorf("changed: %+v", got)
	}
	// Another change's commit.
	f.git.setBranch("feat/y", f.git.base)
	yc := f.git.commit("feat/y", "y")
	var ie *InputError
	if _, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), []string{yc}, ""); !errors.As(err, &ie) || ie.Field != "commits" {
		t.Errorf("a commit of a branch that is not the change's: %v", err)
	}
	for _, bad := range []string{"-" + fix[:10], fix[:10] + "\n", " " + fix[:10], fix[:10] + "^", fix + "0"} {
		if _, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), []string{bad}, ""); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	got, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), []string{fix, fix[:12], strings.ToUpper(fix)}, "done")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(f.thread(t, string(got.ID)).FixCommits); n != 1 {
		t.Errorf("links = %d", n)
	}
	// Mark again with the same commit: still one link (an error for being addressed is fine).
	_, _ = f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), []string{fix}, "")
	if n := len(f.thread(t, string(f.th.ID)).FixCommits); n != 1 {
		t.Errorf("links after again = %d", n)
	}
}

// get_diff range thread: a thread of only the user's drafts is not visible to the agent,
// another change's thread is refused when the change is named.
func TestAttackDiffThreadVisibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	// A user's draft thread (after the hand-off, the user's new thread is a draft).
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(f.c.ID), Body: "draft", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	f.fix("fix", string(draft.ID))
	f.request(t)
	for _, who := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.query.DiffRange(ctx, who, DiffInput{Range: RangeThread, Thread: string(draft.ID)}); err == nil {
			t.Errorf("%s read the diff of a thread it cannot see", who)
		}
	}
	// The agent can't see links on it either.
	ths, err := f.query.Threads(ctx, pubMCP, string(f.c.ID), ThreadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ths {
		if x.ID == string(draft.ID) {
			t.Errorf("the agent lists the draft thread: %+v", x)
		}
	}
	// Another change.
	other, _ := f.otherChange(t)
	if _, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(other.ID), Range: RangeThread, Thread: string(f.th.ID)}); err == nil {
		t.Error("a thread of another change was read through this change")
	}
}

// since_review after the history is rewritten so that the seen head is gone from it (it
// still exists, a sibling): the whole diff, with a note.
func TestAttackSinceReviewAncestry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	f.fix("more")
	f.request(t)
	// Rewrite: a sibling of the seen head, so that it exists but is not an ancestor.
	f.git.setBranch("feat/x", f.git.base)
	f.fix("sibling")
	if _, err := f.review.Refresh(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != f.git.base {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	if strings.ContainsAny(d.Note.String(), "\x1b‮") {
		t.Errorf("note: %q", d.Note)
	}
}

// Before the agent was ever handed the change, since_review is the whole diff and says so.
func TestAttackSinceReviewNeverHandedOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefStart(t)
	d, err := f.query.DiffRange(ctx, pubMCP, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != f.c.BaseOID || len(d.Files) != 1 {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	// A path that is not in the diff: wire's test only logged the answer, so does this.
	if _, err := f.query.DiffRange(ctx, pubMCP, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview, Path: "nope.go"}); err != nil {
		t.Logf("path not in diff since review: %v", err)
	}
}
