package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

var errRevokeDisk = errors.New("the list of the revoked cannot be written")

// A revocation that fails after the send is counted, and the next send revokes the
// approval done before anything else: a store written back afterwards sends nothing again
// (#231).
func TestSendRevokesAgainWhatFailedToRevoke(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	ap := f.pending(t)[0].ApprovalID
	f.signer.failRevokes(errRevokeDisk)
	r := f.send(t)
	if r.Sent != 2 || r.PRNumber == 0 || r.RevokeFailed != 1 {
		t.Fatalf("send = %+v", r)
	}
	if revoked, _ := f.signer.Revoked(ap); revoked {
		t.Fatal("revoked though Revoke failed")
	}

	// Still failing: counted again, nothing sent.
	writes := f.remote.writes()
	if again := f.send(t); again.Sent != 0 || again.RevokeFailed != 1 {
		t.Errorf("a send with Revoke still failing = %+v", again)
	}

	f.signer.failRevokes(nil)
	if healed := f.send(t); healed.Sent != 0 || healed.RevokeFailed != 0 {
		t.Errorf("the send that heals = %+v", healed)
	}
	if revoked, _ := f.signer.Revoked(ap); !revoked {
		t.Fatal("the approval done was not revoked again")
	}

	// The store written back: the operations done are pending again, and held, not sent.
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL`)
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("a send after the store was written back = %+v", r)
	}
	if f.remote.writes() != writes {
		t.Errorf("sent again: writes %d, were %d", f.remote.writes(), writes)
	}
}

// What is revoked already is not revoked again: a send of nothing writes no revocation.
func TestSendDoesNotRevokeAgainWhatIsRevoked(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	if r := f.send(t); r.Sent != 2 || r.RevokeFailed != 0 {
		t.Fatalf("send = %+v", r)
	}
	before := f.signer.revokes
	if r := f.send(t); r.Sent != 0 || r.RevokeFailed != 0 {
		t.Errorf("a second send = %+v", r)
	}
	if f.signer.revokes != before {
		t.Errorf("revoked again: %d calls, were %d", f.signer.revokes, before)
	}
}

// An approval to publish with a review request GitHub refused: the push and the create are
// revoked again, the approval, with its request not done, is not.
func TestSendRevokesAgainOnlyWhatIsDone(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	ap := f.pending(t)[0].ApprovalID
	f.hub.refuseRequests("できません")
	f.signer.failRevokes(errRevokeDisk)
	if res := f.send(t); res.PRNumber != 1 || res.RevokeFailed != 2 {
		t.Fatalf("send = %+v", res)
	}
	f.signer.failRevokes(nil)
	if res := f.send(t); res.RevokeFailed != 0 {
		t.Errorf("the send that heals = %+v", res)
	}
	for id, want := range map[string]bool{ap: false, outbox.RevokeID(ap, 1): true, outbox.RevokeID(ap, 2): true,
		outbox.RevokeID(ap, 3): false} {
		if got, _ := f.signer.Revoked(id); got != want {
			t.Errorf("%s revoked = %v, want %v (%s)", id, got, want, f.states(t))
		}
	}
}

// Reading the list of the revoked fails: every revocation owed is counted, and the send
// goes on.
func TestSendCountsRevocationsNotKnown(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.signer.failRevokes(errRevokeDisk)
	f.send(t)
	f.signer.failRevokes(nil)
	r := f.sendWith(t, revokedIDsErr{f.signer})
	if r.RevokeFailed != 1 {
		t.Errorf("send = %+v", r)
	}
}

// breakRow puts a done row that cannot be read (its seq is not a number) in the store,
// under an approval and a change of its own: what OpStatesOfDone reads fails.
func (f *pubFix) breakRow(t *testing.T) {
	t.Helper()
	f.git.setBranch("feat/broken", f.git.commit("main", "broken's base"))
	f.git.commit("feat/broken", "broken")
	c, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: "feat/broken", Title: "broken", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	f.execConn(t, `CREATE TEMP TABLE x AS SELECT * FROM outbox WHERE seq = 1 LIMIT 1`,
		`UPDATE x SET id = 'op_broken', approval_id = 'apv_broken', state = 'done', change_id = '`+string(c.ID)+`'`,
		`INSERT INTO outbox SELECT * FROM x`,
		`UPDATE outbox SET seq = 'broken' WHERE id = 'op_broken'`)
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		_, err := tx.OpStatesOfDone()
		return err
	}); err == nil {
		t.Fatal("the row broken is read")
	}
}

// A row that cannot be read does not stop the sends (#239): it is counted, and the approval
// that is good is sent.
func TestSendGoesOnPastABrokenRow(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.breakRow(t)
	r := f.send(t)
	if r.Sent != 2 || r.PRNumber == 0 || r.RevokeFailed != 1 {
		t.Errorf("send = %+v", r)
	}
}

// With a row that cannot be read, nothing more is sent than without it (#239): not an
// approval revoked and written back, not one whose signature is not the host's, not one
// when the list of the revoked cannot be read.
func TestSendPastABrokenRowIsStillVerified(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		spoil  func(t *testing.T, f *pubFix)
		signer func(f *pubFix) Signer
		want   string
	}{
		"revoked": {spoil: func(t *testing.T, f *pubFix) {
			if err := f.signer.Revoke(f.pending(t)[0].ApprovalID); err != nil {
				t.Fatal(err)
			}
		}, want: outbox.ErrRevoked.Error()},
		"signature": {spoil: func(t *testing.T, f *pubFix) {
			f.exec(t, `UPDATE outbox SET signature = 'bad' WHERE kind = 'push_branch' AND state = 'pending'`)
		}, want: outbox.ErrBadSignature.Error()},
		"list unread": {signer: func(f *pubFix) Signer { return revokedErr{f.signer} }, want: errRevokeDisk.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			f.breakRow(t)
			if tc.spoil != nil {
				tc.spoil(t, f)
			}
			var sg Signer = f.signer
			if tc.signer != nil {
				sg = tc.signer(f)
			}
			for i := range 2 {
				r := f.sendWith(t, sg)
				if r.Sent != 0 || r.RevokeFailed != 1 || (i == 0 && r.Stopped != tc.want) {
					t.Errorf("send %d = %+v, want stopped with %q", i, r, tc.want)
				}
			}
			if f.remote.writes() != 0 {
				t.Error("something was sent")
			}
		})
	}
}

// revokedErr is a Signer that cannot tell whether an approval was revoked.
type revokedErr struct{ *fakeSigner }

func (revokedErr) Revoked(string) (bool, error) { return false, errRevokeDisk }

// The end of ctx while the revocations are read is returned, not counted (#239).
func TestHealRevokesReturnsTheEndOfCtx(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var res readmodel.SendResult
	if err := f.publish.sender().healRevokes(ctx, &res); !errors.Is(err, context.Canceled) || res.RevokeFailed != 0 {
		t.Errorf("healRevokes = %v, %+v", err, res)
	}
}

// The send tells that the list of the revoked nears its limit, with nothing to send too
// (#239).
func TestSendTellsRevokesNearFull(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	if r := f.send(t); r.RevokesNearFull {
		t.Errorf("send = %+v", r)
	}
	f.signer.nearFull = true
	if r := f.send(t); !r.RevokesNearFull {
		t.Errorf("send = %+v", r)
	}
}

// Many approvals done and not revoked: one send revokes at most maxHealRevokes, the next
// the rest; and rows the host did not sign are never revoked, however many.
func TestSendHealsAFewAtATimeAndOnlySigned(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	push := f.pending(t)[0]
	const signed, unsigned = maxHealRevokes + 6, 20
	err := testStore{f.st}.Update(context.Background(), func(tx Tx) error {
		for i := range signed + unsigned {
			o := push
			o.ID, o.ApprovalID, o.State = fmt.Sprintf("op_heal%d", i), fmt.Sprintf("apv_heal%d", i), outbox.Done
			if i < signed {
				o.Signature, _ = f.signer.Sign(outbox.SignedMessage(o))
			}
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.signer.failRevokes(errRevokeDisk) // the approval sent now is not revoked by the send
	first := f.send(t)
	f.signer.failRevokes(nil)
	count := func() (s, u int) {
		ids, _ := f.signer.RevokedIDs()
		for i := range signed + unsigned {
			if ids[fmt.Sprintf("apv_heal%d", i)] {
				if i < signed {
					s++
				} else {
					u++
				}
			}
		}
		return s, u
	}
	if s, u := count(); s != 0 || u != 0 || first.Sent != 2 {
		t.Fatalf("with Revoke failing: %d, %d revoked; send = %+v", s, u, first)
	}
	f.send(t)
	s, u := count()
	if real, _ := f.signer.Revoked(push.ApprovalID); real {
		s++ // the approval sent is among those owed too
	}
	if s != maxHealRevokes || u != 0 {
		t.Errorf("one send revoked %d signed, %d not signed", s, u)
	}
	f.send(t)
	if s, u := count(); s != signed || u != 0 {
		t.Errorf("two sends revoked %d signed, %d not signed", s, u)
	}
	if revoked, _ := f.signer.Revoked(push.ApprovalID); !revoked {
		t.Error("the approval sent was not revoked again")
	}
}

// revokedIDsErr is a Signer whose list of the revoked cannot be read at once.
type revokedIDsErr struct{ *fakeSigner }

func (revokedIDsErr) RevokedIDs() (map[string]bool, error) { return nil, errRevokeDisk }

// owedRevokes: an approval all done, itself; one to publish with a request, the push and the
// create once the create is done; one to respond with a resolve left, the request done; one
// with an operation not done, nothing else.
func TestOwedRevokes(t *testing.T) {
	t.Parallel()
	op := func(ap string, ak outbox.ApprovalKind, seq int, k outbox.Kind, s outbox.State) outbox.Op {
		return outbox.Op{ApprovalID: ap, ApprovalKind: ak, Seq: seq, Kind: k, State: s}
	}
	P, R, M := outbox.ApprovalPublish, outbox.ApprovalRespond, outbox.ApprovalMerge
	d := outbox.Done
	ops := []outbox.Op{
		op("apv_all", P, 1, outbox.KindPush, d), op("apv_all", P, 2, outbox.KindCreatePR, d),
		op("apv_legacy", "", 1, outbox.KindPush, d), op("apv_legacy", "", 2, outbox.KindCreatePR, d),
		op("apv_merge", M, 1, outbox.KindMerge, d),
		op("apv_mergedel", M, 1, outbox.KindMerge, d), op("apv_mergedel", M, 2, outbox.KindDeleteBranch, d),
		op("apv_mergefail", M, 1, outbox.KindMerge, d), op("apv_mergefail", M, 2, outbox.KindDeleteBranch, outbox.Failed),
		op("apv_ask", P, 1, outbox.KindPush, d), op("apv_ask", P, 2, outbox.KindCreatePR, d),
		op("apv_ask", P, 3, outbox.KindRequest, outbox.Failed),
		op("apv_pushed", P, 1, outbox.KindPush, d), op("apv_pushed", P, 2, outbox.KindCreatePR, outbox.Pending),
		op("apv_pushedask", P, 1, outbox.KindPush, d), op("apv_pushedask", P, 2, outbox.KindCreatePR, outbox.Held),
		op("apv_pushedask", P, 3, outbox.KindRequest, outbox.Pending),
		op("apv_resp", R, 1, outbox.KindReply, d), op("apv_resp", R, 2, outbox.KindResolve, outbox.Sending),
		op("apv_gone", R, 1, outbox.KindReply, d), op("apv_gone", R, 2, outbox.KindResolve, outbox.Discarded),
	}
	ops = append(ops, op("apv_reqdone", R, 1, outbox.KindReply, d), op("apv_reqdone", R, 2, outbox.KindResolve, outbox.Failed),
		op("apv_reqdone", R, 3, outbox.KindRequest, d))
	want := []string{"apv_all", "apv_legacy", "apv_merge", "apv_mergedel", "apv_mergefail#1", "apv_ask#1", "apv_ask#2", "apv_reqdone#3"}
	if got := owedRevokes(ops); !reflect.DeepEqual(got, want) {
		t.Errorf("owedRevokes = %v, want %v", got, want)
	}
	if got := owedRevokes(nil); got != nil {
		t.Errorf("none = %v", got)
	}
}

// settledApprovals: an approval every operation of which is finished and whose
// revocations are all in the list is settled; one still to send, or owing a revocation
// not in the list, is not (#237).
func TestSettledApprovals(t *testing.T) {
	t.Parallel()
	op := func(ap string, seq int, k outbox.Kind, s outbox.State) outbox.Op {
		return outbox.Op{ApprovalID: ap, ApprovalKind: outbox.ApprovalPublish, Seq: seq, Kind: k, State: s}
	}
	d := outbox.Done
	ops := []outbox.Op{
		op("apv_all", 1, outbox.KindPush, d), op("apv_all", 2, outbox.KindCreatePR, d),
		op("apv_unrevoked", 1, outbox.KindPush, d), op("apv_unrevoked", 2, outbox.KindCreatePR, d),
		op("apv_ask", 1, outbox.KindPush, d), op("apv_ask", 2, outbox.KindCreatePR, d),
		op("apv_ask", 3, outbox.KindRequest, outbox.Failed),
		op("apv_gone", 1, outbox.KindPush, d), op("apv_gone", 2, outbox.KindCreatePR, outbox.Discarded),
		op("apv_pending", 1, outbox.KindPush, d), op("apv_pending", 2, outbox.KindCreatePR, outbox.Pending),
	}
	have := map[string]bool{"apv_all": true, "apv_ask#1": true, "apv_ask#2": true}
	want := []string{"apv_all", "apv_gone"}
	if got := settledApprovals(ops, have); !reflect.DeepEqual(got, want) {
		t.Errorf("settledApprovals = %v, want %v", got, want)
	}
	if got := settledApprovals(ops, nil); !reflect.DeepEqual(got, []string{"apv_gone"}) {
		t.Errorf("with no list = %v", got)
	}
}

// An approval done and revoked is read by the sends after it no longer (#237): what a
// send reads does not grow with the approvals done.
func TestSendSettlesWhatIsRevoked(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	if r := f.send(t); r.Sent != 2 || r.RevokeFailed != 0 {
		t.Fatalf("send = %+v", r)
	}
	read := func() int {
		t.Helper()
		var n int
		if err := f.st.View(context.Background(), func(tx *store.Tx) error {
			ops, err := tx.OpStatesOfDone()
			n = len(ops)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := read(); n != 2 {
		t.Fatalf("before the next send, %d operations read", n)
	}
	if r := f.send(t); r.Sent != 0 || r.RevokeFailed != 0 {
		t.Errorf("the next send = %+v", r)
	}
	if n := read(); n != 0 {
		t.Errorf("after it, %d operations read", n)
	}
}
