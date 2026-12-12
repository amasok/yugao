package wire

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章,
// 8 章, 10 章) through a fake GitHub: the Importer's paging. The sync's own rules under
// attack (bounds, old readings, many processes, what a sandbox writes in the store, an
// incomplete reading) are tested in internal/app (#134); the bound of queries of a reading
// in ghsync's TestImporterQueryBound (#156).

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
