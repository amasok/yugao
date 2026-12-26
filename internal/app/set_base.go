package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Changing the base of a change before its pull request, and starting a change on another
// (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章, design.md 12 章 A).

var (
	tSetBaseUnfinished = i18n.New("承認した操作が終わっていないので、base を変えられません。送り終えるか、ユーザーが捨ててから変えます",
		"an approved operation is not finished, so the base cannot be changed: it must be sent, or discarded by the user, first")
	tSetBaseRing = i18n.New("%s はこの変更の上に積まれているので、base にできません", "%s is stacked on this change, so it cannot be its base")
	tSetBaseNone = i18n.New("base のブランチの名前が要ります", "the base branch's name is needed")

	errSetBaseNone = i18n.Errorf(tSetBaseNone)
	// ErrSetBaseUnfinished: an approval of the change (made on the base it has) is not
	// finished: the base is not changed under it, whoever asks.
	ErrSetBaseUnfinished error = &keyedError{ErrUnfinished, i18n.Errorf(tSetBaseUnfinished)}
)

// SetBase makes base the base branch of one's own change that has no pull request yet
// (the user and the agents): the merge base, the lower layer's head it sits on and the
// places of its threads are read again for it, as a refresh reads them. base is checked as
// StartReview checks it. GitHub is not told, and nothing signed is touched: with an
// approval not finished it is refused, and a screen opened before does not approve (its
// fingerprint holds the base). The base it has already changes nothing.
func (r *Review) SetBase(ctx context.Context, by actor.Actor, changeRef, base string) (review.Change, error) {
	if err := actor.Check(by, actor.OpSetBase); err != nil {
		return review.Change{}, err
	}
	if base == "" {
		return review.Change{}, inputErr("base", errSetBaseNone)
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Change{}, err
	}
	if err := r.git.CheckBranch(ctx, base); err != nil {
		return review.Change{}, inputErr("base", err)
	}
	remote, err := r.remote(ctx)
	if err != nil {
		return review.Change{}, err
	}
	for range 3 {
		c, err := r.setBase(ctx, by, id, remote, base)
		if errors.Is(err, errRetry) {
			continue
		}
		return c, err
	}
	return review.Change{}, ErrHeadMoved
}

// setBase is SetBase on what the store has now: errRetry when it was written meanwhile.
func (r *Review) setBase(ctx context.Context, by actor.Actor, id review.ChangeID, remote, base string) (review.Change, error) {
	var c review.Change
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		return checkSetBase(tx, c, base)
	}); err != nil {
		return review.Change{}, err
	}
	if c.BaseBranch == base {
		return c, nil
	}
	if err := r.git.CheckBase(ctx, remote, base); err != nil {
		return review.Change{}, inputErr("base", err)
	}
	p, err := refreshPlanOn(ctx, r.store, r.git, remote, id, nil, base)
	if err != nil {
		return review.Change{}, err
	}
	if p.head == "" || p.from.BaseBranch != c.BaseBranch {
		return review.Change{}, errRetry
	}
	if p.base == p.head {
		return review.Change{}, inputErr("base", review.ErrNoCommits)
	}
	// The lower layer is the new base's: what was recorded of the one before is not kept.
	on := p.from
	on.BaseBranch, on.UnderOID, on.UnderRewritten = base, "", false
	under := underPlan(ctx, r.store, r.git, on, p.head, p.base)
	under.set = true

	err = r.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkSetBase(tx, cur, base); err != nil {
			return err
		}
		if cur.BaseBranch != p.from.BaseBranch || cur.HeadOID != p.from.HeadOID || cur.BaseOID != p.from.BaseOID {
			return errRetry
		}
		now := r.now()
		if p.write {
			if err := p.apply(tx, by, now); err != nil {
				return err
			}
		}
		if err := under.write(tx, id, p.head); err != nil {
			return err
		}
		if c, err = tx.Change(id); err != nil { // with the head written above
			return err
		}
		c.BaseBranch, c.UpdatedAt = base, now
		return tx.UpdateChange(c)
	})
	if err != nil {
		return review.Change{}, err
	}
	return c, nil
}

// checkSetBase refuses base as the base of c as tx has it: c is not one's own before its
// pull request, an approval of it is not finished, or base is c's own branch or one
// stacked on it.
func checkSetBase(tx ReadTx, c review.Change, base string) error {
	if err := c.CheckOp(actor.OpSetBase); err != nil {
		return err
	}
	if err := c.CheckBaseSettable(); err != nil {
		return err
	}
	ops, err := tx.OpsOfChange(c.ID)
	if err != nil {
		return err
	}
	for _, o := range ops {
		if !o.State.Finished() {
			return ErrSetBaseUnfinished
		}
	}
	if base == c.HeadBranch {
		return inputErr("base", review.ErrSameBranch)
	}
	cs, err := tx.Changes()
	if err != nil {
		return err
	}
	on := map[string]string{} // the base of each live change of one's own, by its branch
	for _, x := range cs {
		if x.ID != c.ID && x.State != review.StateClosed && !x.IsTheirs() {
			on[x.HeadBranch] = x.BaseBranch
		}
	}
	seen := map[string]bool{}
	for b := base; b != "" && !seen[b]; b = on[b] {
		if b == c.HeadBranch {
			return inputErr("base", i18n.Errorf(tSetBaseRing, base))
		}
		seen[b] = true
	}
	return nil
}

// StartStackInput is a change to start with the layers under it that are not in yugao yet:
// Lower are they, the bottom one first (at most review.MaxBaseCandidates).
type StartStackInput struct {
	StartInput
	Lower []StartInput
}

// StartStack starts the reviews of in's lower layers from the bottom up, then in's own. A
// layer started meanwhile (*ExistsError) is passed over. The first that fails ends it:
// those started stay (started, their branches), and the change is not started.
func (r *Review) StartStack(ctx context.Context, by actor.Actor, in StartStackInput) (c review.Change, started []string, err error) {
	if err := actor.Check(by, actor.OpStartReview); err != nil {
		return review.Change{}, nil, err
	}
	if len(in.Lower) > review.MaxBaseCandidates {
		return review.Change{}, nil, inputErr("base", i18n.Errorf(tStartTooMany, review.MaxBaseCandidates))
	}
	for _, l := range in.Lower {
		_, err := r.StartReview(ctx, by, l)
		var ex *ExistsError
		if errors.As(err, &ex) {
			continue
		}
		if err != nil {
			return review.Change{}, started, err
		}
		started = append(started, l.Head)
	}
	c, err = r.StartReview(ctx, by, in.StartInput)
	return c, started, err
}

var tStartTooMany = i18n.New("一緒に始められるのは %d 段までです", "at most %d layers can be started together")
