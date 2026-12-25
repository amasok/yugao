package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The core of approving (ADR 0100, design.md 7.5): an approval's operations go into the
// store signed (queue), and an operation reaches RemoteSender only as an outbox.Verified,
// which only verify and check make here. The use cases build what is approved
// (approvalPlan) and send what is verified; neither signs nor checks a signature itself.

// approvalPlan is an approval of one confirmation screen, checked before its transaction.
// build checks it against the store and git as they are in tx, and makes its operations
// without writing anything: Approve*, ApproveVerified and ApprovalDigests share it, so the
// fingerprint a screen is bound to is the one its approval queues.
//
// When an approval comes to depend on something more (a column of the store, a reading of
// git, a setting), the rule is:
//
//   - The screen gets a field for it, and build compares that field with what tx and git
//     say now (ErrChanged when they differ). screen_fields_test.go sees only the fields a
//     screen has: what build reads and no screen shows, no test finds.
//   - The field gets a row in that test's table, with what changing it does (refused,
//     sent, kept or told) written by hand, not made from the code.
//   - The pull request and a draft are compared with samePR and sameDraft
//     (approval_match.go), in the order the kind's build had: the first difference is
//     the error the user reads. What only one kind compares stays in its build.
//   - A check made before the transaction is made again in build: only what build sees is
//     what was approved.
type approvalPlan interface {
	build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error)
	at() time.Time
	// screen is the change and the kind (readmodel.Screen*) of the screen approved.
	screen() (review.ChangeID, string)
}

// approvalCore is what signs an approval's operations and checks them: the store and the
// key only the host has, and git's branches the groups' contents' digests read (nil for
// the sender, which approves nothing).
type approvalCore struct {
	store  Store
	signer Signer
	git    GroupGit
}

// core is p's approvalCore.
func (p *Publish) core() approvalCore {
	return approvalCore{store: p.store, signer: p.signer, git: p.git}
}

// queue approves pl alone in one transaction: refused with ErrInGroup while its screen
// waits in a group (design-approve.md 4 章); else its operations are built as the store
// and git are now, check (when given) sees them, the change's held, failed and pending
// operations are discarded (their approvals revoked), the new ones go in signed, and an
// item of a group approved before of the same screen is pointed at the new approval.
func (a approvalCore) queue(ctx context.Context, by actor.Actor, pl approvalPlan, check func(Tx, []outbox.Op) error) ([]outbox.Op, error) {
	var ops []outbox.Op
	err := a.store.Update(ctx, func(tx Tx) error {
		id, kind := pl.screen()
		if err := inGroup(ctx, tx, a.git, id, kind); err != nil {
			return err
		}
		var err error
		if ops, err = a.queueIn(ctx, tx, by, pl, check, a.signer.Revoke); err != nil {
			return err
		}
		if len(ops) == 0 {
			return nil
		}
		return tx.ReapproveGroupItem(id, kind, ops[0].ApprovalID)
	})
	if err != nil {
		return nil, err
	}
	return ops, nil
}

// queueIn is the approval of pl in tx (queue's and queueGroup's): its operations built,
// seen by check, the change's unfinished ones discarded (their approvals given to revoke),
// and the new ones signed and put.
func (a approvalCore) queueIn(ctx context.Context, tx Tx, by actor.Actor, pl approvalPlan, check func(Tx, []outbox.Op) error,
	revoke func(approvalID string) error) ([]outbox.Op, error) {
	now := pl.at()
	built, s, err := pl.build(ctx, tx, by)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(tx, built); err != nil {
			return nil, err
		}
	}
	for _, o := range s.all {
		if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
			if _, err := discardOp(tx, o, false, revoke, now); err != nil {
				return nil, err
			}
		}
	}
	if d, ok := pl.(drafter); ok {
		// The screen's choices of the drafts reach the store with the approval (drafts.go).
		if err := d.settle(tx); err != nil {
			return nil, err
		}
	}
	ops := built
	for i := range ops {
		if ops[i].Signature, err = a.signer.Sign(outbox.SignedMessage(ops[i])); err != nil {
			return nil, err
		}
	}
	for _, o := range ops {
		if err := tx.InsertOp(o); err != nil {
			return nil, err
		}
	}
	return ops, nil
}

// inGroup is ErrInGroup naming the group in which change id's screen of kind waits
// (design-approve.md 4 章): an item of it neither excluded nor approved, in a group not
// discarded, whose contents' digest is still the item's. nil when there is none (an item
// excluded or changed does not hold the screen back).
func inGroup(ctx context.Context, tx ReadTx, git GroupGit, id review.ChangeID, kind string) error {
	live, err := tx.LiveGroupItemsFor(id)
	if err != nil || len(live) == 0 {
		return err
	}
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	for _, it := range live {
		if it.Kind != kind {
			continue
		}
		gr, ok, err := tx.Group(it.GroupID)
		if err != nil {
			return err
		}
		if ok && !gr.Discarded() && groupDigestSame(ctx, tx, git, c, it) {
			return review.InGroupError(gr.ID)
		}
	}
	return nil
}

