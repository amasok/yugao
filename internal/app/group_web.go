package app

import (
	"context"
	"errors"
	"slices"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Listed are the groups the browser's section shows (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-ui.md 2.1): those the list of approvals lists (ListedGroups), each as its screen
// judges it (Screen: on the contents' digest), the newest first; a group none of whose
// items is still shown (all sent, excluded or gone) is left out. It reads only.
func (g *Groups) Listed(ctx context.Context) ([]readmodel.GroupScreen, error) {
	var ids []review.GroupID
	if err := g.store.View(ctx, func(tx ReadTx) error {
		var err error
		ids, err = tx.ListedGroups()
		return err
	}); err != nil {
		return nil, err
	}
	out := []readmodel.GroupScreen{}
	for _, id := range ids {
		sc, err := g.Screen(ctx, string(id))
		if errors.Is(err, ErrGroupNotFound) {
			continue // gone meanwhile, or a row not of its form
		}
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(sc.Items, func(it readmodel.GroupItemView) bool {
			return review.GroupItemState(it.State).Shown()
		}) {
			continue
		}
		out = append(out, sc)
	}
	return out, nil
}
