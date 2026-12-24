package store

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// Migration 5 (openspec/changes/archive/2026-12-04-review-response design.md 3.2): the outbox is made again
// with the approval's kind and the target. A first-stage operation keeps every value, and
// its signed message (v1) is what it was: an approval made before is still sent, and one
// held stays held.
func TestMigration5KeepsTheFirstStageApprovals(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:4])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state,
  title, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` + oid("b") +
		`', '` + oid("a") + `', 'user', 'open', '題', 'agent:cli', '` + ts + `', '` + ts + `')`); err != nil {
		t.Fatal(err)
	}
	ops, err := outbox.NewApproval(outbox.Approval{ChangeID: chg1, ApprovalID: "apv_1", PushID: "op_1", CreateID: "op_2",
		Token: "abcdefghijABCDEFGHIJ01", By: actor.UserTUI, At: t0, Remote: "origin", RepoID: "R_1",
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Values: outbox.Fingerprint{Owner: "octo", Name: "hello", PushURL: "git@github.com:octo/hello.git", BaseBranch: "main",
			BaseOID: oid("b"), HeadBranch: "feat/x", HeadOID: oid("a"), Title: "題", Body: "本文", ViewerID: "U_me"}})
	if err != nil {
		t.Fatal(err)
	}
	ops[0].State, ops[0].Result = outbox.Done, outbox.Result{Message: "push しました"}
	ops[1].State, ops[1].Verify, ops[1].Attempts, ops[1].FirstSentAt = outbox.Held, true, 1, t0
	before := map[string][]byte{}
	for i := range ops {
		ops[i].Signature = "sig_" + ops[i].ID
		before[ops[i].ID] = outbox.SignedMessage(ops[i])
		payload, err := opPayload(ops[i])
		if err != nil {
			t.Fatal(err)
		}
		result, err := opResult(ops[i].Result)
		if err != nil {
			t.Fatal(err)
		}
		o := ops[i]
		// The first stage's columns (migration 2).
		if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			o.ID, o.ChangeID, o.ApprovalID, o.Seq, string(o.Kind), payload, o.Digest, string(o.ApprovedBy), fmtTime(o.ApprovedAt),
			o.Viewer.ID, o.Viewer.Login, string(o.State), boolInt(o.Verify), nullStr(o.Marker), o.Attempts, nullTime(o.FirstSentAt),
			result, o.Signature, fmtTime(o.CreatedAt), fmtTime(o.UpdatedAt)); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.View(ctx, func(tx *Tx) error {
		got, err := tx.OpsOfChange(chg1)
		if err != nil {
			return err
		}
		if len(got) != 2 {
			t.Fatalf("ops = %d", len(got))
		}
		for i, o := range got {
			if o.ApprovalKind != outbox.ApprovalPublish || o.Target != "" || o.Respond != nil {
				t.Errorf("%s: kind %q target %q", o.ID, o.ApprovalKind, o.Target)
			}
			if !bytes.Equal(outbox.SignedMessage(o), before[o.ID]) || o.Signature != ops[i].Signature {
				t.Errorf("%s: the signed message changed:\n%s\n%s", o.ID, outbox.SignedMessage(o), before[o.ID])
			}
			if o.State != ops[i].State || o.Verify != ops[i].Verify || o.Attempts != ops[i].Attempts ||
				!o.FirstSentAt.Equal(ops[i].FirstSentAt) || o.Result != ops[i].Result {
				t.Errorf("%s: %+v, want %+v", o.ID, o, ops[i])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if copies, _ := filepath.Glob(filepath.Join(filepath.Dir(path), BackupDir, "yugao-v4-*.db")); len(copies) != 1 {
		t.Errorf("backups = %q", copies)
	}
	// After it, the held operation is put aside and the done one stays; a pending one of
	// the first stage is sent as before (its row moves and still checks out).
	err = s.Update(ctx, func(tx *Tx) error {
		held, err := tx.Op("op_2")
		if err != nil {
			return err
		}
		if err := held.Discard(t0); err != nil {
			return err
		}
		if err := tx.UpdateOp(held); err != nil {
			return err
		}
		pending := ops[1]
		pending.ID, pending.Seq, pending.ApprovalID, pending.State, pending.Verify, pending.Attempts =
			"op_3", 1, "apv_2", outbox.Pending, false, 0
		pending.FirstSentAt = time.Time{}
		return tx.InsertOp(pending)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(ctx, func(tx *Tx) error {
		o, err := tx.Op("op_3")
		if err != nil {
			return err
		}
		if err := o.BeginSend(t0); err != nil {
			return err
		}
		o.SentFirst(t0)
		if err := tx.UpdateOp(o); err != nil {
			return err
		}
		if err := o.Apply(outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{Number: 1, URL: "https://github.com/octo/hello/pull/1"}}, t0); err != nil {
			return err
		}
		return tx.UpdateOp(o)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx, func(tx *Tx) error {
		o, err := tx.Op("op_3")
		if err != nil {
			return err
		}
		if o.State != outbox.Done || o.Result.Number != 1 || o.ApprovalKind != outbox.ApprovalPublish {
			t.Errorf("sent after the migration: %+v", o)
		}
		h, err := tx.Op("op_2")
		if err != nil {
			return err
		}
		if h.State != outbox.Discarded || !bytes.Equal(outbox.SignedMessage(h), before["op_2"]) {
			t.Errorf("discarded: %+v", h)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The new table keeps an approval's operations to their kinds, and one seq each.
	for name, q := range map[string]string{
		"create to respond": `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, signature, created_at, updated_at) VALUES ('op_x', '` + chg1 + `', 'apv_2',
  'respond_pr', 1, 'create_pr', '{}', 'd', 'user:tui', '` + ts + `', 'U_me', 'me', 'pending', 's', '` + ts + `', '` + ts + `')`,
		"reply to publish": `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, signature, created_at, updated_at) VALUES ('op_y', '` + chg1 + `', 'apv_3',
  'publish_pr', 1, 'reply_thread', '{}', 'd', 'user:tui', '` + ts + `', 'U_me', 'me', 'pending', 's', '` + ts + `', '` + ts + `')`,
		"an agent's": `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, signature, created_at, updated_at) VALUES ('op_z', '` + chg1 + `', 'apv_4',
  'respond_pr', 1, 'reply_thread', '{}', 'd', 'agent:cli', '` + ts + `', 'U_me', 'me', 'pending', 's', '` + ts + `', '` + ts + `')`,
		"same seq": `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, signature, created_at, updated_at) VALUES ('op_w', '` + chg1 + `', 'apv_1',
  'publish_pr', 1, 'push_branch', '{}', 'd', 'user:tui', '` + ts + `', 'U_me', 'me', 'pending', 's', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// An approval to respond is written and read back whole, its payload with it; a payload
// rewritten in the file (outside yugao) changes its signed message.
func TestRespondOpsRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	p := outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", PushURL: "https://github.com/octo/hello.git",
		Remote: "origin", Branch: "feat/x", HeadOID: oid("a"), GitHubOID: oid("a")}
	ops, err := outbox.NewRespondApproval(outbox.RespondApproval{ChangeID: chg1, ApprovalID: "apv_1", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Whole: p, Ops: []outbox.RespondOp{
			{Kind: outbox.KindReply, Target: th1, ID: "op_1", Token: "abcdefghijABCDEFGHIJ01", ThreadNodeID: "PRRT_1", ReplyID: "rp_1", Body: "直しました"},
			{Kind: outbox.KindResolve, Target: th1, ID: "op_2", ThreadNodeID: "PRRT_1"},
			{Kind: outbox.KindRequest, ID: "op_3", Reviewers: []outbox.Reviewer{{ID: "U_rev", Login: "rev"}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error { got, err = tx.OpsOfChange(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("ops = %d", len(got))
	}
	for i := range got {
		if !bytes.Equal(outbox.SignedMessage(got[i]), outbox.SignedMessage(ops[i])) {
			t.Errorf("%s:\n%s\n%s", got[i].ID, outbox.SignedMessage(got[i]), outbox.SignedMessage(ops[i]))
		}
	}
	if _, err := s.db.Exec(`UPDATE outbox SET payload = replace(payload, '直しました', '別の本文') WHERE id = 'op_1'`); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error { got[0], err = tx.Op("op_1"); return err }); err != nil {
		t.Fatal(err)
	}
	if got[0].Respond.Body != "別の本文" || bytes.Equal(outbox.SignedMessage(got[0]), outbox.SignedMessage(ops[0])) {
		t.Errorf("a rewritten payload signs the same: %+v", got[0].Respond)
	}
	// A row of a kind its approval does not have is not read as one.
	if _, err := s.db.Exec(`UPDATE outbox SET approval_kind = 'merge_pr' WHERE id = 'op_2'`); err == nil {
		if err := s.View(ctx, func(tx *Tx) error { _, err = tx.Op("op_2"); return err }); err == nil {
			t.Error("a resolve of a merge approval was read")
		}
	}
}
