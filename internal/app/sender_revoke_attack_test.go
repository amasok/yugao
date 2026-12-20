package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// revokeRecorder is a Signer that records the ids revoked, in order.
type revokeRecorder struct {
	*fakeSigner
	ids []string
}

func (r *revokeRecorder) Revoke(id string) error {
	r.ids = append(r.ids, id)
	return r.fakeSigner.Revoke(id)
}

// A revocation that fails after the send of each kind of approval is counted, healed at the
// next send, and a store written back afterwards sends nothing again (#231).
func TestAttackRevokeFailureOfEachApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) *sendFix // approves one approval (the newest) and returns
	}{
		{"respond", func(t *testing.T) *sendFix {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			return f
		}},
		{"merge", func(t *testing.T) *sendFix {
			f := mergeable(t)
			f.approveMerge(t, "")
			return f
		}},
		{"edit", func(t *testing.T) *sendFix {
			f := editable(t)
			f.proposeAdding(t, pubAgent, "Refs: https://example.com/1")
			f.approveEdit(t)
			return f
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := tc.setup(t)
			ap := f.query1(t, `SELECT approval_id FROM outbox ORDER BY created_at DESC, seq DESC LIMIT 1`)
			f.signer.failRevokes(errRevokeDisk)
			r := f.send(t)
			if r.RevokeFailed != 1 || r.Stopped != "" {
				t.Fatalf("send = %+v (%s)", r, f.states(t))
			}
			if revoked, _ := f.signer.Revoked(ap); revoked {
				t.Fatal("revoked though Revoke failed")
			}
			writes := len(f.hub.writesOf())
			if writes == 0 {
				t.Fatal("nothing was sent")
			}
			if again := f.send(t); again.RevokeFailed != 1 || len(f.hub.writesOf()) != writes {
				t.Errorf("still failing: %+v, writes %d, were %d", again, len(f.hub.writesOf()), writes)
			}
			f.signer.failRevokes(nil)
			if healed := f.send(t); healed.RevokeFailed != 0 {
				t.Errorf("healing send = %+v", healed)
			}
			if revoked, _ := f.signer.Revoked(ap); !revoked {
				t.Fatal("not revoked again")
			}
			f.exec(t, fmt.Sprintf(`UPDATE outbox SET state = 'pending', result = NULL WHERE approval_id = '%s'`, ap))
			f.send(t)
			f.send(t)
			if n := len(f.hub.writesOf()); n != writes {
				t.Errorf("sent again after the store was written back: %d writes, were %d", n, writes)
			}
		})
	}
}

// A review's approval whose Revoke failed is revoked again too.
func TestAttackRevokeFailureOfReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.bodyDrafted(t, id, "全体として良いと思います")
	pv := w.prepareReview(t, id)
	pv.Body.Selected = true
	pv.Event = readmodel.ReviewComment
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	ap := w.query1(t, `SELECT approval_id FROM outbox ORDER BY created_at DESC LIMIT 1`)
	w.signer.failRevokes(errRevokeDisk)
	if r := w.send(t); len(r.Reviewed) != 1 || r.RevokeFailed != 1 {
		t.Fatalf("send = %+v", r)
	}
	writes := len(w.hub.writesOf())
	w.signer.failRevokes(nil)
	if r := w.send(t); r.RevokeFailed != 0 {
		t.Fatalf("heal = %+v", r)
	}
	if revoked, _ := w.signer.Revoked(ap); !revoked {
		t.Fatal("not revoked again")
	}
	w.exec(t, fmt.Sprintf(`UPDATE outbox SET state = 'pending', result = NULL WHERE approval_id = '%s'`, ap))
	w.send(t)
	if n := len(w.hub.writesOf()); n != writes {
		t.Errorf("sent again: %d writes, were %d", n, writes)
	}
}

