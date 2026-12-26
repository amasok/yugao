package app

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// While a thread about the title is not resolved, taking the proposal away, or replacing it,
// together with a text is refused as a whole: the proposal that was there stays.
func TestAttackStackProposalStaysWhenTalkedTextComesWithIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	if err := f.proposeStack(f.y.ID, review.StackAdd, nil); err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(ctx, pubUser, string(f.y.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: string(f.y.ID), Body: "この題は?", About: review.PartTitle, Base: ov.TextBase}); err != nil {
		t.Fatal(err)
	}
	title := "べつの題"
	before := f.change(t, f.y.ID)
	for _, choice := range []string{review.StackClear, review.StackNone} {
		if err := f.proposeStack(f.y.ID, choice, &title); !errors.Is(err, ErrDescribeTalked) {
			t.Errorf("%s with a title: %v", choice, err)
		}
		if got := f.proposed(t, f.y.ID); got != "add on feat/x" {
			t.Errorf("%s with a title: the proposal is %q", choice, got)
		}
		if got := f.change(t, f.y.ID); !reflect.DeepEqual(got, before) {
			t.Errorf("%s with a title: written: %+v", choice, got)
		}
	}
}
