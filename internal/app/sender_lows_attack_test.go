package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

var errHooked = errors.New("the store fails here")

// hookStore is the test's store with one step made to fail: the n-th View, or the marking
// of the revocations settled.
type hookStore struct {
	testStore
	views  int
	view   func(n int) error
	settle func() error
}

func (s *hookStore) View(ctx context.Context, fn func(ReadTx) error) error {
	s.views++
	if s.view != nil {
		if err := s.view(s.views); err != nil {
			return err
		}
	}
	return s.testStore.View(ctx, fn)
}

func (s *hookStore) Update(ctx context.Context, fn func(Tx) error) error {
	return s.testStore.Update(ctx, func(tx Tx) error { return fn(hookTx{tx, s.settle}) })
}

type hookTx struct {
	Tx
	settle func() error
}

func (t hookTx) SettleRevokes(ids ...string) error {
	if t.settle != nil {
		return t.settle()
	}
	return t.Tx.SettleRevokes(ids...)
}

func (f *pubFix) senderOn(s Store) *sender {
	return NewPublish(s, f.git, f.clock, f.remote, f.remote, f.lock, f.signer).WithLinkSigner(fakeLinks{}).sender()
}

// seedDone writes approvals whose one operation is done, signed as the host signs.
func (f *pubFix) seedDone(t *testing.T, like outbox.Op, approvals ...string) {
	t.Helper()
	err := testStore{f.st}.Update(context.Background(), func(tx Tx) error {
		for _, ap := range approvals {
			o := like
			o.ID, o.ApprovalID, o.State = "op_"+ap, ap, outbox.Done
			o.Signature, _ = f.signer.Sign(outbox.SignedMessage(o))
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// With a row that cannot be read, an approval sent (and revoked) and written back is held,
// not sent again (#239).
func TestAttackBrokenRowSentApprovalWrittenBack(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	if r := f.send(t); r.Sent != 2 {
		t.Fatalf("send = %+v", r)
	}
	writes, pulls := f.remote.writes(), f.remote.pullCount()
	f.breakRow(t)
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL WHERE id <> 'op_broken'`)
	for range 2 {
		if r := f.send(t); r.Sent != 0 || r.RevokeFailed != 1 {
			t.Errorf("send = %+v", r)
		}
	}
	if f.remote.writes() != writes || f.remote.pullCount() != pulls {
		t.Errorf("sent again: writes %d (were %d), pulls %d (were %d)", f.remote.writes(), writes, f.remote.pullCount(), pulls)
	}
}

// An approval discarded and written back is not sent with a broken row in the store (#239).
func TestAttackBrokenRowDiscardedApprovalWrittenBack(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.remote.setViewer("U_other", "other")
	f.send(t)
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.remote.setViewer("U_me", "me")
	f.breakRow(t)
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL WHERE id <> 'op_broken'`)
	if r := f.send(t); r.Sent != 0 || r.Stopped != outbox.ErrRevoked.Error() {
		t.Errorf("send = %+v", r)
	}
	if f.remote.writes() != 0 {
		t.Error("a discarded approval was sent")
	}
}

// The push and the create done, the review request not: written back, the push and the
// create are not sent again, with a broken row in the store (#239).
func TestAttackBrokenRowPartlyDoneApprovalWrittenBack(t *testing.T) {
	t.Parallel()
	for name, back := range map[string]string{
		"all":    `UPDATE outbox SET state = 'pending', result = NULL WHERE id <> 'op_broken'`,
		"push":   `UPDATE outbox SET state = 'pending', result = NULL WHERE kind = 'push_branch' AND id <> 'op_broken'`,
		"create": `UPDATE outbox SET state = 'pending', result = NULL WHERE kind = 'create_pr' AND id <> 'op_broken'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.approveAsking(t, "octocat")
			f.hub.refuseRequests("できません")
			if r := f.send(t); r.PRNumber != 1 {
				t.Fatalf("send = %+v", r)
			}
			writes, pulls := f.remote.writes(), f.remote.pullCount()
			f.hub.refuseRequests("")
			f.breakRow(t)
			f.exec(t, back)
			if r := f.send(t); r.Sent != 0 || r.Stopped != outbox.ErrRevoked.Error() {
				t.Errorf("send = %+v", r)
			}
			if f.remote.writes() != writes || f.remote.pullCount() != pulls {
				t.Errorf("sent again: writes %d (were %d), pulls %d (were %d)", f.remote.writes(), writes, f.remote.pullCount(), pulls)
			}
		})
	}
}

// The mark of what is settled cannot be written: no revocation failed, what is owed is
// still revoked and what is approved still sent (#239).
func TestAttackSettleFailsSendGoesOn(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	push := f.pending(t)[0]
	f.seedDone(t, push, "apv_settled", "apv_owed")
	if err := f.signer.Revoke("apv_settled"); err != nil {
		t.Fatal(err)
	}
	tried := 0
	hs := &hookStore{testStore: testStore{f.st}, settle: func() error { tried++; return errHooked }}
	r, err := f.senderOn(hs).drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tried != 1 || r.Sent != 2 || r.RevokeFailed != 0 {
		t.Errorf("send = %+v, marks tried %d", r, tried)
	}
	if ok, _ := f.signer.Revoked("apv_owed"); !ok {
		t.Error("what is owed was not revoked")
	}
}

// ctx ends while the settled are marked: it is returned, and no more is done (#239).
func TestAttackSettleEndOfCtx(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.seedDone(t, f.pending(t)[0], "apv_settled")
	if err := f.signer.Revoke("apv_settled"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hs := &hookStore{testStore: testStore{f.st}, settle: func() error { cancel(); return context.Canceled }}
	var res readmodel.SendResult
	if err := f.senderOn(hs).healRevokes(ctx, &res); !errors.Is(err, context.Canceled) {
		t.Errorf("healRevokes = %v", err)
	}
	if res.RevokeFailed != 0 || f.signer.revokes != 1 {
		t.Errorf("res = %+v, revokes %d", res, f.signer.revokes)
	}
}

// The second read (the rows of those owed) fails: each owed is counted and none is revoked
// unchecked; a ctx that ended there is returned, and nothing counted (#239).
func TestAttackSecondReadOfRevokesFails(t *testing.T) {
	t.Parallel()
	for _, ended := range []bool{false, true} {
		f := newPubFix(t)
		f.approve(t)
		f.seedDone(t, f.pending(t)[0], "apv_owed1", "apv_owed2")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		hs := &hookStore{testStore: testStore{f.st}, view: func(n int) error {
			if n != 2 {
				return nil
			}
			if ended {
				cancel()
				return context.Canceled
			}
			return errHooked
		}}
		var res readmodel.SendResult
		err := f.senderOn(hs).healRevokes(ctx, &res)
		if ended && !errors.Is(err, context.Canceled) || !ended && err != nil {
			t.Errorf("ended %v: healRevokes = %v", ended, err)
		}
		want := 2
		if ended {
			want = 0
		}
		if res.RevokeFailed != want || f.signer.revokes != 0 {
			t.Errorf("ended %v: res = %+v, revokes %d", ended, res, f.signer.revokes)
		}
	}
}

// gh's account cannot be asked: nothing is asked of GitHub about the base and nothing is
// written; the push waits, and goes once GitHub answers (#239).
func TestAttackViewerFailsBeforeTheBase(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.BaseOID = localBaseAhead(f)
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	f.remote.mu.Lock()
	f.remote.viewerErr = errors.New("429 too many \x1b[31mrequests")
	asked := f.remote.calls["CommitExists"]
	f.remote.mu.Unlock()
	r := f.send(t)
	if r.Sent != 0 || r.Stopped != "429 too many [31mrequests" {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "pending,pending" {
		t.Errorf("ops = %s", got)
	}
	if f.remote.calls["CommitExists"] != asked || f.remote.writes() != 0 {
		t.Error("GitHub was asked for the base or written to")
	}
}
