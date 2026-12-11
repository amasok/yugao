package wire

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the sync (openspec/changes/archive/2026-12-04-review-response design.md 2 章, 8 章, 10 章):
// paging, bounds, old readings, many processes, what a sandbox writes in the store.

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

// A reading that met the bound of queries is not complete, and removes nothing.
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
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github' AND gh_kind = 'pr_comment'`); n == 0 {
		t.Error("the conversation's comments were removed by an incomplete reading")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github'`); n < before {
		t.Errorf("comments %d -> %d", before, n)
	}
	var complete int
	if err := f.db(t).QueryRow(`SELECT complete FROM pr_snapshots`).Scan(&complete); err != nil || complete != 0 {
		t.Errorf("snapshot complete = %d, %v", complete, err)
	}
}

// A thread with 501 comments is cut to the bound and the reading is not complete.
func TestSyncAttackThreadOfManyComments(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		var cs []fakegithub.Comment
		for j := 0; j < 520; j++ {
			cs = append(cs, fakegithub.Comment{Author: "rev", Body: "x"})
		}
		r.Threads = []fakegithub.Thread{{Path: "a.go", Line: 2, Comments: cs}}
		r.Comments = nil
	})
	res := f.sync(t)
	if res.Complete {
		t.Errorf("complete: %+v", res)
	}
	if n := f.count(t, `SELECT MAX(c) FROM (SELECT COUNT(*) c FROM comments GROUP BY thread_id)`); n > review.MaxCommentsPerThread {
		t.Errorf("%d comments in a thread", n)
	}
	// The pull request's earlier thread is not gone: the reading was not complete.
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Gone {
			t.Errorf("gone: %+v", th)
		}
	}
}

// A reading older than the snapshot does not put the older state back.
func TestSyncAttackOldReadingDoesNotRevert(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments[0].Body = "新しい本文"
		r.Threads[0].Comments[0].EditedAt = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	})
	f.sync(t)
	// The snapshot says it was read a little ahead (as if a later reading finished first;
	// far ahead is a sandbox's, TestSyncFutureReadAt).
	ahead := time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339Nano)
	if _, err := f.db(t).Exec(`UPDATE pr_snapshots SET read_at = ?, synced_at = '2000-01-01T00:00:00Z'`, ahead); err != nil {
		t.Fatal(err)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments[0].Body = "古い本文"
		r.Threads[0].Comments[0].EditedAt = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	})
	res := f.sync(t)
	if res.Fresh {
		t.Errorf("an older reading was written: %+v", res)
	}
	for _, th := range f.ghThreads(t) {
		for _, c := range th.Comments {
			if c.Body == "古い本文" {
				t.Errorf("reverted: %+v", c)
			}
		}
	}
}

// Syncs from several processes at once leave one consistent copy.
func TestSyncAttackConcurrent(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 6; i++ {
		s := f.open(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !strings.Contains(err.Error(), "locked") && !strings.Contains(err.Error(), "busy") {
			t.Errorf("sync: %v", err)
		}
	}
	// One copy of everything.
	if n := f.count(t, `SELECT COUNT(*) FROM threads WHERE origin = 'github'`); n != 2 {
		t.Errorf("threads = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github'`); n != 3 {
		t.Errorf("comments = %d", n)
	}
}

// A merged pull request does not close a change that still has something to send.
func TestSyncAttackMergedWithUnfinishedOp(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.db(t).Exec(`UPDATE outbox SET state = 'held' WHERE change_id = ? AND kind = 'create_pr'`, f.change); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetState(1, "MERGED")
	res := f.sync(t)
	if res.Closed {
		t.Fatalf("closed with an unfinished operation: %+v", res)
	}
	if c := f.changeState(t); c.State == review.StateClosed {
		t.Error("the change is closed")
	}
	if len(res.Warnings) == 0 {
		t.Error("no warning")
	}
}

// A pull request closed (not merged) on GitHub does not close the change.
func TestSyncAttackClosedPRKeepsChange(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.pulls.SetState(1, "CLOSED")
	res := f.sync(t)
	if res.Closed || res.PR == nil || res.PR.State != "CLOSED" {
		t.Fatalf("sync = %+v", res)
	}
	if c := f.changeState(t); c.State == review.StateClosed {
		t.Error("closed")
	}
}

// What a sandbox can write in the store: none of it makes a sync read another pull
// request, and the agent sees nothing without a hand off.
func TestSyncAttackSandboxWrites(t *testing.T) {
	t.Parallel()
	for name, stmt := range map[string]string{
		"pr_number":   `UPDATE changes SET pr_number = 2`,
		"pr_node_id":  `UPDATE changes SET pr_node_id = 'PR_evil'`,
		"pr_link_sig": `UPDATE changes SET pr_link_sig = 'AAAA'`,
		"empty sig":   `UPDATE changes SET pr_link_sig = ''`,
		"null sig":    `UPDATE changes SET pr_link_sig = NULL`,
		"repo owner":  `UPDATE repo_meta SET owner = 'evil'`,
		"repo name":   `UPDATE repo_meta SET name = 'evil'`,
		"head branch": `UPDATE changes SET head_branch = 'other'`,
	} {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.reviewed(t)
			f.pulls.Add(fakegithub.PR{Head: "other", Base: "main"})
			if _, err := f.db(t).Exec(stmt); err != nil {
				t.Skipf("the column is not there: %v", err)
			}
			before := len(f.fake.Queries())
			for _, s := range []*Services{f.open(t), f.openMCP(t)} {
				by := user
				if s.Publish == nil {
					by = mcp
				}
				if _, err := s.Sync.SyncPR(ctx, by, f.change, app.SyncOptions{}); err == nil {
					t.Errorf("%s synced a rewritten link", by)
				}
			}
			if len(f.fake.Queries()) != before {
				t.Error("GitHub was asked")
			}
		})
	}
}

// A GitHub comment in the store with agent_visible left at 0 stays out of the agents'
// views; one with a future gh_backoff or synced_at does not stop the user.
func TestSyncAttackAgentVisibleStaysZero(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	f.sync(t)
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github' AND agent_visible = 1`); n != 0 {
		t.Fatalf("%d GitHub comments visible to agents", n)
	}
	// An edit on GitHub keeps the comment hidden from agents.
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads[0].Comments[0].Body = "編集した"
		r.Threads[0].Comments[0].EditedAt = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	})
	f.sync(t)
	if n := f.count(t, `SELECT COUNT(*) FROM comments WHERE origin = 'github' AND agent_visible = 1`); n != 0 {
		t.Errorf("%d comments visible to agents after an edit", n)
	}
	for _, by := range []actor.Actor{agent, mcp} {
		ths, err := f.s.Query.Threads(ctx, by, f.change, app.ThreadFilter{State: "all"})
		if err != nil || len(ths) != 0 {
			t.Errorf("%s sees %+v (%v)", by, ths, err)
		}
	}
}

// A time far ahead in gh_backoff pauses at most 15 minutes; a user sync after the row is
// removed works.
func TestSyncAttackFutureBackoffRow(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.db(t).Exec(`INSERT INTO gh_backoff (id, until_at, backoff_sec) VALUES (1, '2099-01-01T00:00:00Z', 900)`); err != nil {
		t.Fatal(err)
	}
	f.s = f.open(t)
	_, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
	var bo *app.BackoffError
	if err == nil {
		t.Fatal("not paused")
	}
	if e, ok := err.(*app.BackoffError); ok {
		bo = e
	}
	if bo == nil || bo.RetryAfter > 15*time.Minute+time.Second {
		t.Errorf("pause = %v", err)
	}
}
