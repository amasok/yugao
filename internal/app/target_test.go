package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// TargetOf reads the branch a change or thread names from the store only
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4.4): it never reads git (it is given none).
func TestTargetOf(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newOthersFix(t)
	theirs := f.startC(t)
	var mine review.Change
	if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
		c, ok, err := tx.LiveChangeByHead("feat/x")
		if !ok && err == nil {
			err = errors.New("no change of feat/x")
		}
		mine = c
		return err
	}); err != nil {
		t.Fatal(err)
	}
	th, err := f.review.AddComment(ctx, pubAgent, CommentInput{Change: string(mine.ID), Body: "note"})
	if err != nil {
		t.Fatal(err)
	}
	ttc, err := f.review.AddComment(ctx, pubAgent, CommentInput{Change: string(theirs.ID), Body: "note"})
	if err != nil {
		t.Fatal(err)
	}
	st := testStore{f.st}
	id := string(mine.ID)
	cases := []struct {
		change, thread string
		theirs         bool
		head           string
	}{
		{change: id, head: "feat/x"},
		{change: id[len(id)-6:], head: "feat/x"},
		{change: "feat/x", head: "feat/x"},
		{change: id, thread: string(ttc.ID), head: "feat/x"}, // change first
		{thread: string(th.ID), head: "feat/x"},
		{thread: string(th.ID)[len(th.ID)-6:], head: "feat/x"},
		{change: "pr:2", theirs: true, head: theirs.HeadBranch},
		{change: string(theirs.ID), theirs: true, head: theirs.HeadBranch},
		{thread: string(ttc.ID), theirs: true, head: theirs.HeadBranch},
		// A branch's name with no change: that branch, a review not started yet.
		{change: "not-started", head: "not-started"},
	}
	for _, c := range cases {
		gotTheirs, head, err := TargetOf(ctx, st, c.change, c.thread)
		if err != nil || gotTheirs != c.theirs || head != c.head {
			t.Errorf("TargetOf(%q, %q) = %v, %q, %v; want %v, %q", c.change, c.thread, gotTheirs, head, err, c.theirs, c.head)
		}
	}
	for _, c := range []struct {
		change, thread string
		want           error
	}{
		{"", "", ErrChangeNotFound},
		{"chg_00000000000000000000000000", "", ErrChangeNotFound},
		{"pr:99", "", ErrChangeNotFound},
		{"pr:x", "", nil},
		{"", "th_00000000000000000000000000", ErrThreadNotFound},
		{"", "zzzzzz", ErrThreadNotFound},
	} {
		_, _, err := TargetOf(ctx, st, c.change, c.thread)
		var ie *InputError
		if err == nil || !errors.As(err, &ie) || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("TargetOf(%q, %q) = %v, want an argument's error %v", c.change, c.thread, err, c.want)
		}
	}
}
