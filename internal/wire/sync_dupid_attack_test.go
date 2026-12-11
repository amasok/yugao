package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The same node id twice in one answer (GitHub never does it, but the answer is not ours)
// must not make every later sync fail with a constraint error.
func TestSyncAttackDuplicateNodeIDs(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(r *fakegithub.ReviewData){
		"comment in a thread": func(r *fakegithub.ReviewData) {
			r.Threads = []fakegithub.Thread{{Path: "a.go", Line: 2, Comments: []fakegithub.Comment{
				{ID: "PRRC_dup", Author: "rev", Body: "one"}, {ID: "PRRC_dup", Author: "rev", Body: "two"}}}}
		},
		"comment of the conversation": func(r *fakegithub.ReviewData) {
			r.Comments = []fakegithub.Comment{{ID: "IC_dup", Author: "rev", Body: "x"}, {ID: "IC_dup", Author: "rev", Body: "y"}}
		},
		"thread": func(r *fakegithub.ReviewData) {
			r.Threads = []fakegithub.Thread{
				{ID: "PRRT_same", Path: "a.go", Line: 2, Comments: []fakegithub.Comment{{Author: "rev", Body: "a"}}},
				{ID: "PRRT_same", Path: "a.go", Line: 3, Comments: []fakegithub.Comment{{Author: "rev", Body: "b"}}},
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
				r.HeadOID = f.repo.OID("feat/x")
				edit(r)
			})
			f.s = f.open(t)
			if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
				t.Errorf("sync: %v", err)
			}
		})
	}
}
