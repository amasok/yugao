package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

func sampleOps(t *testing.T, approval string, by actor.Actor) []outbox.Op {
	t.Helper()
	ops, err := outbox.NewApproval(outbox.Approval{ChangeID: chg1, ApprovalID: approval, PushID: "op_" + approval + "1",
		CreateID: "op_" + approval + "2", Token: "abcdefghijABCDEFGHIJ01", By: actor.UserTUI, At: t0, Remote: "origin",
		RepoID: "R_1", Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Values: outbox.Fingerprint{Owner: "octo", Name: "hello", PushURL: "git@github.com:octo/hello.git", BaseBranch: "main",
			BaseOID: oid("b"), HeadBranch: "feat/x", HeadOID: oid("a"), Title: "題", Body: "本文\n\x1b[31m赤", ViewerID: "U_me"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range ops {
		ops[i].ApprovedBy = by
	}
	return ops
}

func TestOutboxRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops := sampleOps(t, "apv_1", actor.UserTUI)
	err := s.Update(ctx, func(tx *Tx) error {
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
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.OpsOfChange(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Push == nil || *got[0].Push != *ops[0].Push || got[1].Create == nil {
		t.Fatalf("ops = %+v", got)
	}
	if strings.ContainsRune(got[1].Create.Body, 0x1b) {
		t.Error("the payload read is not terminal-safe")
	}
	if got[1].Marker != ops[1].Marker || got[1].Digest != ops[1].Digest || got[1].Viewer != ops[1].Viewer || !got[1].ApprovedAt.Equal(t0) {
		t.Errorf("create = %+v", got[1])
	}

	// Sending moves the state, the tries, the time first sent and the result.
	o := got[1]
	_ = o.BeginSend(t0)
	o.Unknown("cut", t0)
	o.SentFirst(t0.Add(time.Second))
	o.Result.Warning = "w"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.UpdateOp(o) }); err != nil {
		t.Fatal(err)
	}
	var back outbox.Op
	var pending []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		if back, err = tx.Op(o.ID); err != nil {
			return err
		}
		pending, err = tx.OpsInState(outbox.Pending, outbox.Sending)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if back.State != outbox.Pending || !back.Verify || back.Attempts != 1 || !back.FirstSentAt.Equal(t0.Add(time.Second)) ||
		back.Result.Message != "cut" || back.Result.Warning != "w" {
		t.Errorf("back = %+v", back)
	}
	if len(pending) != 2 {
		t.Errorf("pending = %d", len(pending))
	}
	if err := s.View(ctx, func(tx *Tx) error { _, err := tx.Op("op_none"); return err }); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("a missing op: %v", err)
	}
}

// OpStatesOfDone reads every operation of the approvals with one done (its other ones
// too), with their states, and none of the approvals with none done (#231).
func TestOpStatesOfDone(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	partly, none := sampleOps(t, "apv_1", actor.UserTUI), sampleOps(t, "apv_2", actor.UserTUI)
	_ = partly[0].BeginSend(t0)
	if err := partly[0].Apply(outbox.Report{Outcome: outbox.Sent}, t0); err != nil {
		t.Fatal(err)
	}
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range append(partly, none...) {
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
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.OpStatesOfDone()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d operations: %+v", len(got), got)
	}
	for i, want := range []outbox.State{outbox.Done, outbox.Pending} {
		o := got[i]
		if o.ID != partly[i].ID || o.ApprovalID != "apv_1" || o.ApprovalKind != outbox.ApprovalPublish || o.Seq != partly[i].Seq ||
			o.Kind != partly[i].Kind || o.State != want {
			t.Errorf("op %d = %+v", i, o)
		}
		if o.Push != nil || o.Create != nil || o.Signature != "" {
			t.Errorf("op %d read more than its state: %+v", i, o)
		}
	}
}

// without25 takes away what migrations 25 (the column revoke_settled and its partial index,
// #237) and 41 (the column request_ref) added to the outbox, for the tests of earlier
// migrations that compare every column and index of the outbox before and after.
func without25(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`DROP INDEX outbox_unsettled; ALTER TABLE outbox DROP COLUMN revoke_settled;
ALTER TABLE outbox DROP COLUMN request_ref`); err != nil {
		t.Fatal(err)
	}
}

// SettleRevokes marks only the approvals whose every operation is finished, and
// OpStatesOfDone reads them no longer, through the partial index (#237).
func TestSettleRevokes(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	all, partly := sampleOps(t, "apv_1", actor.UserTUI), sampleOps(t, "apv_2", actor.UserTUI)
	for i := range all {
		_ = all[i].BeginSend(t0)
		if err := all[i].Apply(outbox.Report{Outcome: outbox.Sent}, t0); err != nil {
			t.Fatal(err)
		}
	}
	_ = partly[0].BeginSend(t0)
	if err := partly[0].Apply(outbox.Report{Outcome: outbox.Sent}, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range append(all, partly...) {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return tx.SettleRevokes("apv_1", "apv_2", "apv_none")
	}); err != nil {
		t.Fatal(err)
	}
	var got []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.OpStatesOfDone()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ApprovalID != "apv_2" || got[1].ApprovalID != "apv_2" {
		t.Errorf("read %+v, want apv_2's alone", got)
	}
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN SELECT approval_id FROM outbox WHERE state = 'done' AND revoke_settled = 0`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if p := strings.Join(plan, "; "); !strings.Contains(p, "outbox_unsettled") {
		t.Errorf("the approvals not settled are not read through the index: %s", p)
	}
}

// The table refuses an approval by anyone but the user, whatever the use case let through.
func TestOutboxOnlyUserApproves(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertOp(sampleOps(t, "apv_1", actor.AgentCLI)[0])
	})
	if err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Errorf("an agent's approval was stored: %v", err)
	}
}

func TestSetPublished(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.SetPublished(review.PRCreated{ChangeID: chg1, Number: 7, NodeID: "PR_7", URL: "https://github.com/octo/hello/pull/7"}, t0)
	})
	if err != nil {
		t.Fatal(err)
	}
	var c review.Change
	_ = s.View(ctx, func(tx *Tx) error { c, err = tx.Change(chg1); return err })
	if c.State != review.StatePublished || c.PRNumber != 7 || c.PRNodeID != "PR_7" || c.PRURL == "" {
		t.Errorf("change = %+v", c)
	}
	// Only an open change is published (twice is an error, not a second link).
	err = s.Update(ctx, func(tx *Tx) error {
		return tx.SetPublished(review.PRCreated{ChangeID: chg1, Number: 8, NodeID: "PR_8", URL: "u"}, t0)
	})
	if err == nil {
		t.Error("published twice")
	}
}

func TestSendLock(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	a := openNew(t, path)
	b, err := Open(ctx, path) // another process's store on the same file
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	unlock, err := a.LockSend(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.LockSend(ctx); !errors.Is(err, ErrSendLocked) {
		t.Errorf("a second sender got the lock: %v", err)
	}
	unlock()
	unlock() // twice is harmless
	unlock2, err := b.LockSend(ctx)
	if err != nil {
		t.Fatalf("the lock was not let go: %v", err)
	}
	unlock2()
}

// The lock is a file of another process: a lock held there keeps this one from sending.
func TestSendLockAcrossFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	unlock, err := lockFile(ctx, filepath.Join(dir, LockFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(ctx, filepath.Join(dir, LockFile)); !errors.Is(err, ErrSendLocked) {
		t.Errorf("the file lock was taken twice: %v", err)
	}
	unlock()
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := lockFile(ctx, filepath.Join(dir, "link")); err == nil {
		t.Error("a link was used as the lock file")
	}
}
