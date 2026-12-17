package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/termsafe"
)

// The core of approving (ADR 0100, design.md 7.5): an approval's operations go into the
// store signed (queue), and an operation reaches the Remote only as an outbox.Verified,
// which only verify and check make here. The use cases build what is approved
// (approvalPlan) and send what is verified; neither signs nor checks a signature itself.

// approvalPlan is an approval of one confirmation screen, checked before its transaction.
// build checks it against the store and git as they are in tx, and makes its operations
// without writing anything: Approve*, ApproveVerified and ApprovalDigests share it, so the
// fingerprint a screen is bound to is the one its approval queues.
type approvalPlan interface {
	build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error)
	at() time.Time
}

// approvalCore is what signs an approval's operations and checks them: the store and the
// key only the host has.
type approvalCore struct {
	store  Store
	signer Signer
}

// core is p's approvalCore.
func (p *Publish) core() approvalCore { return approvalCore{store: p.store, signer: p.signer} }

// queue approves pl in one transaction: its operations are built as the store and git are
// now, check (when given) sees them, the change's held, failed and pending operations are
// discarded (their approvals revoked), and the new ones go in signed.
func (a approvalCore) queue(ctx context.Context, by actor.Actor, pl approvalPlan, check func(Tx, []outbox.Op) error) ([]outbox.Op, error) {
	now := pl.at()
	var ops []outbox.Op
	err := a.store.Update(ctx, func(tx Tx) error {
		built, s, err := pl.build(ctx, tx, by)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(tx, built); err != nil {
				return err
			}
		}
		for _, o := range s.all {
			if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
				// Revoked first: should the transaction fail, the approval is held, not sent.
				if err := a.signer.Revoke(o.ApprovalID); err != nil {
					return err
				}
				if err := o.Discard(now); err != nil {
					return err
				}
				if err := tx.UpdateOp(o); err != nil {
					return err
				}
			}
		}
		if d, ok := pl.(drafter); ok {
			// The screen's choices of the drafts reach the store with the approval (drafts.go).
			if err := d.settle(tx); err != nil {
				return err
			}
		}
		ops = built
		for i := range ops {
			if ops[i].Signature, err = a.signer.Sign(outbox.SignedMessage(ops[i])); err != nil {
				return err
			}
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	return ops, err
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

// check is o made verified on its own (its signature, and that neither its approval nor o
// was revoked): for another row of the approval a Remote is handed with the one sent (the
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
