package app

import (
	"context"
	"errors"
	"slices"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Which operation a send takes next, and what one that did not go stops (openspec/changes/
// send-all design-approve.md 4 章). The rule itself is outbox's (order.go).

// reach is what the last operation tried found not reached (sender.away).
type reach int

const (
	reachedAll reach = iota
	remoteAway       // the git remote: only what needs a push waits
	gitHubAway       // GitHub's API, the login or a rate limit: everything waits
)

// awayOf is what report r of an operation of approval kind a says of the rest of the send. The
// approvals that go as they always did (a merge, the pull requests of a stack) stop only
// themselves.
func awayOf(a outbox.ApprovalKind, r outbox.Report) reach {
	switch {
	case r.Outcome != outbox.NotSent || !outbox.InOrder(a):
		return reachedAll
	case r.RemoteAway:
		return remoteAway
	}
	return gitHubAway
}

// unread is something an operation is checked against that could not be read now: the
// operation is not held for it but waits. remote: it says nothing of GitHub's API (the git
// remote, git, or an answer about this operation's repository alone), so only what needs a
// push waits with it: else an error of one change would keep every other's.
type unread struct {
	err    error
	remote bool
}

func (e *unread) Error() string               { return e.err.Error() }
func (e *unread) Unwrap() error               { return e.err }
func (e *unread) Localize(l i18n.Lang) string { return i18n.Message(l, e.err) }

// unreadReport is the report of an operation that waits for err; false: err is not unread.
func unreadReport(err error) (outbox.Report, bool) {
	var u *unread
	if !errors.As(err, &u) {
		return outbox.Report{}, false
	}
	return outbox.Report{Outcome: outbox.NotSent, RemoteAway: u.remote,
		Message: termsafe.String(tCannotReadBranch.F(i18n.Default(), i18n.Message(i18n.Default(), u.err)))}, true
}

// unreadAPI is err of a reading of GitHub's API as unread: everything waits only when GitHub
// was not reached or nobody is logged in. (A rate limit stops the rest at the next
// operation's check of the account.)
func unreadAPI(err error) error {
	all := errors.Is(err, outbox.ErrOffline) || errors.Is(err, outbox.ErrNotLoggedIn) || errors.Is(err, outbox.ErrNoGH)
	return &unread{err: err, remote: !all}
}

// remoteBranch is r.RemoteBranch, with the remote not reached told as unread.
func remoteBranch(ctx context.Context, r RemoteReader, url, branch string) (oid string, found bool, err error) {
	oid, found, err = r.RemoteBranch(ctx, url, branch)
	if errors.Is(err, outbox.ErrOffline) {
		err = &unread{err: err, remote: true}
	}
	return oid, found, err
}

// respondBranch is GitHub's branch of the pull request ap responds to. An approval without a
// push does not wait for the git remote: when that is not reached, GitHub's API is asked where
// the branch is.
func (p *sender) respondBranch(ctx context.Context, ap outbox.RespondPayload, url string, link review.PRLink, branch string) (string, bool, error) {
	oid, found, err := remoteBranch(ctx, p.reads, url, branch)
	var u *unread
	if ap.Push || !errors.As(err, &u) {
		return oid, found, err
	}
	hp, err := p.reads.HeadPulls(ctx, link.Owner, link.Name, branch)
	if err != nil {
		return "", false, unreadAPI(err)
	}
	return hp.BranchOID, hp.BranchOID != "", nil
}

// changeOps are the operations of pending operation o's change, with every one of the
// approvals that go by seq alone (a stack's merge has operations of other changes).
func changeOps(tx ReadTx, o outbox.Op) ([]outbox.Op, error) {
	id, err := storedChange(o.ChangeID)
	if err != nil {
		return tx.OpsOfApproval(o.ApprovalID) // sendOne says what is wrong with it
	}
	ops, err := tx.OpsOfChange(id)
	if err != nil {
		return nil, err
	}
	have, read := map[string]bool{}, map[string]bool{}
	for _, x := range ops {
		have[x.ID] = true
	}
	for _, x := range slices.Clone(ops) {
		if x.State != outbox.Pending || outbox.InOrder(x.ApprovalKind) || read[x.ApprovalID] {
			continue
		}
		read[x.ApprovalID] = true
		all, err := tx.OpsOfApproval(x.ApprovalID)
		if err != nil {
			return nil, err
		}
		for _, y := range all {
			if !have[y.ID] {
				have[y.ID] = true
				ops = append(ops, y)
			}
		}
	}
	return ops, nil
}

// pick chooses the operation to send next: the changes in the order their pending operations
// were approved, and in a change outbox.NextOf's. skip are the operations tried already in
// this send. of are the operations of next's change. The operations behind one held, failed or
// thrown away are held on the way (holdBehind).
func (p *sender) pick(ctx context.Context, skip map[string]bool) (next *outbox.Op, of []outbox.Op, err error) {
	var behind []string
	if err := p.store.View(ctx, func(tx ReadTx) error {
		next, of, behind = nil, nil, nil
		pending, err := tx.OpsInState(outbox.Pending)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, o := range pending {
			if skip[o.ID] || seen[o.ChangeID] {
				continue
			}
			seen[o.ChangeID] = true
			ops, err := changeOps(tx, o)
			if err != nil {
				return err
			}
			n, blocked := outbox.NextOf(ops, skip)
			if len(blocked) > 0 {
				behind = append(behind, o.ChangeID)
			}
			if n != nil {
				next, of = n, ops
				return nil
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for _, id := range behind {
		if err := p.holdBehind(ctx, id); err != nil {
			return nil, nil, err
		}
	}
	return next, of, nil
}

// holdBehind holds the pending operations of change id that wait for one held, failed or
// thrown away, read again in the transaction (the user may have sent that one again
// meanwhile).
func (p *sender) holdBehind(ctx context.Context, id string) error {
	change, err := storedChange(id)
	if err != nil {
		return nil // no change's: sendOne says so
	}
	now := p.now()
	return p.store.Update(ctx, func(tx Tx) error {
		ops, err := tx.OpsOfChange(change)
		if err != nil {
			return err
		}
		_, blocked := outbox.NextOf(ops, nil)
		for _, b := range blocked {
			why := tBehind
			if b.By.Kind == outbox.KindPush {
				why = tBehindPush
			}
			o := b.Op
			o.Hold(why.In(i18n.Default()), now)
			if err := tx.UpdateOp(o); err != nil {
				return err
			}
			if err := sendEvent(tx, now, o); err != nil {
				return err
			}
		}
		return nil
	})
}

// pushMoved checks, for a rewrite or an artifact, that what the push of the same y (of
// another approval: outbox.WaitsFor) put on GitHub is still there: it goes with the commits it
// was approved with. The operations of the push's own approval have it in their fingerprint
// (respondNow). It is asked before the pull request is read, for what is read is to be
// written over at once; stop: j's operation, unless that reading finds it sent already,
// ends with r.
func (p *sender) pushMoved(ctx context.Context, j sendJob) (r outbox.Report, stop bool, err error) {
	o := j.v.Op()
	held := func(msg string) (outbox.Report, bool, error) {
		return outbox.Report{Outcome: outbox.Moved, Message: msg}, true, nil
	}
	for id, approval := range j.s.byApprov {
		if id == o.ApprovalID {
			continue
		}
		i := slices.IndexFunc(approval, func(x outbox.Op) bool { return x.Kind == outbox.KindPush && outbox.WaitsFor(o, x) })
		if i < 0 {
			continue
		}
		// Done, its approval may be revoked: only its signatures are asked.
		ok, err := p.core().verifySigned(approval)
		if err != nil {
			return outbox.Report{}, true, err
		}
		pay := pushOf(approval[i])
		if !ok || pay == nil {
			return held(outbox.ErrBadSignature.Error())
		}
		oid, found, err := remoteBranch(ctx, p.reads, pay.PushURL, pay.Branch)
		if r, away := unreadReport(err); away {
			return r, true, nil
		}
		switch {
		case err != nil:
			return held(termsafe.String(tCannotReadBranch.F(i18n.Default(), i18n.Message(i18n.Default(), err))))
		case !found || oid != pay.OID:
			return held(tPushedMoved.In(i18n.Default()))
		}
	}
	return outbox.Report{}, false, nil
}

// pushOf is what push o sends (nil: it has no payload).
func pushOf(o outbox.Op) *outbox.PushPayload {
	switch {
	case o.Push != nil:
		return o.Push
	case o.Respond != nil:
		p := o.Respond.PushPayload()
		return &p
	}
	return nil
}
