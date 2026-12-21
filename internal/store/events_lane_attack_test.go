package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// agent-watch (#250) design.md 14.2 attacks on the lane of EventChanges.

// Over the batch of 200: every change has its own lane; one not of its form is none.
func TestEventChangesLaneAttackBatches(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	const total = 450
	id := func(i int) review.ChangeID { return review.ChangeID(fmt.Sprintf("chg_01J00000000000000%09d", i)) }
	var ids []review.ChangeID
	var stmts []string
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := range total {
			ids = append(ids, id(i))
			if err := tx.InsertChange(sampleChange(string(id(i)), fmt.Sprintf("feat/%d", i))); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for i := range total {
		switch i % 4 {
		case 0:
			stmts = append(stmts, fmt.Sprintf(`UPDATE changes SET lane = 'ln-%d' WHERE id = '%s'`, i, id(i)))
		case 1:
			stmts = append(stmts, fmt.Sprintf(`UPDATE changes SET lane = '%s' WHERE id = '%s'`, strings.Repeat("z", 500), id(i)))
		case 2:
			stmts = append(stmts, fmt.Sprintf(`UPDATE changes SET lane = 'a' || char(27) || '%d' WHERE id = '%s'`, i, id(i)))
		}
	}
	rawRefs(t, s, stmts...)
	got := eventChanges(t, s, ids...)
	if len(got) != total {
		t.Fatalf("got %d", len(got))
	}
	for i := range total {
		want := review.Lane("")
		if i%4 == 0 {
			want = review.Lane(fmt.Sprintf("ln-%d", i))
		}
		if i%4 == 2 { // the driver takes the control character out first: a clean lane or none
			want = review.Lane(fmt.Sprintf("a%d", i))
		}
		if got[id(i)].Lane != want {
			t.Errorf("%d lane = %q, want %q", i, got[id(i)].Lane, want)
		}
	}
}
