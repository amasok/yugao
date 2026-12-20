package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/store"
)

// unsettledRead is how many operations OpStatesOfDone reads (the approvals not settled).
func (f *pubFix) unsettledRead(t *testing.T) int {
	t.Helper()
	n := 0
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		ops, err := tx.OpStatesOfDone()
		n = len(ops)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// An approval done whose revocation failed is not settled however many sends pass: the
// heal revokes it first, and only the send after that marks it (#237 の 3).
func TestAttackSettleNeverBeforeTheRevocationIsMade(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.signer.failRevokes(errRevokeDisk)
	if r := f.send(t); r.Sent != 2 || r.RevokeFailed != 1 {
		t.Fatalf("send = %+v", r)
	}
	for i := 0; i < 3; i++ {
		if r := f.send(t); r.RevokeFailed != 1 {
			t.Fatalf("send %d = %+v", i, r)
		}
		if n := f.unsettledRead(t); n != 2 {
			t.Fatalf("after failing send %d: %d operations read, want 2 (not settled)", i, n)
		}
	}
	f.signer.failRevokes(nil)
	if r := f.send(t); r.RevokeFailed != 0 {
		t.Fatalf("heal send = %+v", r)
	}
	if n := f.unsettledRead(t); n != 2 {
		t.Errorf("the send that revoked marks nothing yet: %d read, want 2", n)
	}
	if f.send(t); f.unsettledRead(t) != 0 {
		t.Errorf("the send after it settles")
	}
}

// The list of the revoked unreadable: what owes a revocation is not settled.
func TestAttackSettleNotWhenRevokedIDsUnreadable(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.send(t)
	for i := 0; i < 2; i++ {
		if r := f.sendWith(t, revokedIDsErr{f.signer}); r.RevokeFailed != 1 {
			t.Fatalf("send = %+v", r)
		}
		if n := f.unsettledRead(t); n != 2 {
			t.Fatalf("%d read, want 2", n)
		}
	}
}

// After the mark, a store written back (the operations pending again, the mark kept) sends
// nothing: the list of the revoked still refuses it.
func TestAttackSettledThenWrittenBackIsNotSentAgain(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.send(t)
	f.send(t)
	if n := f.unsettledRead(t); n != 0 {
		t.Fatalf("not settled: %d", n)
	}
	writes := f.remote.writes()
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL`)
	for i := 0; i < 2; i++ {
		if r := f.send(t); r.Sent != 0 {
			t.Errorf("send %d after the write back = %+v", i, r)
		}
	}
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL, revoke_settled = 0`)
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("a send with the mark cleared = %+v", r)
	}
	if f.remote.writes() != writes {
		t.Errorf("sent again: writes %d, were %d", f.remote.writes(), writes)
	}
}

// An approval to publish with a request GitHub refused is not settled (the request is still
// to send): its push and create are revoked, and it is read by every send until the request
// is done and the approval revoked.
func TestAttackSettleWaitsForTheRequest(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	ap := f.pending(t)[0].ApprovalID
	f.hub.refuseRequests("できません")
	f.send(t)
	for i := 0; i < 2; i++ {
		f.send(t)
		if n := f.unsettledRead(t); n != 3 {
			t.Fatalf("send %d: %d read, want 3 (push, create, request)", i, n)
		}
	}
	f.hub.refuseRequests("")
	for i := 0; i < 3; i++ {
		f.send(t)
	}
	if revoked, _ := f.signer.Revoked(ap); !revoked && f.unsettledRead(t) == 0 {
		t.Fatalf("settled without the approval revoked (%s)", f.states(t))
	}
}
