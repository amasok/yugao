package wire

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The viewer's own threads on another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md 4 章, tasks 4.1〜4.5): someone's answer marks them, the author's push
// after them is shown as the diff of the thread's file since, and the user replies and
// resolves them from the confirmation screen to review, only the threads GitHub says the
// viewer started. The rules of it are tested in app (review_threads_test.go,
// review_threads_attack_test.go, #136); here is a reply and a resolve sent through ghsync,
// and the fixture other wire tests use.

// threadsFixture is a started theirs change with two GitHub threads on b.go: "PRRT_mine"
// the viewer (me) started on the first head, and "PRRT_alice" alice started; the author
// answered both, then pushed a commit changing b.go and c.go, which the user fetched.
type threadsFixture struct {
	*theirsFixture
	id    string
	first string // the head the threads were made on
}

func newThreadsFixture(t *testing.T) *threadsFixture {
	t.Helper()
	w := newTheirs(t)
	c := w.start(t)
	first := w.head
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads,
			fakegithub.Thread{ID: "PRRT_mine", Path: "b.go", Line: 1, OriginalLine: 1, Comments: []fakegithub.Comment{
				{Author: "me", Association: "OWNER", Body: "ここを直してください", Commit: first, CreatedAt: at},
				{Author: "octocat", Association: "CONTRIBUTOR", Body: "直しました", Commit: first, CreatedAt: at.Add(time.Hour)},
			}},
			fakegithub.Thread{ID: "PRRT_alice", Path: "b.go", Line: 1, OriginalLine: 1, Comments: []fakegithub.Comment{
				{Author: "alice", Association: "MEMBER", Body: "ここも", Commit: first, CreatedAt: at},
				{Author: "octocat", Association: "CONTRIBUTOR", Body: "はい", Commit: first, CreatedAt: at.Add(time.Hour)},
			}})
	})
	gitRun(t, w.other, "checkout", "-q", "fix")
	w.commit(t, "c.go", "other\n", "Add c")
	w.head = w.commit(t, "b.go", "parser fixed\n", "Fix b again")
	w.answer(t, w.head)
	// The sync fetches the new head (design-theirs.md 2.1). GitHub's time is known to the
	// second: a reading in the same second as the start's may be taken for an older one.
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	return &threadsFixture{theirsFixture: w, id: string(c.ID), first: first}
}

// thread is the change's GitHub thread of GitHub's node id node, as the user sees it.
func (w *threadsFixture) thread(t *testing.T, node string) readmodel.Thread {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, w.id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub == nil || th.Anchor == nil {
			continue
		}
		for _, c := range th.Comments {
			if c.Author == "github:me" && node == "PRRT_mine" || c.Author == "github:alice" && node == "PRRT_alice" {
				return th
			}
		}
	}
	for _, th := range ths {
		t.Logf("%s gh=%+v anchor=%+v", th.ID, th.GitHub, th.Anchor)
		for _, c := range th.Comments {
			t.Logf("  %s %q", c.Author, c.Body)
		}
	}
	t.Fatalf("no thread %s", node)
	return readmodel.Thread{}
}

// A reply to the viewer's thread and its resolve go without a review (a comment with nothing
// written): GitHub gets the reply and the resolve through ghsync, and no review.
func TestTheirsReplyAndResolveWithoutReview(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	ops, err := w.s.Publish.ApproveReview(ctx, user, pv)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(ops) != 2 || ops[0].Kind != outbox.KindReply || ops[1].Kind != outbox.KindResolve {
		t.Fatalf("ops = %+v", ops)
	}
	res := w.send(t)
	if len(res.Responded) != 1 || len(res.Reviewed) != 0 || res.Stacked {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, w.id))
	}
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Errorf("a review was made: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
	ws := w.pulls.Writes()
	if len(ws) != 2 || ws[0].Op != "AddThreadReply" || ws[0].Target != "PRRT_mine" || ws[1].Op != "ResolveThread" ||
		ws[1].Target != "PRRT_mine" {
		t.Fatalf("writes = %+v", ws)
	}
}
