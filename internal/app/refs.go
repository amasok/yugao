package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// SetRefs puts or takes away change changeRef's references outside (prj, asagao; #216,
// openspec/changes/change-refs design.md 2 章): nil leaves a key, "" takes it away. The
// user (user:tui) writes any key; an agent may not change a key the user wrote or cleared
// (review.PlanRefs). It reads, plans and writes in one writing transaction, and the store
// writes only while the keys are still as read (review.ErrRefsChanged otherwise). Any
// change takes them, whatever its state, role or pull request. It neither moves
// updated_at nor writes an event. It returns the change as written.
func (r *Review) SetRefs(ctx context.Context, by actor.Actor, changeRef string, in review.RefsInput) (review.Change, error) {
	if err := actor.Check(by, actor.OpSetRefs); err != nil {
		return review.Change{}, err
	}
	// The input's own errors first, named by their key (before any lock is taken).
	switch {
	case in.Prj == nil && in.Asagao == nil:
		return review.Change{}, inputErr("prj", review.ErrNoRefs)
	case in.Prj != nil && *in.Prj != "" && !review.ValidPrj(*in.Prj):
		return review.Change{}, inputErr("prj", review.ErrBadPrj)
	case in.Asagao != nil && *in.Asagao != "" && !review.ValidAsagao(*in.Asagao):
		return review.Change{}, inputErr("asagao", review.ErrBadAsagao)
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Change{}, err
	}
	var out review.Change
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		next, err := review.PlanRefs(c.Refs, by.Kind(), in)
		if err != nil {
			return err
		}
		if err := tx.SetRefs(id, c.Refs, next); err != nil {
			return err
		}
		c.Refs = next
		out = c
		return nil
	})
	if err != nil {
		return review.Change{}, err
	}
	return out, nil
}
