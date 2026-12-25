package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Which copies a reading deletes, and the time of the copies
// (openspec/changes/archive/2026-12-25-pr-artifacts design.md 6 章, specs/pr-sync).

func handArt(t *testing.T, s *Store, id review.ChangeID, a review.Artifact) {
	t.Helper()
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(id, a.GHID, a.HandMark(), artAt) }); err != nil {
		t.Fatal(err)
	}
}

// One the reading names as still on GitHub, though not copied (not of its form now), keeps
// its copy and its handing; with one whose id could not be read, nothing is deleted.
func TestPutArtifactsKeepsWhatTheReadingLeftOut(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	a, b, c := art(11, 1, "a", "one"), art(12, 2, "b", "two"), art(13, 3, "c", "three")
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a, b, c}}, artAt)
	handArt(t, s, chg1, b)

	// b is not of its form now, c is gone.
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}, Skipped: 1, Kept: []int64{12}}, artAt.Add(time.Hour))
	got, _, _ := arts(t, s, chg1)
	if names(got) != "a,b" || !got[1].Handed() {
		t.Fatalf("after one left out by its id: %s", names(got))
	}
	// One without an id: it may be a or b, so neither is gone.
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Skipped: 2, Unknown: 2}, artAt.Add(2*time.Hour))
	got, st, _ := arts(t, s, chg1)
	if names(got) != "a,b" || !got[1].Handed() || st.Skipped != 2 {
		t.Fatalf("after ones left out without an id: %s", names(got))
	}
}

// A reading of more than one page deletes a copy only when the reading before had it not
// either: one deleted on GitHub between two pages can hide another.
func TestPutArtifactsPagedDeletesAtTheSecondMiss(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	a, b, c := art(11, 1, "a", "one"), art(12, 2, "b", "two"), art(13, 3, "c", "three")
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a, b, c}}, artAt)
	handArt(t, s, chg1, b)
	paged := func(items ...review.Artifact) review.ArtifactsRead {
		return review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: items, Paged: true}
	}
	// b and c are passed over once: both stay.
	putArts(t, s, chg1, paged(a), artAt.Add(time.Hour))
	if got, _, _ := arts(t, s, chg1); names(got) != "a,b,c" || !got[1].Handed() {
		t.Fatalf("after the first miss: %s", names(got))
	}
	// b is back (it was only passed over), c is missed again: c is gone.
	putArts(t, s, chg1, paged(a, b), artAt.Add(2*time.Hour))
	if got, _, _ := arts(t, s, chg1); names(got) != "a,b" || !got[1].Handed() {
		t.Fatalf("after the second miss of c: %s", names(got))
	}
	// b's miss was forgotten when it was read: one more miss does not delete it.
	putArts(t, s, chg1, paged(a), artAt.Add(3*time.Hour))
	if got, _, _ := arts(t, s, chg1); names(got) != "a,b" {
		t.Fatalf("after b's miss anew: %s", names(got))
	}
	// A reading of one page deletes at once.
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{b}}, artAt.Add(4*time.Hour))
	if got, _, _ := arts(t, s, chg1); names(got) != "b" {
		t.Fatalf("after a reading of one page: %s", names(got))
	}
}

// A pull request with more than fifty artifacts is never read whole: the rows below the
// largest number read that the reading had not are gone, so that they do not push out of
// sight what the last reading did read.
func TestArtifactsKeptRowsHideTheLastReading(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	reading := func(from int) review.ArtifactsRead {
		r := review.ArtifactsRead{Outcome: review.ArtifactsOK, More: true}
		for i := from; i < from+review.MaxArtifacts; i++ {
			r.Items = append(r.Items, art(int64(100+i), i, fmt.Sprintf("a%d", i), "b"))
		}
		return r
	}
	putArts(t, s, chg1, reading(1), artAt)
	// #1-#10 are deleted on GitHub; the first fifty of the rest are read.
	putArts(t, s, chg1, reading(11), artAt.Add(time.Hour))
	got, _, _ := arts(t, s, chg1)
	if len(got) != review.MaxArtifacts || got[0].Number != 11 || got[len(got)-1].Number != 60 {
		t.Fatalf("%d rows from #%d", len(got), got[0].Number)
	}
	// A reading that stopped at the bound deletes nothing at or above what it read.
	putArts(t, s, chg1, reading(1), artAt.Add(2*time.Hour))
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pr_artifacts WHERE change_id = ?`, chg1).Scan(&n); err != nil || n != 60 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// The time of the copies is that of the last reading that succeeded: a reading that failed
// moves when it was tried, not that.
func TestArtifactReadKeepsWhenItLastSucceeded(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsFailed, HTTP: 503}, artAt)
	if _, st, ok := arts(t, s, chg1); !ok || !st.OKAt.IsZero() || !st.ReadAt.Equal(artAt) {
		t.Fatalf("never read: %+v", st)
	}
	okAt := artAt.Add(time.Hour)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "a", "one")}}, okAt)
	if _, st, _ := arts(t, s, chg1); !st.OKAt.Equal(okAt) || !st.ReadAt.Equal(okAt) {
		t.Fatalf("read: %+v", st)
	}
	for i, o := range []review.ArtifactOutcome{review.ArtifactsFailed, review.ArtifactsRefused, review.ArtifactsChanged} {
		at := okAt.Add(time.Duration(i+1) * 48 * time.Hour)
		putArts(t, s, chg1, review.ArtifactsRead{Outcome: o}, at)
		if _, st, _ := arts(t, s, chg1); !st.OKAt.Equal(okAt) || !st.ReadAt.Equal(at) || st.Outcome != o {
			t.Errorf("after %s: %+v", o, st)
		}
	}
	again := okAt.Add(1000 * time.Hour)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK}, again)
	if _, st, _ := arts(t, s, chg1); !st.OKAt.Equal(again) {
		t.Errorf("read again: %+v", st)
	}
}
