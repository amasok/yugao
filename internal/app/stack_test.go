package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The lower layer's head a change records, and why a layer is to be stacked again
// (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1), on the fake git of the refresh's tests:
// feat/x on main (the fixture's change), and feat/y on feat/x.

type stackFix struct {
	*refFix
	y review.Change // the change of feat/y, on feat/x
}

// newStackFix is refFix's change of feat/x with a change of feat/y started on it. Neither
// was refreshed since.
func newStackFix(t *testing.T) *stackFix {
	t.Helper()
	f := &stackFix{refFix: newRefStart(t)}
	f.git.setBranch("feat/y", f.git.oid("feat/x"))
	f.git.commit("feat/y", "y 1")
	f.y = f.start(t, "feat/y", "feat/x")
	return f
}

func (f *stackFix) start(t *testing.T, head, base string) review.Change {
	t.Helper()
	c, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: head, Base: base, Title: head})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *stackFix) refreshOf(t *testing.T, id review.ChangeID) {
	t.Helper()
	if _, err := f.review.Refresh(context.Background(), pubAgent, string(id)); err != nil {
		t.Fatal(err)
	}
}

func (f *stackFix) change(t *testing.T, id review.ChangeID) review.Change {
	t.Helper()
	var c review.Change
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		c, err = tx.Change(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return c
}

// onTrunk makes change id's base the trunk, as aligning its base to GitHub's leaves it.
func (f *stackFix) onTrunk(t *testing.T, id review.ChangeID) {
	t.Helper()
	if err := f.st.Update(context.Background(), func(tx *store.Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		c.BaseBranch = "main"
		return tx.UpdateChange(c)
	}); err != nil {
		t.Fatal(err)
	}
}

// forget takes away the lower head change id records: a change from before it was
// recorded.
func (f *stackFix) forget(t *testing.T, id review.ChangeID) {
	t.Helper()
	if err := f.st.Update(context.Background(), func(tx *store.Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		_, err = tx.SetChangeUnder(id, c.HeadOID, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// stack is the stack of change id as get_review gives it (nil: in none), and as the TUI's
// overview does.
func (f *stackFix) stack(t *testing.T, id review.ChangeID) *readmodel.Stack {
	t.Helper()
	d, err := f.query.Detail(context.Background(), pubAgent, string(id))
	if err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(context.Background(), pubAgent, string(id))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ov.Stack, d.Stack) {
		t.Errorf("the overview's stack of %s: %+v\nwant get_review's: %+v", id, ov.Stack, d.Stack)
	}
	return d.Stack
}

// here is the layer the stack is seen from.
func here(t *testing.T, s *readmodel.Stack) readmodel.StackLayer {
	t.Helper()
	if s == nil {
		t.Fatal("no stack")
	}
	for _, l := range s.Layers {
		if l.Here {
			return l
		}
	}
	t.Fatalf("no layer is here: %+v", s.Layers)
	return readmodel.StackLayer{}
}

// A refresh records the lower layer's head once it is in the change's history, though
// the change's own head did not move; the two changes are one stack, each seen from its
// layer.
func TestStackUnderRecorded(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	// Starting the change on another's branch records it at once.
	if got := f.change(t, f.y.ID); got.UnderOID != x || got.BaseOID != x || got.UnderRewritten {
		t.Fatalf("at the start: under %q, base %q", got.UnderOID, got.BaseOID)
	}
	f.forget(t, f.y.ID)
	before := f.change(t, f.y.ID)
	f.refreshOf(t, f.y.ID)
	got := f.change(t, f.y.ID)
	if got.UnderOID != x {
		t.Fatalf("under %q, want the lower head %q", got.UnderOID, x)
	}
	if got.HeadOID != before.HeadOID || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("recording the lower head moved the change: %+v, was %+v", got, before)
	}
	s := f.stack(t, f.y.ID)
	if l := here(t, s); s.Size != 2 || s.Position != 2 || s.Trunk != "main" || s.Loose != 1 || l.Stale != "" ||
		l.Link != review.StackLinkBase || l.ChangeID != string(f.y.ID) || l.Section != readmodel.StackSectionLocal {
		t.Errorf("%+v", s)
	}
	// Both have no pull request: the bottom is the one to open.
	if s.Next != (readmodel.StackNext{Kind: readmodel.NextPublish, Layer: 1}) {
		t.Errorf("next: %+v", s.Next)
	}
	if lo := f.stack(t, f.c.ID); lo == nil || lo.Position != 1 || lo.Size != 2 || here(t, lo).ChangeID != string(f.c.ID) {
		t.Errorf("the lower layer's: %+v", lo)
	}
	// The list gives the same stacks.
	cs, err := f.query.Changes(context.Background(), pubAgent)
	if err != nil || len(cs) != 2 {
		t.Fatal(cs, err)
	}
	for _, c := range cs {
		want := map[string]int{string(f.c.ID): 1, string(f.y.ID): 2}[c.ID]
		if c.Stack == nil || c.Stack.Position != want {
			t.Errorf("list: %s has %+v", c.ID, c.Stack)
		}
	}
	// The lower layer itself sits on the trunk: it records nothing.
	f.refreshOf(t, f.c.ID)
	if got := f.change(t, f.c.ID); got.UnderOID != "" {
		t.Errorf("the bottom layer recorded %q", got.UnderOID)
	}
}

// Commits go into the lower layer: the recorded head stays (the new one is not in the
// upper's history), and the upper layer is to be stacked again for them. Stacked again,
// the new head is recorded and nothing is left to say.
func TestStackLowerAdded(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	x2 := f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x {
		t.Fatalf("under %q, want it to stay %q", got.UnderOID, x)
	}
	s := f.stack(t, f.y.ID)
	if l := here(t, s); l.Stale != review.StaleLowerAdded || s.Next != (readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 2}) {
		t.Errorf("stale %q, next %+v", l.Stale, s.Next)
	}
	// The lower layer is not stale for it, and is not held by the layer above.
	if lo := f.stack(t, f.c.ID); here(t, lo).Stale != "" || lo.Next.Kind != readmodel.NextPublish {
		t.Errorf("the lower layer: %+v", lo)
	}
	// feat/y is made again on the new feat/x.
	f.git.setBranch("feat/y", x2)
	f.git.commit("feat/y", "y 1'")
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x2 || got.BaseOID != x2 {
		t.Fatalf("stacked again: under %q, base %q, want %q", got.UnderOID, got.BaseOID, x2)
	}
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != "" {
		t.Errorf("stacked again: stale %q", l.Stale)
	}
}

// The lower layer is rewritten (a rebase): the recorded head is in its history no more.
func TestStackLowerRewritten(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	f.git.setBranch("feat/x", f.git.base)
	f.git.commit("feat/x", "change 42, again")
	// The lower layer's own refresh marks the layer on it: nothing asks git on reading.
	f.refreshOf(t, f.c.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x || !got.UnderRewritten {
		t.Fatalf("after the lower layer's refresh: under %q, rewritten %v", got.UnderOID, got.UnderRewritten)
	}
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != review.StaleLowerRewritten {
		t.Errorf("stale %q", l.Stale)
	}
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x || !got.UnderRewritten {
		t.Fatalf("under %q, want it to stay %q, rewritten", got.UnderOID, x)
	}
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != review.StaleLowerRewritten {
		t.Errorf("stale %q", l.Stale)
	}
	// Stacked again on the new lower head: the mark goes with the head it was of.
	f.git.setBranch("feat/y", f.git.oid("feat/x"))
	f.git.commit("feat/y", "y 1'")
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != f.git.oid("feat/x") || got.UnderRewritten {
		t.Errorf("stacked again: under %q, rewritten %v", got.UnderOID, got.UnderRewritten)
	}
}

// A change from before the lower head was recorded, never refreshed since: when the
// lower layer is not where it starts, that is all that can be said.
func TestStackUnknownLower(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.forget(t, f.y.ID)
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != "" {
		t.Fatalf("on its lower layer, nothing recorded: stale %q", l.Stale)
	}
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != review.StaleUnknownLower {
		t.Errorf("stale %q", l.Stale)
	}
	// Its refresh records nothing (the lower head is not in its history) and changes
	// nothing of that.
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != "" {
		t.Errorf("under %q", got.UnderOID)
	}
	if l := here(t, f.stack(t, f.y.ID)); l.Stale != review.StaleUnknownLower {
		t.Errorf("after the refresh: stale %q", l.Stale)
	}
}

// With no lower layer left, the recorded head stays while the change still carries the
// lower layer's commits and the trunk has them not (it went in squashed): the bottom
// layer is to be stacked again. It is emptied once the trunk has it as it was, or the
// change's history has it no more.
func TestStackLowerLanded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	// feat/z on feat/y, so that feat/y is a layer of a stack once feat/x is gone.
	f.git.setBranch("feat/z", f.git.oid("feat/y"))
	f.git.commit("feat/z", "z 1")
	z := f.start(t, "feat/z", "feat/y")
	// feat/x's change is closed, and feat/y's base is the trunk now (the squash is on it).
	if err := f.review.Close(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	// The base still names the closed change's branch: nothing is emptied.
	f.git.commit("feat/y", "y 2")
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x {
		t.Fatalf("on a closed change's branch: under %q, want %q", got.UnderOID, x)
	}
	f.onTrunk(t, f.y.ID)
	f.git.mainMoves("squash of feat/x")
	f.git.commit("feat/y", "y 3")
	f.refreshOf(t, f.y.ID)
	got := f.change(t, f.y.ID)
	if got.UnderOID != x || got.BaseOID != f.git.base {
		t.Fatalf("squashed: under %q, base %q", got.UnderOID, got.BaseOID)
	}
	s := f.stack(t, z.ID)
	if s == nil || s.Size != 2 || s.Layers[1].Stale != review.StaleLowerLanded || s.Next != (readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1}) {
		t.Fatalf("%+v", s)
	}
	// feat/y is made again on the trunk: the lower layer's commits are in it no more.
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "y, on main")
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != "" {
		t.Errorf("stacked again on the trunk: under %q", got.UnderOID)
	}
	if s := f.stack(t, f.y.ID); s == nil || here(t, s).Stale != "" {
		t.Errorf("stacked again on the trunk: %+v", s)
	}
}

// The lower layer went into the trunk as it was (a merge commit, a fast-forward): the
// trunk has the recorded head, which is emptied; nothing is to be stacked again.
func TestStackLowerMergedAsItWas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	if err := f.review.Close(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.onTrunk(t, f.y.ID)
	f.git.setBranch("main", x)
	f.git.setTracking("origin/main", x)
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != "" || got.BaseOID != x {
		t.Errorf("under %q, base %q", got.UnderOID, got.BaseOID)
	}
}

// The trunk is also the head branch of a change closed here (a release branch looked at
// once): a layer stacked again on it does not keep a lower head its history has no more,
// and the layer alone that still carries a landed lower layer says so.
func TestStackTrunkOfAClosedChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	// "feat/x" is closed, and stays the base's name: the squash lands on it.
	if err := f.review.Close(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != x {
		t.Fatalf("still on the closed change's commits: under %q", got.UnderOID)
	}
	// feat/y is made again on what the branch is now, without the old commits.
	f.git.setBranch("feat/x", f.git.base)
	sq := f.git.commit("feat/x", "squash")
	f.git.setBranch("feat/y", sq)
	f.git.commit("feat/y", "y, again")
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID); got.UnderOID != "" {
		t.Errorf("stacked again: under %q stays", got.UnderOID)
	}
	if s := f.stack(t, f.y.ID); s != nil {
		t.Errorf("stacked again, alone: %+v", s)
	}
}

