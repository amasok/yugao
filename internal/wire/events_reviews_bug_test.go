package wire

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The viewer's own PR is read first from the repository's list (no counts), and the
// search of the viewer's own (with the counts) is then ignored for it (mineSeen in
// ghsync/others.go addMine): the counts stay 0, my_pr_activity never comes.
func TestAttackStatusEventsReviewsMyPRCountsThroughWire(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
		r.PRs = append(r.PRs, fakegithub.OtherPR{Number: 9, Title: "mine", Author: "me", Head: "feat/x", Base: "main", Reviews: 1, Comments: 1, UpdatedAt: time.Now()})
	})
	synctest.Test(t, func(t *testing.T) {
		w := x.startWatch(t, x.state(t))
		defer w.stop()
		synctest.Wait()
		w.take()
		x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
			for i := range r.PRs {
				if r.PRs[i].Number == 9 {
					r.PRs[i].Reviews, r.PRs[i].Comments = 3, 4
				}
			}
		})
		settle(13 * time.Minute)
		lines := w.take()
		if len(lines) != 1 || lines[0].Kind != "my_pr_activity" || lines[0].Number != 9 || *lines[0].Reviews != 2 || *lines[0].Comments != 3 {
			t.Fatalf("lines = %+v", lines)
		}
	})
}
