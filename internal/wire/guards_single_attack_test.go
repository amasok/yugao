package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// Issue #162: guards that sit behind another guard, so that taking one away leaves the
// tests passing. Each test here uses a value that every guard behind the one under test
// lets through (a commit the repository really has, a signature the real key really made),
// so that this guard alone refuses it.

// A GitHub head that exists in the repository but is not behind the local branch (it is
// on another branch): not "nothing to take in" (only a head the local branch has is), so
// the screen opens. Guards IsAncestor's answer in PrepareFastForward.
func TestAttackFastForwardHeadKnownButNotAncestor(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	main := w.repo.OID("main")
	tree := strings.TrimSpace(w.repo.Git("rev-parse", main+"^{tree}"))
	side := strings.TrimSpace(w.repo.Git("commit-tree", tree, "-p", main, "-m", "side"))
	if side == w.local || side == main {
		t.Fatalf("side = %s", side)
	}
	w.answerRaw(t, func(pr map[string]any) { pr["headRefOid"] = side })
	pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil {
		t.Fatalf("a head the repository has, off the local branch, was refused: %v", err)
	}
	if pv.RemoteOID != side {
		t.Errorf("RemoteOID = %s, want %s", pv.RemoteOID, side)
	}
}

// The request has a change id of its own that is not the screen's: not run, though the
// screen's change is real and published.
func TestAttackFastForwardRequestOfAnotherChange(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil {
		t.Fatal(err)
	}
	bad := pv
	bad.Request.ChangeID = "ch_other"
	res, err := w.s.FastForward.RunFastForward(ctx, user, bad)
	if err == nil {
		t.Errorf("a request of another change ran: %+v", res)
	}
	if res.Done || w.repo.OID("feat/x") != w.local {
		t.Error("the branch moved")
	}
	if _, e := os.Stat(filepath.Join(w.repo.Dir, "b.go")); e == nil {
		t.Error("the work tree moved")
	}
}

// After the screen the change is no longer a published one (closed, or back to open): the
// run reads it again and refuses. The change is written as a sandboxed agent could; a
// real Close is refused while the PR is open.
func TestAttackFastForwardChangeNotPublishedAnymore(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"closed", "open"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			w := newFFWire(t)
			pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.rawDB(t).ExecContext(ctx, `UPDATE changes SET state = ? WHERE id = ?`, state, w.change); err != nil {
				t.Fatal(err)
			}
			res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
			if err == nil {
				t.Errorf("ran for a change that is %s: %+v", state, res)
			}
			if res.Done || w.repo.OID("feat/x") != w.local {
				t.Error("the branch moved")
			}
		})
	}
}

// resign signs every row of the change again with the real key, as it is now in the
// store: what someone with the key (not the sandbox) could do. After it only the checks
// but the signature's can stop a row.
func (f *pubFixture) resign(t *testing.T) {
	t.Helper()
	var ops []outbox.Op
	if err := f.s.store.View(ctx, func(tx *store.Tx) error {
		var err error
		ops, err = tx.OpsOfChange(review.ChangeID(f.change))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(ops) == 0 {
		t.Fatal("no rows")
	}
	db := f.rawDB(t)
	for _, o := range ops {
		sig, err := f.s.approvalKey.Sign(outbox.SignedMessage(o))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE outbox SET signature = ? WHERE id = ?`, sig, o.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A row whose digest is not the one of what is there, with a signature that is right for
// it (re-signed): the digest check alone holds it, and nothing is sent.
func TestAttackSendDigestAloneStops(t *testing.T) {
	t.Parallel()
	f := approved(t)
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET digest = ?`, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	f.resign(t)
	r, _ := f.s.Publish.Send(ctx)
	f.noSend(t)
	if r.Sent != 0 {
		t.Errorf("send = %+v", r)
	}
	var state, msg string
	if err := f.rawDB(t).QueryRowContext(ctx, `SELECT state, coalesce(json_extract(result, '$.message'), '') FROM outbox WHERE kind = 'push_branch'`).Scan(&state, &msg); err != nil {
		t.Fatal(err)
	}
	if state != "held" || msg == outbox.ErrBadSignature.Error() {
		t.Errorf("push = %s %q, want held by the digest (not by the signature)", state, msg)
	}
}

// One row of the approval has a bad signature (its approved time written; not in the
// digest) and the other rows are right: the first row, the push, is not sent either. The
// whole approval is verified before any row is sent.
func TestAttackSendOneBadSignatureHoldsTheWholeApproval(t *testing.T) {
	t.Parallel()
	f := approved(t)
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET approved_at = '2020-01-01T00:00:00Z' WHERE kind = 'create_pr'`); err != nil {
		t.Fatal(err)
	}
	r, _ := f.s.Publish.Send(ctx)
	f.noSend(t)
	if r.Sent != 0 {
		t.Errorf("send = %+v", r)
	}
}

// A payload whose language is not one yooga writes ("fr"), signed for real, is held for
// its language (not for the digest it also breaks): the language check alone says so.
func TestAttackSendLangAloneHolds(t *testing.T) {
	t.Parallel()
	f := approved(t)
	db := f.rawDB(t)
	if _, err := db.ExecContext(ctx, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'fr')`); err != nil {
		t.Fatal(err)
	}
	f.resign(t)
	r, _ := f.s.Publish.Send(ctx)
	if r.Sent != 0 || creates(f) != 0 {
		t.Errorf("send = %+v, creates %d", r, creates(f))
	}
	var state, msg string
	if err := db.QueryRowContext(ctx, `SELECT state, coalesce(json_extract(result, '$.message'), '') FROM outbox WHERE kind = 'push_branch'`).Scan(&state, &msg); err != nil {
		t.Fatal(err)
	}
	if state != "held" || msg != outbox.ErrBadLang.Error() {
		t.Errorf("push = %s %q, want held %q", state, msg, outbox.ErrBadLang.Error())
	}
}