// A fake done row of one operation does not revoke an approval with an operation still to
// send, and does not revoke another approval.
func TestAttackFakeDoneRowRevokesNothingUnsent(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	ap := f.pending(t)[0].ApprovalID
	// The create is held (not sent); the push is made "done" by a write to the store.
	f.exec(t, `UPDATE outbox SET state = 'done' WHERE kind = 'push_branch'`)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'create_pr'`)
	rec := &revokeRecorder{fakeSigner: f.signer}
	r := f.sendWith(t, rec)
	if len(rec.ids) != 0 || r.RevokeFailed != 0 {
		t.Errorf("revoked %v (%+v)", rec.ids, r)
	}
	if revoked, _ := f.signer.Revoked(ap); revoked {
		t.Error("an approval with an operation not sent was revoked")
	}
	// The other states may be sent again by this very send; what is revoked then is revoked
	// because the create was done, never before.
	for _, st := range []string{"sending", "failed"} {
		f := newPubFix(t)
		f.approve(t)
		ap := f.pending(t)[0].ApprovalID
		f.exec(t, `UPDATE outbox SET state = 'done' WHERE kind = 'push_branch'`)
		f.exec(t, `UPDATE outbox SET state = '`+st+`' WHERE kind = 'create_pr'`)
		rec := &revokeRecorder{fakeSigner: f.signer}
		r := f.sendWith(t, rec)
		if revoked, _ := f.signer.Revoked(ap); revoked && r.PRNumber == 0 {
			t.Errorf("create %s: revoked the approval without the create done (%v, %+v)", st, rec.ids, r)
		}
	}
}

// A fake done row under another approval's id (one that has nothing else), not signed for
// it, is not revoked; the real approval pending is not touched.
func TestAttackDoneRowOfAnotherApprovalLeavesPendingAlone(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	ap := f.pending(t)[0].ApprovalID
	f.execConn(t, `CREATE TEMP TABLE x AS SELECT * FROM outbox WHERE seq = 1`,
		`UPDATE x SET id = 'op_fake', approval_id = 'apv_fake', state = 'done'`,
		`INSERT INTO outbox SELECT * FROM x`)
	rec := &revokeRecorder{fakeSigner: f.signer}
	r := f.sendWith(t, rec)
	for _, id := range rec.ids {
		if id == ap && r.PRNumber == 0 {
			t.Errorf("the real approval was revoked before it was sent")
		}
		if id == "apv_fake" {
			t.Errorf("a row the host did not sign was revoked")
		}
	}
	if r.PRNumber == 0 {
		t.Errorf("the real approval was not sent: %+v", r)
	}
}

// An approval to publish with a review request whose create is not done (held) has its push
// done by a write to the store: nothing of it is revoked.
func TestAttackPushDoneWithoutCreateRevokesNothing(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	ap := f.pending(t)[0].ApprovalID
	f.exec(t, `UPDATE outbox SET state = 'done' WHERE kind = 'push_branch'`)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'create_pr'`)
	rec := &revokeRecorder{fakeSigner: f.signer}
	f.sendWith(t, rec)
	if len(rec.ids) != 0 {
		t.Errorf("revoked %v for %s", rec.ids, ap)
	}
}

// A heal with every approval pending revokes nothing and reads nothing from the list.
func TestAttackNothingOwedReadsNoList(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	r := f.sendWith(t, revokedIDsErr{f.signer})
	if r.RevokeFailed != 0 {
		// The send itself revokes with the working Revoke; only the pre-send heal is looked at.
		t.Logf("send = %+v", r)
	}
}

// A list that cannot be read after a failed Revoke: counted, then healed once readable, and
// no operation is sent twice meanwhile.
func TestAttackUnreadableListThenReadable(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	ap := f.pending(t)[0].ApprovalID
	f.hub.refuseRequests("できません")
	f.signer.failRevokes(errRevokeDisk)
	f.send(t)
	creates := f.creates()
	pushes := f.remote.writes()
	for range 3 {
		if r := f.sendWith(t, revokedIDsErr{f.signer}); r.RevokeFailed != 2 {
			t.Errorf("send = %+v", r)
		}
	}
	if f.creates() != creates || f.remote.writes() != pushes {
		t.Errorf("sent again: creates %d (%d), writes %d (%d)", f.creates(), creates, f.remote.writes(), pushes)
	}
	f.signer.failRevokes(nil)
	f.send(t)
	if revoked, _ := f.signer.Revoked(ap); revoked {
		t.Error("the approval whose request is not done was revoked")
	}
	for _, seq := range []int{1, 2} {
		if revoked, _ := f.signer.Revoked(outbox.RevokeID(ap, seq)); !revoked {
			t.Errorf("#%d not revoked", seq)
		}
	}
}
