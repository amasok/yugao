//go:build unix

package store

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
)

// A row with no approval kind (the first stage's) is read as publish_pr's, by every reading
// of operations, with the message its signature was made of; the store writes none (#340).
func TestEmptyApprovalKindIsReadAsPublish(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ops := sampleOps(t, "apv_1", actor.UserTUI)
	ops[0].State = outbox.Done
	signed := map[string]string{}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		got := readOp(t, s, o.ID) // the payload as the store gives it (termsafe)
		got.ApprovalKind = ""
		signed[o.ID] = string(outbox.SignedMessage(got))
	}
	rewrite(t, s, `UPDATE outbox SET approval_kind = ''`)
	if err := s.View(ctx, func(tx *Tx) error {
		all, err := tx.OpsOfChange(chg1)
		if err != nil {
			return err
		}
		if len(all) != 2 {
			t.Errorf("%d operations", len(all))
		}
		for _, o := range all {
			if o.ApprovalKind != outbox.ApprovalPublish {
				t.Errorf("%s: approval kind %q", o.ID, o.ApprovalKind)
			}
			if got := string(outbox.SignedMessage(o)); got != signed[o.ID] {
				t.Errorf("%s: the signed message changed:\n%s\n%s", o.ID, got, signed[o.ID])
			}
		}
		states, err := tx.OpStatesOfDone()
		if err != nil {
			return err
		}
		if len(states) != 2 {
			t.Errorf("%d states", len(states))
		}
		for _, o := range states {
			if o.ApprovalKind != outbox.ApprovalPublish {
				t.Errorf("state of %s: approval kind %q", o.ID, o.ApprovalKind)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	o := sampleOps(t, "apv_2", actor.UserTUI)[0]
	o.ApprovalKind = ""
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(o) }); err == nil {
		t.Error("an operation of no approval kind was written")
	}
}
