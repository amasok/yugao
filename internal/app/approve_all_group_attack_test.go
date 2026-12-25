package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Approving with a group's id takes nothing that waits in another group.
func TestAttackApproveAllAnotherGroupsItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allSeenThree(t)
	gs := f.review.WithGroups(f.groups())
	one, err := gs.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenRespond}}})
	if err != nil {
		t.Fatal(err)
	}
	two, err := gs.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
	if err != nil {
		t.Fatal(err)
	}
	screens := f.together(t, readmodel.ScreenEdit)
	if _, err := f.approveAll(screens...); !errors.Is(err, review.ErrInGroup) {
		t.Fatalf("with no group = %v, want ErrInGroup", err)
	}
	ops, err := f.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: screens, GroupID: one.GroupID})
	if !errors.Is(err, review.ErrInGroup) {
		t.Errorf("the item of group %s approved as %s's = %v, want ErrInGroup: %d operations, its items %q", two.GroupID, one.GroupID, err,
			len(ops), f.approvedItems(t, two.GroupID))
	}
}
