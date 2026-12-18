package app

import (
	"context"
	"maps"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// SetRefs puts or takes away change changeRef's references outside (any keys; #216,
// openspec/changes/archive/2026-12-18-change-refs design.md 2 章): keys not in the input are left as they
// are. The user (user:tui) writes any key; an agent may not change a key the user wrote or cleared
// (review.PlanRefs). It reads, plans and writes in one writing transaction, and the store
// writes only while the keys are still as read (review.ErrRefsChanged otherwise). Any
// change takes them, whatever its state, role or pull request. It neither moves
// updated_at nor writes an event. It returns the change as written.
func (r *Review) SetRefs(ctx context.Context, by actor.Actor, changeRef string, in review.RefsInput) (review.Change, error) {
	if err := actor.Check(by, actor.OpSetRefs); err != nil {
		return review.Change{}, err
	}
	// The input's own errors first (before any lock is taken), under one field: a key not
	// of its form is never quoted.
	if err := review.CheckRefsInput(in); err != nil {
		return review.Change{}, inputErr("refs", err)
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

// RefsInputOf is an agent's keys (the MCP tool's refs, the CLI's --set and --unset) as
// SetRefs takes them (design.md 7.1): "" takes a key away, any other value puts it. The
// edits are in the keys' order, so that which key an error is about never hangs on a
// map's order.
func RefsInputOf(m map[string]string) review.RefsInput {
	keys := slices.Sorted(maps.Keys(m))
	in := make(review.RefsInput, 0, len(keys))
	for _, k := range keys {
		if v := m[k]; v == "" {
			in = append(in, review.RefEdit{Key: k, Op: review.RefUnset})
		} else {
			in = append(in, review.RefEdit{Key: k, Op: review.RefSet, Value: v})
		}
	}
	return in
}
