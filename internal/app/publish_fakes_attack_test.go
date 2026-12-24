package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// What Send's own rules hold when the ports' fakes answer as the adapters can: the
// signature, the revocations and the looks that are not whole. wire's tests hold the same
// through the real keys (signature_attack_test.go); these keep the use case's rules on its
// own side, where a change of Publish is tested first.

// denySigner verifies no signature: a row the TUI did not approve on this host.
type denySigner struct{ *fakeSigner }

func (denySigner) Verify([]byte, string) (bool, error) { return false, nil }

// pending are the operations waiting to be sent, as the store has them.
func (f *pubFix) pending(t *testing.T) []outbox.Op {
	t.Helper()
	var ops []outbox.Op
	err := testStore{f.st}.View(context.Background(), func(tx ReadTx) error {
		var err error
		ops, err = tx.OpsInState(outbox.Pending)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

// Nothing is sent, and nothing is looked for, for an approval whose signature does not
// check out.
func TestAttackPublishSendNeedsTheSignature(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	st := testStore{f.st}
	p := NewPublish(st, f.git, f.clock, f.remote, f.remote, f.lock, denySigner{f.signer}).WithLinkSigner(fakeLinks{})
	r, err := p.Send(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Sent != 0 || r.PRNumber != 0 {
		t.Errorf("send = %+v", r)
	}
	if f.remote.writes() != 0 || f.remote.called("Find") != 0 || f.remotePushed("feat/x") {
		t.Errorf("something was sent or looked for: writes %d, finds %d", f.remote.writes(), f.remote.called("Find"))
	}
	for _, o := range f.ops(t) {
		if o.State == "done" {
			t.Errorf("op = %+v", o)
		}
	}
}

// An approval (or one of its operations) the user revoked is not sent, though its
// signature is good.
func TestAttackPublishSendNeedsTheApprovalNotRevoked(t *testing.T) {
	t.Parallel()
	for name, id := range map[string]func(o outbox.Op) string{
		"approval":  func(o outbox.Op) string { return o.ApprovalID },
		"operation": func(o outbox.Op) string { return outbox.RevokeID(o.ApprovalID, o.Seq) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			for _, o := range f.pending(t) {
				if err := f.signer.Revoke(id(o)); err != nil {
					t.Fatal(err)
				}
			}
			r := f.send(t)
			if r.Sent != 0 || r.PRNumber != 0 {
				t.Errorf("send = %+v", r)
			}
			if f.remote.writes() != 0 || f.remotePushed("feat/x") {
				t.Errorf("something was sent: writes %d", f.remote.writes())
			}
			for _, o := range f.ops(t) {
				if o.State == "done" {
					t.Errorf("op = %+v", o)
				}
			}
		})
	}
}

// A look that did not read every pull request of the branch, and one that found the
// repository is not the one approved, make nothing: the create is not sent again.
func TestAttackPublishLookNotWholeSendsNoSecondCreate(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		look  outbox.Lookup
		state string
		stop  string
	}{
		"incomplete": {outbox.Lookup{Complete: false}, "failed", ""},
		"moved":      {outbox.Lookup{Moved: true}, "held", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			f.createNotMade()
			f.send(t)
			f.remote.setFind(func(outbox.Op, []string, time.Time) (outbox.Lookup, bool) { return tc.look, true })
			for i := 0; i < outbox.MaxAttempts+1; i++ {
				if r := f.send(t); r.PRNumber != 0 {
					t.Fatalf("send = %+v", r)
				}
			}
			ops := f.ops(t)
			if len(ops) != 2 || ops[1].State != tc.state {
				t.Errorf("ops = %+v, want the create %s", ops, tc.state)
			}
			if n := f.remote.called("Create"); n != 1 {
				t.Errorf("creates = %d", n)
			}
			if f.remote.pullCount() != 0 || f.changeState(t).State != review.StateOpen {
				t.Error("a pull request was made")
			}
		})
	}
}

// What the adapter says is cut to what a person reads in one line, whatever it let
// through (the use case clips it again).
func TestAttackPublishRefusalMessageIsClipped(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.makeOnce(func(outbox.Op) outbox.Report {
		return outbox.Report{Outcome: outbox.Refused, Message: strings.Repeat("あ", 5000)}
	})
	r := f.send(t)
	if n := len([]rune(r.Stopped)); n == 0 || n > 2*outbox.MaxMessage {
		t.Errorf("stopped has %d characters", n)
	}
	for _, o := range f.ops(t) {
		if n := len([]rune(o.Message)); n > outbox.MaxMessage {
			t.Errorf("op message has %d characters", n)
		}
	}
}
