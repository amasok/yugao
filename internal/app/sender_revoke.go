package app

import (
	"context"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The revocations of what is done (#231). An operation done is recorded so in the store
// first, and what it revokes (Signer.Revoke, where only the host writes) is written after
// that transaction: a revocation that fails then (or a process that ends between the two)
// leaves an approval done in the store but not revoked, which a store written back would
// send again. So each send begins by revoking again what the approvals done should have
// revoked and have not (healRevokes); a revocation that fails is counted in the send's
// result (SendResult.RevokeFailed) and tried again at the next send.

// revoke revokes ids, after the transaction that recorded their operations done: one that
// cannot be written is counted in res, and revoked again by a later send (healRevokes).
func (p *sender) revoke(res *readmodel.SendResult, ids ...string) {
	for _, id := range ids {
		if err := p.signer.Revoke(id); err != nil {
			res.RevokeFailed++
		}
	}
}

// maxHealRevokes bounds the revocations one send writes again; the rest wait for the next.
const maxHealRevokes = maxSendSteps

// healRevokes revokes again, holding the send lock, what the operations done should have
// revoked (owedRevokes) and the list of the revoked does not have. The store can be
// written from a sandbox, so only an approval whose every row the host signed
// (approvalCore.verifySigned) is revoked, and at most maxHealRevokes in one send: rows
// written to the store make no revocation, and cannot fill the list.
//
// Only ctx's end is returned. A store that cannot be read here (a broken row) is counted
// in res and the send goes on (#239): what is sent is still verified against the
// signatures and the list of the revoked, each operation on its own (approvalCore.verify).
func (p *sender) healRevokes(ctx context.Context, res *readmodel.SendResult) error {
	var ops []outbox.Op
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		ops, err = tx.OpStatesOfDone()
		return err
	}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// How many are owed is not known: counted as one.
		res.RevokeFailed++
		return nil
	}
	owed := owedRevokes(ops)
	var have map[string]bool
	if len(owed) > 0 {
		var err error
		if have, err = p.signer.RevokedIDs(); err != nil {
			// Not known which are revoked: each counts as not revoked now, and is looked at
			// again at the next send. What is sent is still verified against the list.
			res.RevokeFailed += len(owed)
			return nil
		}
	}
	// What owes nothing more is not read again by the next sends (#237). A mark that cannot
	// be written is no revocation that failed: the next send reads them again and marks them.
	if settled := settledApprovals(ops, have); len(settled) > 0 {
		if err := p.store.Update(ctx, func(tx Tx) error { return tx.SettleRevokes(settled...) }); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if len(owed) == 0 {
		return nil
	}
	var missing []string
	for _, id := range owed {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	var signed []string
	if err := p.store.View(ctx, func(tx ReadTx) error {
		ok := map[string]bool{} // by approval
		for _, id := range missing {
			ap, _, _ := strings.Cut(id, "#")
			yes, seen := ok[ap]
			if !seen {
				// A row that cannot be read is not the user's approval: not revoked.
				if approval, err := tx.OpsOfApproval(ap); err == nil {
					yes, _ = p.core().verifySigned(approval)
				}
				ok[ap] = yes
			}
			if yes {
				signed = append(signed, id)
				if len(signed) == maxHealRevokes {
					return nil
				}
			}
		}
		return nil
	}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res.RevokeFailed += len(missing)
		return nil
	}
	p.revoke(res, signed...)
	return nil
}

// settledApprovals are the approvals of ops (by approval, as OpStatesOfDone reads them)
// that owe no revocation more (#237): every operation finished (done or discarded), and
// every id they revoke (owedRevokes) in have, the list of the revoked. One revoked in this
// send is settled by the next.
func settledApprovals(ops []outbox.Op, have map[string]bool) []string {
	var out []string
	for i := 0; i < len(ops); {
		j := i
		for j < len(ops) && ops[j].ApprovalID == ops[i].ApprovalID {
			j++
		}
		a := ops[i:j]
		i = j
		if !slices.ContainsFunc(a, func(o outbox.Op) bool { return !o.State.Finished() }) &&
			!slices.ContainsFunc(owedRevokes(a), func(id string) bool { return !have[id] }) {
			out = append(out, a[0].ApprovalID)
		}
	}
	return out
}

// owedRevokes are what the operations done of ops (every operation of each approval with
// one done, by approval) revoke, as the finishes revoke them: an approval whose every
// operation is done, the approval; an approval to publish with a review request whose
// create is done, its push and its create alone (finishCreate); an approval to respond whose
// review request is done, that request alone (finishRespond); an approval to merge whose
// merge is done, with a branch on GitHub not, what is done alone (revokeDone). An approval with an
// operation not done (pending, sending, failed, held, discarded) is otherwise not revoked
// here: what it has still to send is not stopped, and one discarded was revoked when it
// was discarded.
func owedRevokes(ops []outbox.Op) []string {
	var out []string
	for i := 0; i < len(ops); {
		j := i
		for j < len(ops) && ops[j].ApprovalID == ops[i].ApprovalID {
			j++
		}
		a := ops[i:j]
		i = j
		all, request, created := true, false, false
		for _, x := range a {
			all = all && x.State == outbox.Done
			request = request || x.Kind == outbox.KindRequest
			created = created || (x.Kind == outbox.KindCreatePR && x.State == outbox.Done)
		}
		switch {
		case all:
			out = append(out, a[0].ApprovalID)
		case a[0].ApprovalKind == outbox.ApprovalPublish && request && created:
			for _, x := range a {
				if x.State == outbox.Done && (x.Kind == outbox.KindPush || x.Kind == outbox.KindCreatePR) {
					out = append(out, revokeID(x.ApprovalID, x.Seq))
				}
			}
		case a[0].ApprovalKind == outbox.ApprovalRespond:
			for _, x := range a {
				if x.State == outbox.Done && x.Kind == outbox.KindRequest {
					out = append(out, revokeID(x.ApprovalID, x.Seq))
				}
			}
		case a[0].ApprovalKind == outbox.ApprovalMerge:
			for _, x := range a {
				if x.State == outbox.Done {
					out = append(out, revokeID(x.ApprovalID, x.Seq))
				}
			}
		}
	}
	return out
}