// groupPlan is an item of a group's approval checked before its transaction: the screen's
// change and kind, and either its plan (with check, the browser's) or link_pr's approval
// (with record, the browser's).
type groupPlan struct {
	change review.ChangeID
	kind   string
	plan   approvalPlan
	check  func(Tx, []outbox.Op) error
	linkAp *linkApproval
	record func(tx Tx, approvalID string, at time.Time) error
	web    bool // approved with a passkey's proof: a change found is one since the proof
}

// fail is err of item n: ErrChanged is ErrChangedSinceProof in the browser.
func (gp groupPlan) fail(err error, n int) error {
	if gp.web {
		err = sinceProof(err)
	}
	return i18n.Errorf(tGroupItemAt, err, n)
}

// queueGroup approves the items of group groupID at rev in one transaction
// (design-approve.md 2.2): the group read again at rev (ErrGroupChanged when it moved or
// was discarded); plans must be exactly the items the group's approval takes now (none
// more, none less: ErrGroupChanged, naming the item when one is no longer taken); each
// approved as alone (queueIn, or link_pr's store part), the items written approved with
// their approvals, and the group's rev raised. Anything refused rolls all back: nothing is
// approved. The approvals the items' approvals discard are revoked last, once every item
// passed (the key's revocations are not rolled back with the transaction). The operations
// queued are given, in the items' order.
func (a approvalCore) queueGroup(ctx context.Context, by actor.Actor, groupID string, rev int, plans []groupPlan,
	now time.Time) ([]outbox.Op, error) {
	var all []outbox.Op
	err := a.store.Update(ctx, func(tx Tx) error {
		all = nil
		gr, items, err := groupFor(tx, groupID, rev)
		if err != nil {
			return err
		}
		states, err := groupItemStates(ctx, tx, a.git, items)
		if err != nil {
			return err
		}
		approvable, _ := groupApprovable(items, states)
		planOf := map[int]int{} // item n → index in plans
		for i, gp := range plans {
			j := slices.IndexFunc(items, func(it review.GroupItem) bool { return it.Change == gp.change && it.Kind == gp.kind })
			if j < 0 {
				return review.ErrGroupChanged
			}
			n := items[j].N
			if !slices.Contains(approvable, n) {
				return i18n.Errorf(tGroupItemAt, review.ErrGroupChanged, n)
			}
			if _, dup := planOf[n]; dup {
				return review.ErrGroupChanged
			}
			planOf[n] = i
		}
		if len(approvable) == 0 {
			return review.ErrGroupNothing
		}
		if len(planOf) != len(approvable) {
			return review.ErrGroupChanged
		}
		ids := make([]string, len(approvable))
		var revoked []string
		later := func(id string) error {
			revoked = append(revoked, id)
			return nil
		}
		for k, n := range approvable {
			gp := plans[planOf[n]]
			if gp.linkAp != nil {
				if err := gp.linkAp.apply(tx, by, now); err != nil {
					return gp.fail(err, n)
				}
				if gp.record != nil {
					if err := gp.record(tx, gp.linkAp.approvalID, now); err != nil {
						return gp.fail(err, n)
					}
				}
				continue // link_pr's item has no operations ("")
			}
			ops, err := a.queueIn(ctx, tx, by, gp.plan, gp.check, later)
			if err != nil {
				return gp.fail(err, n)
			}
			if len(ops) == 0 {
				return i18n.Errorf(tGroupItemAt, ErrChanged, n)
			}
			ids[k] = ops[0].ApprovalID
			all = append(all, ops...)
		}
		if err := tx.MarkGroupItemsApproved(gr.ID, approvable, ids, now); err != nil {
			return err
		}
		if err := tx.BumpGroupRev(gr.ID); err != nil {
			return err
		}
		// Revoked before the commit: should it fail, the approvals discarded are held, not
		// sent (as queue's).
		for _, id := range revoked {
			if err := a.signer.Revoke(id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return all, nil
}

// errNotInApproval is an operation that is no longer among its approval's rows (moved out
// of it, or away, since it was read): not sent, and not recorded either.
var errNotInApproval = errors.New("app: the operation is not in its approval")

// verify is o, the next operation of approval (its rows as the store has them now), made
// verified (design.md 7.5): every row of the approval has a good signature, so that a
// create whose push was written from elsewhere stops too; o is taken from those rows (o
// itself was read in another transaction, and may have been written since); and neither
// the approval nor o was revoked (a signed approval the user discarded, or that was done,
// brought back by writing its state in the store). errNotInApproval: o is not among the
// rows; any other error is why o is held (verifyMessage).
func (a approvalCore) verify(o outbox.Op, approval []outbox.Op) (outbox.Verified, error) {
	for _, x := range approval {
		ok, err := a.signer.Verify(outbox.SignedMessage(x), x.Signature)
		if err != nil {
			return outbox.Verified{}, err
		}
		if !ok {
			return outbox.Verified{}, outbox.ErrBadSignature
		}
	}
	for _, x := range approval {
		if x.ID == o.ID {
			return a.check(x)
		}
	}
	return outbox.Verified{}, errNotInApproval
}

// discardOp throws away operation o in tx, and gives it as it was written: the one place an
// operation is discarded (archtest/discard_test.go). What it revokes (discardRevokes; with
// keepCleanup its approval only, so that what is cleaned up here after its merge goes on) is
// given to revoke first: a revocation is written to a file and is not rolled back with the
// transaction, so that, should the transaction fail, the approval is held, not sent. (A
// group's approval keeps them, and revokes them before its commit: queueGroup.)
func discardOp(tx Tx, o outbox.Op, keepCleanup bool, revoke func(approvalID string) error, now time.Time) (outbox.Op, error) {
	revokes := discardRevokes(o)
	if keepCleanup {
		revokes = []string{o.ApprovalID}
	}
	for _, id := range revokes {
		if err := revoke(id); err != nil {
			return o, err
		}
	}
	if err := o.Discard(now); err != nil {
		return o, err
	}
	return o, tx.UpdateOp(o)
}

// discardRevokes are what throwing away operation o revokes: its approval, and for a merge
// its cleanup too (#258): a merge done revokes its approval as well, so only this tells one
// the user threw away from one done, should the store be written to say it is done.
func discardRevokes(o outbox.Op) []string {
	if o.ApprovalKind == outbox.ApprovalMerge {
		return []string{outbox.RevokeCleanupID(o.ApprovalID), o.ApprovalID}
	}
	return []string{o.ApprovalID}
}

// cleanupPayload is the merge of approval (its rows as the store has them) with the cleanup
// that may be done after it (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.1): every
// row signed by the host, the merge the one the fingerprint is of, and the cleanup not
// revoked (the approval was not thrown away). That the merge was made is the caller's to
// check: the store's word that it is done is not enough. Of a stack's merge it is the part
// of change's layer (outbox.MergeOf); a merge not of that change is ErrBadSignature.
func (a approvalCore) cleanupPayload(approval []outbox.Op, change string) (outbox.MergePayload, error) {
	ok, err := a.verifySigned(approval)
	if err != nil {
		return outbox.MergePayload{}, err
	}
	i := slices.IndexFunc(approval, func(o outbox.Op) bool { return o.Kind == outbox.KindMerge })
	if !ok || i < 0 {
		return outbox.MergePayload{}, outbox.ErrBadSignature
	}
	o := approval[i]
	if o.ApprovalKind != outbox.ApprovalMerge || o.Merge == nil || outbox.MergeDigest(*o.Merge, o.Viewer.ID) != o.Digest ||
		!outbox.LayersMatch(o) || !o.Merge.CleanupsValid() {
		return outbox.MergePayload{}, outbox.ErrBadSignature
	}
	p, ok := outbox.MergeOf(o, change)
	if !ok {
		return p, outbox.ErrBadSignature
	}
	revoked, err := a.signer.Revoked(outbox.RevokeCleanupID(o.ApprovalID))
	if err != nil {
		return outbox.MergePayload{}, err
	}
	if revoked {
		return outbox.MergePayload{}, outbox.ErrRevoked
	}
	return p, nil
}

// verifySigned reports whether approval, every row of one approval as the store has it,
// is the user's: each row carries the host's signature of itself; whether it was revoked is
// not looked at. What a send revokes again of what the store says is done (#231) is only
// ever such an approval, so rows written to the store from elsewhere make no revocation; nor
// does a merge's cleanup read anything else (cleanupPayload).
func (a approvalCore) verifySigned(approval []outbox.Op) (bool, error) {
	if len(approval) == 0 {
		return false, nil
	}
	for _, x := range approval {
		ok, err := a.signer.Verify(outbox.SignedMessage(x), x.Signature)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// check is o made verified on its own (its signature, and that neither its approval nor o
// was revoked): for another row of the approval RemoteSender is handed with the one sent (the
// review body a pending review is made with).
func (a approvalCore) check(o outbox.Op) (outbox.Verified, error) {
	return outbox.Verify(o, a.signer)
}

// verifyMessage is what an operation verify refused is held with.
func verifyMessage(err error) string {
	switch {
	case errors.Is(err, outbox.ErrBadSignature):
		return outbox.ErrBadSignature.Error()
	case errors.Is(err, outbox.ErrRevoked):
		return outbox.ErrRevoked.Error()
	}
	return termsafe.ErrorText(err).String()
}
