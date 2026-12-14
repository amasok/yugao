package wire

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the viewer's threads on another person's pull request (review-others stage 4,
// design-review.md 4 章) that need the real adapters: the cross-repo view's count (the
// workspace's registration), and the diff since a thread through the real git (its paths
// and renames). The rest is in app (review_threads_attack_test.go, #136).

// 返事あり counts only the viewer's threads that someone answered, in the overview and in the
// cross-repo view (the repository's row), and a held thread is left out of the cross count.
func TestAttackThreadsCrossCountsOnlyTheViewersAnswered(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	cs := w.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	row := crossRow(t, cs, "hello")
	if row.TheirsAwaiting[2] != 1 || row.Theirs[2] == "" {
		t.Fatalf("row = awaiting %v theirs %v", row.TheirsAwaiting, row.Theirs)
	}
	// The viewer's own thread is answered by the viewer last: not awaiting anymore.
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		th := &r.Threads[0]
		th.Comments = append(th.Comments, fakegithub.Comment{Author: "me", Association: "OWNER", Body: "了解",
			Commit: w.first, CreatedAt: time.Now().Add(time.Hour)})
	})
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, w.id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 {
		t.Errorf("after the viewer's own last word: %v", row.TheirsAwaiting)
	}
	// Held by the user: not counted either way.
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET gh_awaiting = 1, hold = 'hold'`); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 {
		t.Errorf("held threads counted: %v", row.TheirsAwaiting)
	}
	// Closed: its row is no longer theirs.
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET hold = 'auto'; UPDATE changes SET state = 'closed'`); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 || len(row.Theirs) != 0 {
		t.Errorf("closed change counted: %v %v", row.TheirsAwaiting, row.Theirs)
	}
}

// --- the diff since a thread -------------------------------------------------------------

// pathFixture is newThreadsFixture's shape with a thread on file p (made on the first head),
// then a push by the author that changes p and c.go; rename moves p to q in that push.
func pathFixture(t *testing.T, p, q string) (*theirsFixture, string, string) {
	t.Helper()
	w := newTheirs(t)
	put := func(name, text, msg string) {
		full := filepath.Join(w.other, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, w.other, "add", "--", "./"+name)
		gitRun(t, w.other, "commit", "-q", "-m", msg)
	}
	push := func() string {
		gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
		return gitRun(t, w.other, "rev-parse", "HEAD")
	}
	put(p, "one\ntwo\n", "Add p")
	first := push()
	w.answer(t, first)
	w.head = first
	c := w.start(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{ID: "PRRT_mine", Path: p, Line: 1, OriginalLine: 1, Comments: []fakegithub.Comment{
			{Author: "me", Association: "OWNER", Body: "x", Commit: first, CreatedAt: at},
			{Author: "octocat", Association: "CONTRIBUTOR", Body: "y", Commit: first, CreatedAt: at.Add(time.Hour)},
		}})
	})
	put("c.go", "other\n", "Add c")
	if q != "" {
		gitRun(t, w.other, "mv", "--", "./"+p, "./"+q)
		gitRun(t, w.other, "commit", "-q", "-m", "rename")
		put(q, "one\ntwo\nthree\n", "edit")
	} else {
		put(p, "one\ntwo\nthree\n", "edit")
	}
	w.head = push()
	w.answer(t, w.head)
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	return w, string(c.ID), first
}

func (w *theirsFixture) sinceThread(t *testing.T, id string) (readmodel.Diff, error) {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject != string(review.SubjectConversation) {
			return w.s.Query.DiffRange(ctx, user, app.DiffInput{Change: id, Range: app.RangeThread, Thread: th.ID})
		}
	}
	t.Fatal("no GitHub thread")
	return readmodel.Diff{}, nil
}

// A path that a pathspec would mangle (a magic prefix) comes out of the real git's diff as
// it is, through the fetch of the pull request, the store and the query, and is compared as
// a string: the thread's file and only it. The eight paths (a space, a glob, a magic prefix,
// a leading dash, a non-ASCII name, quotes, a directory with a space, brackets) are
// gitrepo's TestAttackOddPathsMatchGit (since/*: HasCommit and Diff from the thread's
// commit) and app's TestAttackThreadsDiffSpecialPaths (compared as strings), #156 段 a.
func TestAttackThreadsDiffSpecialPaths(t *testing.T) {
	t.Parallel()
	const p = ":x.go"
	w, id, first := pathFixture(t, p, "")
	d, err := w.sinceThread(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.BaseOID != first || len(d.Files) != 1 || d.Files[0].Path != p {
		t.Fatalf("path %q: diff = base %s files %+v note %q", p, d.BaseOID, d.Files, d.Note)
	}
}

// The file was renamed by the author's push (the real git finds the rename): the thread's
// old path still finds its diff.
func TestAttackThreadsDiffRenamedFile(t *testing.T) {
	t.Parallel()
	w, id, first := pathFixture(t, "old.go", "new.go")
	d, err := w.sinceThread(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.BaseOID != first || len(d.Files) != 1 || d.Files[0].Path != "new.go" {
		t.Fatalf("diff = base %s files %+v note %q", d.BaseOID, d.Files, d.Note)
	}
}