// Two layers, the lower one landed squashed and the upper's base aligned to the trunk:
// the upper is alone, and its stack of one says it is to be stacked again.
func TestStackAloneAfterLanding(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	if err := f.review.Close(context.Background(), pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.onTrunk(t, f.y.ID)
	f.git.mainMoves("squash of feat/x")
	f.refreshOf(t, f.y.ID)
	s := f.stack(t, f.y.ID)
	if s == nil || s.Size != 1 || s.Position != 1 || here(t, s).Stale != review.StaleLowerLanded ||
		s.Next != (readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1}) {
		t.Fatalf("%+v", s)
	}
}

// A change in no stack: its JSON has no stack, as before, and its refresh records
// nothing.
func TestStackNoneLeavesJSON(t *testing.T) {
	t.Parallel()
	f := &stackFix{refFix: newRefStart(t)}
	f.refreshOf(t, f.c.ID)
	d, err := f.query.Detail(context.Background(), pubAgent, string(f.c.ID))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(d)
	if err != nil || strings.Contains(string(b), `"stack"`) || d.Stack != nil {
		t.Errorf("%s, %v", b, err)
	}
	cs, err := f.query.Changes(context.Background(), pubAgent)
	if err != nil || len(cs) != 1 || cs[0].Stack != nil {
		t.Errorf("%+v, %v", cs, err)
	}
	if got := f.change(t, f.c.ID); got.UnderOID != "" || got.Stack != (review.StackRef{}) {
		t.Errorf("%+v", got)
	}
}

// A closed change is in no stack, and the layer that was on it is alone.
func TestStackClosedLayer(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	if err := f.review.Close(context.Background(), pubUser, string(f.y.ID)); err != nil {
		t.Fatal(err)
	}
	if s := f.stack(t, f.c.ID); s != nil {
		t.Errorf("the lower layer of a closed change: %+v", s)
	}
	if s := f.stack(t, f.y.ID); s != nil {
		t.Errorf("the closed change: %+v", s)
	}
}
