package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Refreshing a change through the real git: where a thread's line moves on a new head
// (the diff of the real files, a rename, the merge-base), and a fix commit's trailer read
// out of the real log. The rules of the fix commits and of the diffs are tested in app
// (refresh_test.go, #136).

// setup60 is a repository whose branch feat/x changes line 42 of a.go (of 60), with a
// review started, a thread of the agent's on line 42 and the turn handed to the agent.
func setup60(t *testing.T) (*gitfixture.Repo, *Services, review.Change, review.Thread) {
	t.Helper()
	r := gitfixture.Prepared(t, "wire:setup60", func(r *gitfixture.Repo) {
		r.Write("a.go", lines(60, nil))
		r.Commit("base")
		r.Feature("feat/x", "a.go", lines(60, map[int]string{42: "changed 42"}))
	})
	newStore(t, r.Dir)
	s := open(t, r.Dir)
	c := start(t, s)
	th, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "42 行目", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	return r, s, c, th
}

func oneThread(t *testing.T, s *Services, id string) readmodel.Thread {
	t.Helper()
	th, err := s.Query.Thread(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func request(t *testing.T, s *Services, c review.Change) []string {
	t.Helper()
	_, warnings, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "直しました")
	if err != nil {
		t.Fatal(err)
	}
	return warnings
}

// with is lines(60) with line 42 changed and more changes.
func with(change map[int]string) map[int]string {
	m := map[int]string{42: "changed 42"}
	for k, v := range change {
		m[k] = v
	}
	return m
}

// linkedBy is who linked the fix commit oid to the thread (from the store).
func linkedBy(t *testing.T, s *Services, threadID, oid string) actor.Actor {
	t.Helper()
	var by actor.Actor
	err := s.store.View(ctx, func(tx *store.Tx) error {
		links, err := tx.FixLinks(review.ThreadID(threadID))
		for _, l := range links {
			if l.OID == oid {
				by = l.LinkedBy
			}
		}
		return err
	})
	if err != nil || by == "" {
		t.Fatalf("link %s %s: %q, %v", threadID, oid, by, err)
	}
	return by
}

// spec: 上に行を足すとずれて付き直る
func TestRefreshMovesThreadDown(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	body := lines(60, with(nil))
	parts := strings.SplitAfterN(body, "\n", 10) // the first 9 lines, then the rest
	r.Write("a.go", strings.Join(parts[:9], "")+"new 1\nnew 2\nnew 3\n"+parts[9])
	r.Commit("add 3 lines at line 10")
	request(t, s, c)
	got := oneThread(t, s, string(th.ID))
	a := got.Anchor
	if a.Outdated || a.Current == nil || a.Current.Line != 45 || a.Current.StartLine != 45 || a.Current.Path != "a.go" || a.Line != 42 {
		t.Fatalf("anchor = %+v (current %+v)", a, a.Current)
	}
}

// spec: 指していた行を書き換える; outdated は戻らない
func TestRefreshOutdatesChangedLineAndStays(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, map[int]string{42: "rewritten 42"}))
	r.Commit("rewrite 42")
	request(t, s, c)
	if a := oneThread(t, s, string(th.ID)).Anchor; !a.Outdated || a.Current != nil || a.CommitOID != c.HeadOID {
		t.Fatalf("anchor = %+v", a)
	}
	// The head goes back: the thread stays outdated.
	r.Write("a.go", lines(60, with(nil)))
	r.Commit("back")
	if _, err := s.Review.Refresh(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, string(th.ID)).Anchor; !a.Outdated {
		t.Fatalf("came back: %+v", a)
	}
}

// A line whose change was undone is no longer in the diff: outdated.
func TestRefreshOutdatesLineLeavingTheDiff(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, nil))
	r.Write("b.go", "b\n")
	r.Commit("undo 42")
	request(t, s, c)
	if a := oneThread(t, s, string(th.ID)).Anchor; !a.Outdated {
		t.Fatalf("anchor = %+v", a)
	}
}

func TestRefreshFollowsRename(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Git("mv", "a.go", "b.go")
	r.Commit("rename")
	request(t, s, c)
	a := oneThread(t, s, string(th.ID)).Anchor
	if a.Outdated || a.Current == nil || a.Current.Path != "b.go" || a.Current.Line != 42 || a.Path != "a.go" {
		t.Fatalf("anchor = %+v (current %+v)", a, a.Current)
	}
}

// A LEFT line is a line of the merge-base: it stays while the merge-base does, and moves
// with it when the base is merged in.
func TestRefreshMovesLeftLineWithMergeBase(t *testing.T) {
	t.Parallel()
	r, s, c, _ := setup60(t)
	left, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "元の 42 行目", Path: "a.go", Line: 42, Side: "LEFT"})
	if err != nil {
		t.Fatal(err)
	}
	// A commit on the branch that does not touch the base's lines: the LEFT line stays.
	r.Write("b.go", "b\n")
	r.Commit("b")
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, string(left.ID)).Anchor; a.Outdated || a.Current == nil || a.Current.Line != 42 {
		t.Fatalf("after a commit: %+v (current %+v)", a, a.Current)
	}
	// main gets 3 lines at the top, and the branch merges it: the merge-base moves.
	r.Switch("main")
	r.Write("a.go", "top 1\ntop 2\ntop 3\n"+lines(60, nil))
	r.Commit("top")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-edit", "main")
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, string(left.ID)).Anchor; a.Outdated || a.Current == nil || a.Current.Line != 45 || a.Line != 42 {
		t.Fatalf("after the merge-base moved: %+v (current %+v)", a, a.Current)
	}
}

// spec: trailer で結ぶ. The trailer read out of the real log, and the range thread's diff
// of the real files (the rules of the link: app's TestTrailerLinksFixCommit).
func TestTrailerLinksFixCommit(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix := r.Commit("fix: the edge\n\nYugao-Thread: " + string(th.ID))
	if w := request(t, s, c); len(w) != 0 {
		t.Fatalf("warnings = %q", w)
	}
	got := oneThread(t, s, string(th.ID)).FixCommits
	if len(got) != 1 || got[0].OID != fix || got[0].Source != "trailer" || got[0].Lost || got[0].Subject != "fix: the edge" {
		t.Fatalf("fix commits = %+v", got)
	}
	// The agent sees them too (list_threads and wait_for_review).
	ths, err := s.Query.Threads(ctx, mcp, string(c.ID), app.ThreadFilter{})
	if err != nil || len(ths) != 1 || len(ths[0].FixCommits) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	// Only that commit's diff with the range thread.
	d, err := s.Query.DiffRange(ctx, mcp, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID)})
	if err != nil || len(d.Files) != 1 || d.HeadOID != fix || len(d.Files[0].Hunks) != 1 || d.Files[0].Hunks[0].OldStart != 47 {
		t.Fatalf("thread diff = %+v, %v", d, err)
	}
}
