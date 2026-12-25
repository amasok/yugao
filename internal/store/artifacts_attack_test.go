package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The artifacts' rows against another change, a reading that must not be taken, and rows
// written from outside (openspec/changes/archive/2026-12-25-pr-artifacts design.md 3 章).

// A complete reading of one change, even an empty one, leaves another change's copies and
// handing alone, and handing by another change's id finds nothing.
func TestArtifactsOfAnotherChangeAreNotTouched(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	const other = review.ChangeID(chg2) // openAgentStore makes both
	read := review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "a", "b")}}
	putArts(t, s, chg1, read, artAt)
	putArts(t, s, other, read, artAt)
	mark := art(11, 1, "a", "b").HandMark()
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(other, 11, mark, artAt) }); err != nil {
		t.Fatal(err)
	}
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK}, artAt.Add(time.Hour))
	if got, _, _ := arts(t, s, chg1); len(got) != 0 {
		t.Errorf("chg1 = %s", names(got))
	}
	if got, st, _ := arts(t, s, other); len(got) != 1 || !got[0].Handed() || !st.ReadAt.Equal(artAt) {
		t.Errorf("the other change: %+v, %+v", got, st)
	}
	err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg1, 11, mark, artAt) })
	if !errors.Is(err, review.ErrNotFound) {
		t.Errorf("handing what is not there: %v", err)
	}
}

// Rows changed from outside into forms the sync never writes are not handed out.
func TestArtifactsRowsFromOutsideAreLeftOut(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]string{
		"a name of two lines": "name = 'a' || char(10) || 'b'",
		"a name of an escape": "name = 'a' || char(27) || '[2J*'",
		"a sha too short":     "body_sha = 'x' || substr(body_sha, 3) || ''",
		"a commit not one":    "commit_oid = '--upload-pack=x'",
		"a huge number":       "number = 1000000001",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := openAgentStore(t)
			putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "a", "b"), art(12, 2, "good", "b")}}, artAt)
			if err := s.Update(ctx, func(tx *Tx) error {
				// The check of the column's length is the schema's own: go round it.
				if _, err := tx.tx.ExecContext(tx.ctx, "PRAGMA ignore_check_constraints = ON"); err != nil {
					return err
				}
				if _, err := tx.tx.ExecContext(tx.ctx, "UPDATE pr_artifacts SET "+set+" WHERE gh_id = 11"); err != nil {
					return err
				}
				_, err := tx.tx.ExecContext(tx.ctx, "PRAGMA ignore_check_constraints = OFF")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			got, _, _ := arts(t, s, chg1)
			if names(got) != "good" || strings.ContainsAny(names(got), "\n\x1b") {
				t.Errorf("read %q", names(got))
			}
		})
	}
}
