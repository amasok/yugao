package store

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Who resolved the threads and how many checks passed are kept with the checks, and who
// withdrew a request with the reviewers, without a column of their own; what is not a login
// is not read, whoever wrote it.
func TestPRSnapshotKeepsWhoResolved(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	snap := review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("a"), BaseBranch: "main",
		ViewerID: "U_me", ViewerLogin: "me", ReadAt: t0, SyncedAt: t0,
		Checks:     review.Checks{State: "FAILURE", Passed: 2, Items: []review.CheckItem{{Name: "lint", State: "FAILURE"}}},
		Reviewers:  []review.Reviewer{{ID: "U1", Login: "rev", State: "DISMISSED", Withdrawn: true}},
		ResolvedBy: map[string]string{"PRRT_1": "octocat", "PRRT_2": "a\x1b[2J b"}}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.PutPRSnapshot(snap)
	}); err != nil {
		t.Fatal(err)
	}
	var got review.PRSnapshot
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, _, err = tx.PRSnapshot(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got.ResolvedBy) != "map[PRRT_1:octocat]" || got.Checks.Passed != 2 || got.Checks.State != "FAILURE" || len(got.Checks.Items) != 1 ||
		len(got.Reviewers) != 1 || !got.Reviewers[0].Withdrawn {
		t.Errorf("read back: %+v", got)
	}
}
