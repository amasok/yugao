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
	"github.com/amasok/yugao/internal/readmodel"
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
// waits in a group (design-approve.md 4 章), unless the TUI's user approves it on a screen of
// its own that no list of what to send takes the place of (ownScreen: the group's items are
// approved then); else its operations are built as the store and git are now, check (when
// given) sees them, the change's held, failed and pending operations are discarded (their
// approvals revoked), the new ones go in signed, and an item of a group approved before of
// the same screen is pointed at the new approval. seen shows that the user saw it.
func (a approvalCore) queue(ctx context.Context, by actor.Actor, pl approvalPlan, seen seenProof, check func(Tx, []outbox.Op) error) ([]outbox.Op, error) {
	id, kind := pl.screen()
	var own []review.ChangeID
	if o, ok := pl.(ownScreen); ok && by == actor.UserTUI {
		own = o.approves()
	}
	return a.queueAll(ctx, by, approveOnce{now: pl.at(),
		plans: func(tx Tx) ([]groupPlan, error) {
			plans := []groupPlan{{change: id, kind: kind, plan: pl, check: check}}
			if len(own) > 0 {
				return plans, nil
			}
			return plans, inGroup(ctx, tx, a.git, id, kind)
		},
		seen: seen,
		queued: func(tx Tx, ops [][]outbox.Op) error {
			if err := tx.ReapproveGroupItem(id, kind, approvalOf(ops[0])); err != nil {
				return err
			}
			return a.approveItems(ctx, tx, own, kind, approvalOf(ops[0]), pl.at())
		}})
}

// ownScreen is a plan the TUI approves on a screen of its own though it waits in a group
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 5 章): a merge, and the publishing of several
// layers, which ApproveAll takes none of.
type ownScreen interface {
	approves() []review.ChangeID // nil: it is not one
}

