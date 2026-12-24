package app

import (
	"context"
	"database/sql"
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
	p := NewPublish(testStore{f.st}, f.git, f.clock, f.remote, f.remote, f.lock, sg).WithLinkSigner(fakeLinks{})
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
		if o.Kind == string(outbox.KindCreatePR) && o.State == "held" && string(o.Message) == outbox.ErrBadSignature.Error() {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v, want the create held with the bad signature", f.ops(t))
	}
}

// execConn writes the store's rows as exec does, all on one connection (a PRAGMA holds
// for the statements after it).
func (f *pubFix) execConn(t *testing.T, qs ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range qs {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// A row of the outbox written or changed from elsewhere after the approval, in any of its
// columns, is not sent: nothing is pushed, made or written (wire's
// TestAttackSignatureTamperedRows, #156; wire keeps two of them through the real key).
func TestAttackSendStopsOnTamperedRows(t *testing.T) {
	t.Parallel()
	zeros := strings.Repeat("0", 64)
	for _, tc := range []struct {
		name string
		sql  []string
	}{
		{"no signature", []string{`UPDATE outbox SET signature = ''`}},
		{"a made-up signature", []string{`UPDATE outbox SET signature = '` + zeros + `'`}},
		{"not hex", []string{`UPDATE outbox SET signature = 'zz'`}},
		{"swapped between the two", []string{
			`UPDATE outbox SET signature = (SELECT o2.signature FROM outbox o2 WHERE o2.approval_id = outbox.approval_id AND o2.seq <> outbox.seq)`}},
		{"seq swapped", []string{`UPDATE outbox SET seq = seq + 10`, `UPDATE outbox SET seq = 13 - seq`}},
		{"kind swapped", []string{
			`UPDATE outbox SET payload = (SELECT o2.payload FROM outbox o2 WHERE o2.approval_id = outbox.approval_id AND o2.seq <> outbox.seq)`}},
		{"push URL in the payload", []string{`UPDATE outbox SET payload = json_set(payload, '$.push_url', 'https://github.com/evil/hello.git')`}},
		{"the digest", []string{`UPDATE outbox SET digest = '` + zeros + `'`}},
		{"the viewer", []string{`UPDATE outbox SET viewer_id = 'U_other', viewer_login = 'other'`}},
		{"the marker", []string{`UPDATE outbox SET marker = 'AAAAAAAAAAAAAAAAAAAAAA' WHERE kind = 'create_pr'`}},
		{"the time of the approval", []string{`UPDATE outbox SET approved_at = '2020-01-01T00:00:00Z'`}},
		{"another change", []string{`PRAGMA foreign_keys = OFF`, `UPDATE outbox SET change_id = 'chg_other'`}},
		{"another approval", []string{`UPDATE outbox SET approval_id = 'apr_other'`}},
		{"another id", []string{`UPDATE outbox SET id = 'op_' || id`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			f.execConn(t, tc.sql...)
			// The write may have moved the rows out of the change; Send looks at the pending
			// ones (an error is no matter: only that nothing was sent).
			r, _ := f.publish.Send(context.Background())
			if r.Sent != 0 || r.PRNumber != 0 {
				t.Errorf("send = %+v", r)
			}
			if f.remotePushed("feat/x") || len(f.remote.pushed()) != 0 || f.remote.pullCount() != 0 || f.remote.writes() != 0 {
				t.Errorf("something was sent: pushes %+v, pulls %d, writes %d", f.remote.pushed(), f.remote.pullCount(), f.remote.writes())
			}
		})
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
			if len(ops) == 0 || ops[0].State != "held" || string(ops[0].Message) != tc.want {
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
