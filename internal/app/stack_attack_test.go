package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// noAncestry is a git that cannot tell what is an ancestor of what.
type noAncestry struct{ Git }

func (noAncestry) IsAncestor(context.Context, string, string) (bool, error) {
	return false, errors.New("missing commit")
}

// What git cannot tell changes nothing, with a lower layer and with none.
func TestStackUnderGitErrorAttack(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.refreshOf(t, f.y.ID)
	c := f.change(t, f.y.ID)
	if c.UnderOID == "" {
		t.Fatal("nothing recorded")
	}
	onMain := c
	onMain.BaseBranch = "main"
	for label, ch := range map[string]review.Change{"with a lower layer": c, "with none": onMain} {
		u := underPlan(context.Background(), testStore{f.st}, noAncestry{f.git}, ch, ch.HeadOID, ch.BaseOID)
		if u.dirty() || u.under != c.UnderOID {
			t.Errorf("%s: under %q (%+v), want %q kept", label, u.under, u, c.UnderOID)
		}
	}
}

// Aligning the base leaves the lower layer's head, whatever the new base holds.
func TestStackAlignKeepsUnderAttack(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	// Nothing is recorded (as of a change from before), though the lower head is in y's
	// history: an ordinary refresh would record it.
	f.forget(t, f.y.ID)
	p, err := refreshPlanOn(context.Background(), testStore{f.st}, f.git, f.git.remote, f.y.ID, nil, "main")
	if err != nil {
		t.Fatal(err)
	}
	if p.under.dirty() {
		t.Errorf("aligning the base would write the lower head: %+v", p.under)
	}
}

// The head moved between reading git and writing: what was computed for the old head is
// not written.
func TestStackUnderHeadMovedAttack(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	ctx := context.Background()
	f.forget(t, f.y.ID)
	p, err := refreshPlanOn(ctx, testStore{f.st}, f.git, f.git.remote, f.y.ID, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.under.set || p.write {
		t.Fatalf("plan: %+v write %v", p.under, p.write)
	}
	from := f.change(t, f.y.ID)
	moved := f.git.commit("feat/y", "y 2")
	if err := f.st.Update(ctx, func(tx *store.Tx) error {
		_, err := tx.SetChangeHead(review.HeadMove{ID: f.y.ID, FromHead: from.HeadOID, Head: moved, Base: from.BaseOID}, f.clock.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.Update(ctx, func(tx *store.Tx) error {
		ok, err := tx.SetChangeUnder(f.y.ID, p.from.HeadOID, p.under.under)
		if ok {
			t.Error("written over the head moved meanwhile")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Of the changes of one head branch the live one is the lower layer (a closed one beside
// it changes nothing), and one's own comes before another person's.
func TestStackUnderOneHeadTwiceAttack(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	ctx := context.Background()
	x := f.change(t, f.c.ID)
	theirs := x
	theirs.ID, theirs.Role, theirs.State = "chg_01J0000000000000000000000T", review.RoleTheirs, review.StateOpen
	theirs.PRNumber, theirs.HeadOID = 41, f.git.oid("feat/y") // not below y's base
	theirs.CreatedAt = x.CreatedAt.Add(1000)
	closed := x
	closed.ID, closed.State = "chg_01J0000000000000000000000C", review.StateClosed
	closed.CreatedAt = x.CreatedAt.Add(2000)
	if err := f.st.Update(ctx, func(tx *store.Tx) error {
		if err := tx.InsertChange(closed); err != nil {
			return err
		}
		return tx.InsertChange(theirs)
	}); err != nil {
		t.Fatal(err)
	}
	f.refreshOf(t, f.y.ID)
	if got := f.change(t, f.y.ID).UnderOID; got != x.HeadOID {
		t.Errorf("under %q, want one's own live lower head %q", got, x.HeadOID)
	}
}
