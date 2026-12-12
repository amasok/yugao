package wire

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章,
// 8 章, 10 章) through a fake GitHub: the Importer's paging and bound of queries. The
// sync's own rules under attack (bounds, old readings, many processes, what a sandbox
// writes in the store) are tested in internal/app (#134).

func (f *pubFixture) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db(t).QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// More than a page of threads (120) and of comments (230) is read whole.
func TestSyncAttackPaging(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = f.repo.OID("feat/x")
		for i := 0; i < 120; i++ {
			r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2,
				Comments: []fakegithub.Comment{{Author: "rev", Body: fmt.Sprintf("t%d", i)}}})
		}
		var many []fakegithub.Comment
		for i := 0; i < 230; i++ {
			many = append(many, fakegithub.Comment{Author: "rev", Body: fmt.Sprintf("c%d", i)})
		}
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 3, Comments: many})
	})
	res := f.sync(t)
	if !res.Complete || res.NewThreads != 121 || res.NewComments != 120+230 {
		t.Fatalf("sync = %+v", res)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM threads WHERE origin = 'github'`); n != 121 {
		t.Errorf("threads = %d", n)
	}
	// A second reading changes nothing.
	if res := f.sync(t); res.NewThreads != 0 || res.NewComments != 0 || !res.Complete {
		t.Errorf("again = %+v", res)
	}
}

// A reading that met the Importer's bound of queries is not complete, and removes nothing
// (what an incomplete reading does in the store: app's TestSyncAttackIncompleteRemovesNothing).
func TestSyncAttackIncompleteRemovesNothing(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	before := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github'`)
	// 60 threads of 150 comments each: the first page of comments is cut and each needs
	// another query, far past 40 queries. The first thread of before is no longer there.
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = nil
		r.Comments = nil
		r.Reviews = nil
		for i := 0; i < 60; i++ {
			var cs []fakegithub.Comment
			for j := 0; j < 150; j++ {
				cs = append(cs, fakegithub.Comment{Author: "rev", Body: "x"})
			}
			r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2, Comments: cs})
		}
	})
	res := f.sync(t)
	if res.Complete {
		t.Fatalf("a reading of more than 40 queries was complete: %+v", res)
	}
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Gone {
			t.Errorf("a thread was marked gone by an incomplete reading: %+v", th)
		}
	}
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github'`); n < before {
		t.Errorf("comments %d -> %d", before, n)
	}
}