// approveItems writes approved, by approvalID, the items of the groups not discarded that
// wait on the screens of kind of the changes ids. Of items asked for together it takes all or
// none (ErrLabelSplit), but for a merge, which is approved one pull request at a time.
func (a approvalCore) approveItems(ctx context.Context, tx Tx, ids []review.ChangeID, kind, approvalID string, now time.Time) error {
	plans := make([]groupPlan, len(ids))
	for i, id := range ids {
		plans[i] = groupPlan{change: id, kind: kind}
	}
	done := map[review.GroupID]bool{}
	for _, id := range ids {
		live, err := tx.LiveGroupItemsFor(id)
		if err != nil {
			return err
		}
		for _, it := range live {
			if it.Kind != kind || done[it.GroupID] {
				continue
			}
			gr, ok, err := tx.Group(it.GroupID)
			if err != nil {
				return err
			}
			c, err := tx.Change(id)
			if err != nil {
				return err
			}
			if !ok || gr.Discarded() || !groupDigestSame(ctx, tx, a.git, c, it) {
				continue
			}
			done[gr.ID] = true
			items, err := tx.GroupItems(gr.ID)
			if err != nil {
				return err
			}
			if kind == readmodel.ScreenMerge {
				for i := range items {
					items[i].Label = ""
				}
			}
			here, err := a.asAsked(ctx, tx, items, plans)
			if err != nil {
				return err
			}
			marks, err := itemPlans(items, here)
			if errors.Is(err, ErrLabelSplit) {
				return i18n.Errorf(tLabelSplitOwn, err)
			}
			if err != nil {
				return err
			}
			ns, by := make([]int, len(marks)), make([]string, len(marks))
			for i, m := range marks {
				ns[i], by[i] = m.n, approvalID
			}
			if err := tx.MarkGroupItemsApproved(gr.ID, ns, by, now); err != nil {
				return err
			}
			if err := tx.BumpGroupRev(gr.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// asAsked are those of plans whose item of items, if any, is of the contents asked for: one
// whose contents changed since is not in the group any more, and is not written approved.
func (a approvalCore) asAsked(ctx context.Context, tx Tx, items []review.GroupItem, plans []groupPlan) ([]groupPlan, error) {
	var out []groupPlan
	for _, gp := range plans {
		same := true
		for _, it := range items {
			if it.Change != gp.change || it.Kind != gp.kind || it.Excluded() || it.Approved() {
				continue
			}
			c, err := tx.Change(gp.change)
			if err != nil {
				return nil, err
			}
			same = groupDigestSame(ctx, tx, a.git, c, it)
		}
		if same {
			out = append(out, gp)
		}
	}
	return out, nil
}

// approveOnce is what is approved at once, at one time (queueAll). ops[i] is what plans' i
// makes: none for link_pr.
type approveOnce struct {
	now time.Time
	// plans gives the screens approved, in their order, what is asked of the store before any
	// is built checked in tx.
	plans func(tx Tx) ([]groupPlan, error)
	// seen shows that the user saw what the operations of all of them send, before anything of
	// the outbox is written. nil: nothing is approved.
	seen seenProof
	// queued is called with what was queued, to write it in the groups.
	queued func(tx Tx, ops [][]outbox.Op) error
}

// queueAll is the one way approvals go into the store (openspec/changes/archive/2026-12-26-send-all
// design-approve.md 2.1): in one transaction, every plan is built and checked first; then
// what they take the place of (held, failed, pending) is discarded, each operation once,
// the screens' choices of the drafts written, and the new operations signed and put.
// Anything refused rolls all back: nothing is approved. What was discarded is revoked last,
// once all of it passed: the key's revocations are not rolled back with the transaction,
// and should the commit itself fail, the approvals discarded are held, not sent. The
// operations queued are given, in the plans' order.
func (a approvalCore) queueAll(ctx context.Context, by actor.Actor, all approveOnce) ([]outbox.Op, error) {
	if all.seen == nil {
		return nil, ErrNotSeen
	}
	var out []outbox.Op
	err := a.store.Update(ctx, func(tx Tx) error {
		out = nil
		plans, err := all.plans(tx)
		if err != nil {
			return err
		}
		ops, old := make([][]outbox.Op, len(plans)), make([][]outbox.Op, len(plans))
		for i, gp := range plans {
			if ops[i], old[i], err = gp.build(ctx, tx, by, all.now); err != nil {
				return gp.fail(err)
			}
		}
		if err := all.seen(ctx, tx, plans, ops); err != nil {
			return err
		}
		var revoked []string
		later := func(id string) error {
			revoked = append(revoked, id)
			return nil
		}
		gone := map[string]bool{}
		for i, gp := range plans {
			for _, o := range old[i] {
				if gone[o.ID] {
					continue
				}
				gone[o.ID] = true
				if _, err := discardOp(tx, o, false, later, all.now); err != nil {
					return gp.fail(err)
				}
			}
		}
		for _, gp := range plans {
			if d, ok := gp.plan.(drafter); ok {
				// The screen's choices of the drafts reach the store with the approval (drafts.go).
				if err := d.settle(tx); err != nil {
					return gp.fail(err)
				}
			}
		}
		for i, gp := range plans {
			for k, o := range ops[i] {
				if o.Signature, err = a.signer.Sign(outbox.SignedMessage(o)); err != nil {
					return gp.fail(err)
				}
				if err := tx.InsertOp(o); err != nil {
					return gp.fail(err)
				}
				ops[i][k] = o
			}
			out = append(out, ops[i]...)
		}
		if err := all.queued(tx, ops); err != nil {
			return err
		}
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
	return out, nil
}

// build makes gp's operations in tx, seen by its check, and gives the unfinished ones they
// take the place of. link_pr has none: its approval is written here (linkApproval.apply).
func (gp groupPlan) build(ctx context.Context, tx Tx, by actor.Actor, now time.Time) (ops, old []outbox.Op, err error) {
	if l := gp.linkAp; l != nil {
		if err := l.apply(tx, by, now); err != nil {
			return nil, nil, err
		}
		if gp.record != nil {
			return nil, nil, gp.record(tx, l.approvalID, now)
		}
		return nil, nil, nil
	}
	ops, s, err := gp.plan.build(ctx, tx, by)
	if err != nil {
		return nil, nil, err
	}
	if len(ops) == 0 {
		return nil, nil, ErrChanged // an approval of nothing is none
	}
	if gp.check != nil {
		if err := gp.check(tx, ops); err != nil {
			return nil, nil, err
		}
	}
	for _, o := range s.all {
		if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
			old = append(old, o)
		}
	}
	return ops, old, nil
}

// inGroup is ErrInGroup naming the group in which change id's screen of kind waits
// (design-approve.md 4 章): an item of it neither excluded nor approved, in a group not
// discarded, whose contents' digest is still the item's. nil when there is none (an item
// excluded or changed does not hold the screen back).
func inGroup(ctx context.Context, tx ReadTx, git GroupGit, id review.ChangeID, kind string) error {
	return inOtherGroup(ctx, tx, git, id, kind, "")
}

// inOtherGroup is inGroup of the groups but own ("": of all).
func inOtherGroup(ctx context.Context, tx ReadTx, git GroupGit, id review.ChangeID, kind string, own review.GroupID) error {
	live, err := tx.LiveGroupItemsFor(id)
	if err != nil || len(live) == 0 {
		return err
	}
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	for _, it := range live {
		if it.Kind != kind || it.GroupID == own {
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

// groupPlan is one screen of what is approved at once (alone, in a group, or by ApproveAll)
// checked before its transaction: the screen's change and kind, and either its plan (with
// check, the browser's) or link_pr's approval (with record, the browser's).
type groupPlan struct {
	n      int // the group's item it is (0: approved by its screen alone, or by ApproveAll)
	change review.ChangeID
	kind   string
	plan   approvalPlan
	check  func(Tx, []outbox.Op) error
	linkAp *linkApproval
	record func(tx Tx, approvalID string, at time.Time) error
	web    bool   // approved with a passkey's proof: a change found is one since the proof
	proven string // the fingerprint the passkey's challenge names (the browser's)
}

// fail is err of gp, naming the group's item: ErrChanged is ErrChangedSinceProof in the
// browser.
func (gp groupPlan) fail(err error) error {
	if gp.web {
		err = sinceProof(err)
	}
	if gp.n == 0 {
		return err
	}
	return i18n.Errorf(tGroupItemAt, err, gp.n)
}

// approvalOf is the approval ops, those of one screen, are of: "" for none (link_pr's).
func approvalOf(ops []outbox.Op) string {
	if len(ops) == 0 {
		return ""
	}
	return ops[0].ApprovalID
}

// queueGroup approves the items of group groupID at rev in one transaction
// (design-approve.md 2.2): the group read again at rev (ErrGroupChanged when it moved or
// was discarded); plans must be exactly the items the group's approval takes now (none
// more, none less: ErrGroupChanged, naming the item when one is no longer taken); each
// approved as alone (queueAll), the items written approved with their approvals, and the
// group's rev raised. The operations queued are given, in the items' order.
func (a approvalCore) queueGroup(ctx context.Context, by actor.Actor, groupID string, rev int, plans []groupPlan,
	seen seenProof, now time.Time) ([]outbox.Op, error) {
	var gid review.GroupID
	var approvable []int
	inOrder := func(tx Tx) ([]groupPlan, error) {
		gr, items, err := groupFor(tx, groupID, rev)
		if err != nil {
			return nil, err
		}
		gid = gr.ID
		states, err := groupItemStates(ctx, tx, a.git, items)
		if err != nil {
			return nil, err
		}
		approvable, _ = groupApprovable(items, states)
		planOf := map[int]int{} // item n → index in plans
		for i, gp := range plans {
			j := slices.IndexFunc(items, func(it review.GroupItem) bool { return it.Change == gp.change && it.Kind == gp.kind })
			if j < 0 {
				return nil, review.ErrGroupChanged
			}
			n := items[j].N
			if !slices.Contains(approvable, n) {
				return nil, i18n.Errorf(tGroupItemAt, review.ErrGroupChanged, n)
			}
			if _, dup := planOf[n]; dup {
				return nil, review.ErrGroupChanged
			}
			planOf[n] = i
		}
		if len(approvable) == 0 {
			return nil, review.ErrGroupNothing
		}
		if len(planOf) != len(approvable) {
			return nil, review.ErrGroupChanged
		}
		out := make([]groupPlan, len(approvable))
		for k, n := range approvable {
			out[k] = plans[planOf[n]]
			out[k].n = n
		}
		return out, nil
	}
	return a.queueAll(ctx, by, approveOnce{now: now, plans: inOrder, seen: seen, queued: func(tx Tx, ops [][]outbox.Op) error {
		ids := make([]string, len(ops))
		for k := range approvable {
			ids[k] = approvalOf(ops[k])
		}
		if err := tx.MarkGroupItemsApproved(gid, approvable, ids, now); err != nil {
			return err
		}
		return tx.BumpGroupRev(gid)
	}})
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
