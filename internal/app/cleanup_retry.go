package app

import (
	"context"
	"errors"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The user's own word to try again what a cleanup left (X on the dashboard, #258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5.3). It widens nothing but the time: what is
// removed is still what the merge's approval signed and named, with everything of 3.2 to
// 3.5 looked at again, and a worktree with work in it stays.

var (
	tRetryNothing  = i18n.New("片付けるものは残っていません", "nothing is left to clean up")
	tRetryUnsigned = i18n.New("merge の承認を確かめられないので、何も消しません", "the approval of the merge cannot be verified, so nothing is removed")
	tRetryUnread   = i18n.New("merge されたことを GitHub で確かめられないので、何も消しません: %s", "GitHub could not confirm the merge, so nothing is removed: %s")
	tRetryUnmerged = i18n.New("GitHub では merge されていないので、何も消しません", "it is not merged on GitHub, so nothing is removed")
	tRetryChanged  = i18n.New("片付けの状態が、確かめたときから変わりました。もう一度確かめてください", "the cleanup changed since it was shown; look again")
)

// PrepareRetry is what of the change's cleanup may be tried again, to ask the user about.
func (u *Cleanup) PrepareRetry(ctx context.Context, by actor.Actor, change string) (readmodel.RetryPlan, error) {
	var plan readmodel.RetryPlan
	if err := checkCleanup(by); err != nil {
		return plan, err
	}
	id, err := u.changeID(ctx, change)
	if err != nil {
		return plan, err
	}
	p, rows, err := u.retryable(ctx, id)
	if err != nil {
		return plan, err
	}
	plan = readmodel.RetryPlan{ChangeID: id, Number: p.Number, ApprovalID: rows[0].ApprovalID}
	for _, r := range rows {
		plan.Steps = append(plan.Steps, readmodel.CleanupDone{Step: r.Step, State: r.State, Reason: r.Reason, Shown: u.shown(r.Step, p)})
	}
	return plan, nil
}

// retryable are the steps of change id's cleanup left behind, with the payload that
// names what they are on, as the user signed it.
func (u *Cleanup) retryable(ctx context.Context, id review.ChangeID) (outbox.MergePayload, []review.CleanupRow, error) {
	var rows []review.CleanupRow
	if err := u.store.View(ctx, func(tx ReadTx) error {
		var err error
		rows, err = tx.Cleanups(id)
		return err
	}); err != nil {
		return outbox.MergePayload{}, nil, err
	}
	if len(rows) == 0 {
		return outbox.MergePayload{}, nil, i18n.Errorf(tRetryNothing)
	}
	p, mergedOp, ok, err := u.signedCleanup(ctx, id, rows[0].ApprovalID)
	if err != nil {
		return p, nil, err
	}
	if !ok {
		return p, nil, i18n.Errorf(tRetryUnsigned)
	}
	named, now := p.Cleanup.Steps(), u.now()
	rows = slices.DeleteFunc(rows, func(r review.CleanupRow) bool {
		return r.ApprovalID != mergedOp.ApprovalID || !slices.Contains(named, r.Step) || !r.LeftBehind(now, mergedOp.UpdatedAt)
	})
	if len(rows) == 0 {
		return p, nil, i18n.Errorf(tRetryNothing)
	}
	return p, rows, nil
}

// signedCleanup is the payload of merge approval apID of change id and its operation: ok
// only when the merge is recorded as made, the user signed it, its cleanup was not thrown
// away, and the change is the one it merged.
func (u *Cleanup) signedCleanup(ctx context.Context, id review.ChangeID, apID string) (p outbox.MergePayload, merge outbox.Op, ok bool, _ error) {
	var ops []outbox.Op
	if err := u.store.View(ctx, func(tx ReadTx) error {
		var err error
		ops, err = tx.OpsOfApproval(apID)
		return err
	}); err != nil {
		return p, merge, false, err
	}
	i := slices.IndexFunc(ops, func(o outbox.Op) bool { return o.Kind == outbox.KindMerge })
	if i < 0 || ops[i].State != outbox.Done || ops[i].ChangeID != string(id) {
		return p, merge, false, nil
	}
	p, err := (approvalCore{store: u.store, signer: u.signer}).cleanupPayload(ops)
	if errors.Is(err, outbox.ErrBadSignature) || errors.Is(err, outbox.ErrRevoked) {
		return p, merge, false, nil
	}
	if err != nil {
		return p, merge, false, err
	}
	at, err := u.around(ctx, id)
	if err != nil {
		return p, merge, false, ignoreNotFound(err)
	}
	return p, ops[i], sameChange(at, p), nil
}

// RetryCleanup tries the steps plan showed again, after the user said yes to them: those of
// the approval shown only, and none that plan did not show. Nothing is taken before GitHub
// (or this process's own merge) says that the pull request was merged; a step stopped is
// left as it was.
func (u *Cleanup) RetryCleanup(ctx context.Context, by actor.Actor, plan readmodel.RetryPlan) (readmodel.CleanupResult, error) {
	var res readmodel.CleanupResult
	if err := checkCleanup(by); err != nil {
		return res, err
	}
	u.run.Lock()
	defer u.run.Unlock()
	p, rows, err := u.retryable(ctx, plan.ChangeID)
	if err != nil {
		return res, err
	}
	if rows[0].ApprovalID != plan.ApprovalID {
		return res, i18n.Errorf(tRetryChanged)
	}
	otherHead := false
	if _, proven := u.proofs.of(plan.ApprovalID, p.HeadOID); !proven {
		made, merged, err := u.sync.mergedHead(ctx, plan.ChangeID, p)
		if err != nil {
			if ctx.Err() != nil {
				return res, err
			}
			return res, i18n.Errorf(tRetryUnread, readmodel.MessageText(i18n.Default(), err))
		}
		if !merged {
			return res, i18n.Errorf(tRetryUnmerged)
		}
		otherHead = made.head != p.HeadOID
	}
	at, err := u.around(ctx, plan.ChangeID)
	if err != nil {
		return res, err
	}
	out := readmodel.CleanupChange{ChangeID: plan.ChangeID, Number: p.Number}
	for _, r := range rows {
		if !slices.ContainsFunc(plan.Steps, func(s readmodel.CleanupDone) bool { return s.Step == r.Step }) {
			continue
		}
		if r.Step == review.CleanupWorktree && !otherHead && u.moveFirst(ctx, p, at) {
			res.Move, res.Left = true, true // the caller leaves it (Left), and asks again with plan
			break
		}
		done, waits, err := u.step(ctx, plan.ChangeID, plan.ApprovalID, r.Step, p, "", otherHead, true)
		if err != nil {
			return res, err
		}
		if waits {
			res.Left = true
			break
		}
		if done != nil {
			out.Steps = append(out.Steps, *done)
		}
	}
	if len(out.Steps) > 0 {
		res.Changes = append(res.Changes, out)
	}
	return res, ctx.Err()
}

// maxSettle bounds the steps kept that one run looks at again.
const maxSettle = 20

// settle records the steps kept or failed whose worktree or branch the user removed by hand
// as done (design-merge.md 5.3). It removes nothing: where to look is the signed payload's.
func (u *Cleanup) settle(ctx context.Context) error {
	var rows []review.CleanupRow
	if err := u.store.View(ctx, func(tx ReadTx) error {
		var err error
		rows, err = tx.CleanupsLeft()
		return err
	}); err != nil {
		return err
	}
	for i, r := range rows {
		if i >= maxSettle || ctx.Err() != nil {
			break
		}
		p, _, ok, err := u.signedCleanup(ctx, r.ChangeID, r.ApprovalID)
		if err != nil {
			return err
		}
		if !ok || !slices.Contains(p.Cleanup.Steps(), r.Step) || !u.gone(ctx, r.Step, p) {
			continue
		}
		now := u.now()
		if err := u.store.Update(ctx, func(tx Tx) error {
			taken, err := tx.RetakeCleanup(r.ChangeID, r.ApprovalID, r.Step, u.owner, now, now.Add(review.CleanupLease))
			if err != nil || !taken {
				return err
			}
			_, err = tx.EndCleanup(review.CleanupRow{ChangeID: r.ChangeID, ApprovalID: r.ApprovalID, Step: r.Step, State: review.CleanupDone, UpdatedAt: now}, u.owner)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// gone reports whether what step is on is there no more.
func (u *Cleanup) gone(ctx context.Context, step review.CleanupStep, p outbox.MergePayload) bool {
	switch step {
	case review.CleanupFix:
		return u.git.WorktreeGone(p.Cleanup.Fix.Path)
	case review.CleanupWorktree:
		return u.git.WorktreeGone(p.Cleanup.Worktree.Path)
	case review.CleanupBranch:
		oid, ok, err := u.git.BranchMerged(ctx, p.Cleanup.Branch, p.HeadOID)
		return err == nil && ok && oid == ""
	}
	return false
}
