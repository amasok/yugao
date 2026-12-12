package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The approval core's checks as sendOne uses them (Issue #141): the rows the Remote is
// handed are the verified ones, and why an operation is held is what verify said.

// errSigner is a Signer whose key cannot be read: Verify (or Revoked) fails with err.
type errSigner struct {
	*fakeSigner
	verifyErr, revokedErr error
}

func (s errSigner) Verify(msg []byte, sig string) (bool, error) {
	if s.verifyErr != nil {
		return false, s.verifyErr
	}
	return s.fakeSigner.Verify(msg, sig)
}

func (s errSigner) Revoked(id string) (bool, error) {
	if s.revokedErr != nil {
		return false, s.revokedErr
	}
	return s.fakeSigner.Revoked(id)
}

func (f *pubFix) sendWith(t *testing.T, sg Signer) readmodel.SendResult {
	t.Helper()
	p := NewPublish(testStore{f.st}, f.git, f.clock, f.remote, f.lock, sg).WithLinkSigner(fakeLinks{})
	r, err := p.Send(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A create whose push was written from elsewhere (its signature is not ours) is neither
// sent nor looked for, though the create's own signature is good: every row of the
// approval is checked, not only the one sent.
func TestAttackSendStopsOnAnotherRowsBadSignature(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.exec(t, `UPDATE outbox SET state = 'done', signature = 'forged' WHERE kind = 'push_branch'`)
	r := f.send(t)
	if r.PRNumber != 0 || f.remote.called("Create") != 0 || f.remote.called("Find") != 0 || f.remote.writes() != 0 {
		t.Errorf("send = %+v, creates %d, finds %d", r, f.remote.called("Create"), f.remote.called("Find"))
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindCreatePR) && o.State == "held" && o.Message == outbox.ErrBadSignature.Error() {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v, want the create held with the bad signature", f.ops(t))
	}
}

// Why an operation is held is the cause: the bad signature, the revocation, and the key's
// own error as it came (through termsafe).
func TestAttackSendHoldsWithTheCause(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prep func(t *testing.T, f *pubFix) Signer
		want string
	}{
		"bad signature": {func(t *testing.T, f *pubFix) Signer { return denySigner{f.signer} }, outbox.ErrBadSignature.Error()},
		"revoked": {func(t *testing.T, f *pubFix) Signer {
			for _, o := range f.pending(t) {
				_ = f.signer.Revoke(o.ApprovalID)
			}
			return f.signer
		}, outbox.ErrRevoked.Error()},
		"key unreadable":         {func(t *testing.T, f *pubFix) Signer { return errSigner{f.signer, errors.New("key \x1b[31mgone"), nil} }, "key [31mgone"},
		"revocations unreadable": {func(t *testing.T, f *pubFix) Signer { return errSigner{f.signer, nil, errors.New("list \x1b[31mgone")} }, "list [31mgone"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			sg := tc.prep(t, f)
			f.sendWith(t, sg)
			if f.remote.writes() != 0 || f.remote.called("Find") != 0 {
				t.Errorf("something was sent or looked for: writes %d", f.remote.writes())
			}
			ops := f.ops(t)
			if len(ops) == 0 || ops[0].State != "held" || ops[0].Message != tc.want {
				t.Errorf("ops = %+v, want the push held with %q", ops, tc.want)
			}
		})
	}
}

// An operation that is no longer among its approval's rows is neither sent nor recorded:
// sendOne says why (the bad signature) and writes nothing.
func TestAttackSendOneRowNotInApproval(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	ghost := f.pending(t)[0]
	ghost.ID = "op_ghost"
	before := f.states(t)
	done, msg, err := f.publish.sender().sendOne(context.Background(), ghost, &readmodel.SendResult{})
	if err != nil || done || msg != outbox.ErrBadSignature.Error() {
		t.Errorf("sendOne = %v, %q, %v", done, msg, err)
	}
	if f.remote.writes() != 0 || f.remote.called("Find") != 0 || f.states(t) != before {
		t.Errorf("something was sent or recorded: writes %d, states %s -> %s", f.remote.writes(), before, f.states(t))
	}
}

// The row sent is the signed row in the store, not the copy sendOne was handed: a push
// changed in the copy (read in another transaction) is not what reaches the Remote.
func TestAttackSendOneSendsTheStoredRow(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	o := f.pending(t)[0]
	signed := *o.Push
	evil := signed
	evil.Branch, evil.PushURL = "evil", "https://evil.example/x.git"
	o.Push = &evil
	if _, _, err := f.publish.sender().sendOne(context.Background(), o, &readmodel.SendResult{}); err != nil {
		t.Fatal(err)
	}
	if f.remotePushed("evil") {
		t.Error("the copy's payload was pushed")
	}
	if !f.remotePushed("feat/x") {
		t.Errorf("the signed push did not go: writes %d", f.remote.writes())
	}
}

// A review body that was revoked on its own is not put on the pending review: the pending
// review is made without it (and the body is held by its own look), and the send does not
// fail. Not revoked, the body goes with the review.
func TestAttackPendingReviewBodyNeedsItsOwnCheck(t *testing.T) {
	t.Parallel()
	for name, revoke := range map[string]bool{"revoked": true, "not revoked": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f, _, _ := fixed(t)
			conv := f.convThread(t)
			if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へのお返事"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
				t.Fatal(err)
			}
			f.approvePending(t, false)
			found := false
			for _, o := range f.pending(t) {
				if o.Kind == outbox.KindReviewBody {
					found = true
					if revoke {
						if err := f.signer.Revoke(outbox.RevokeID(o.ApprovalID, o.Seq)); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if !found {
				t.Fatal("no review body in the approval")
			}
			if _, err := f.publish.Send(ctx); err != nil {
				t.Fatalf("send: %v", err)
			}
			p := f.hub.pendingOf(1)
			if p == nil {
				t.Fatalf("no pending review was made (writes %v)", f.hub.opsOf())
			}
			if got := strings.Contains(p.body, "全体へのお返事"); got == revoke {
				t.Errorf("pending body = %q (revoked %v)", p.body, revoke)
			}
		})
	}
}
