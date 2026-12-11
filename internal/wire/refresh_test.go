package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// setup60 is a repository whose branch feat/x changes line 42 of a.go (of 60), with a
// review started, a thread of the agent's on line 42 and the turn handed to the agent.
func setup60(t *testing.T) (*gitfixture.Repo, *Services, review.Change, review.Thread) {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", lines(60, nil))
	r.Commit("base")
	r.Feature("feat/x", "a.go", lines(60, map[int]string{42: "changed 42"}))
	newStore(t, r.Dir)
	s := open(t, r.Dir)
	c := start(t, s)
	th, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: c.ID, Body: "42 行目", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, c.ID); err != nil {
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
	_, warnings, err := s.Review.RequestReview(ctx, agent, c.ID, "直しました")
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

// spec: 上に行を足すとずれて付き直る
func TestRefreshMovesThreadDown(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	body := lines(60, with(nil))
	parts := strings.SplitAfterN(body, "\n", 10) // the first 9 lines, then the rest
	r.Write("a.go", strings.Join(parts[:9], "")+"new 1\nnew 2\nnew 3\n"+parts[9])
	r.Commit("add 3 lines at line 10")
	request(t, s, c)
	got := oneThread(t, s, th.ID)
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
	if a := oneThread(t, s, th.ID).Anchor; !a.Outdated || a.Current != nil || a.CommitOID != c.HeadOID {
		t.Fatalf("anchor = %+v", a)
	}
	// The head goes back: the thread stays outdated.
	r.Write("a.go", lines(60, with(nil)))
	r.Commit("back")
	if _, err := s.Review.Refresh(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, th.ID).Anchor; !a.Outdated {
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
	if a := oneThread(t, s, th.ID).Anchor; !a.Outdated {
		t.Fatalf("anchor = %+v", a)
	}
}

func TestRefreshFollowsRename(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Git("mv", "a.go", "b.go")
	r.Commit("rename")
	request(t, s, c)
	a := oneThread(t, s, th.ID).Anchor
	if a.Outdated || a.Current == nil || a.Current.Path != "b.go" || a.Current.Line != 42 || a.Path != "a.go" {
		t.Fatalf("anchor = %+v (current %+v)", a, a.Current)
	}
}

// A LEFT line is a line of the merge-base: it stays while the merge-base does, and moves
// with it when the base is merged in.
func TestRefreshMovesLeftLineWithMergeBase(t *testing.T) {
	t.Parallel()
	r, s, c, _ := setup60(t)
	left, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: c.ID, Body: "元の 42 行目", Path: "a.go", Line: 42, Side: "LEFT"})
	if err != nil {
		t.Fatal(err)
	}
	// A commit on the branch that does not touch the base's lines: the LEFT line stays.
	r.Write("b.go", "b\n")
	r.Commit("b")
	if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, left.ID).Anchor; a.Outdated || a.Current == nil || a.Current.Line != 42 {
		t.Fatalf("after a commit: %+v (current %+v)", a, a.Current)
	}
	// main gets 3 lines at the top, and the branch merges it: the merge-base moves.
	r.Switch("main")
	r.Write("a.go", "top 1\ntop 2\ntop 3\n"+lines(60, nil))
	r.Commit("top")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-edit", "main")
	if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, left.ID).Anchor; a.Outdated || a.Current == nil || a.Current.Line != 45 || a.Line != 42 {
		t.Fatalf("after the merge-base moved: %+v (current %+v)", a, a.Current)
	}
}

// spec: trailer で結ぶ
func TestTrailerLinksFixCommit(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix := r.Commit("fix: the edge\n\nYugao-Thread: " + th.ID)
	if w := request(t, s, c); len(w) != 0 {
		t.Fatalf("warnings = %q", w)
	}
	got := oneThread(t, s, th.ID).FixCommits
	if len(got) != 1 || got[0].OID != fix || got[0].Source != "trailer" || got[0].Lost || got[0].Subject != "fix: the edge" {
		t.Fatalf("fix commits = %+v", got)
	}
	// The agent sees them too (list_threads and wait_for_review).
	ths, err := s.Query.Threads(ctx, mcp, c.ID, app.ThreadFilter{})
	if err != nil || len(ths) != 1 || len(ths[0].FixCommits) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	// Only that commit's diff with the range thread.
	d, err := s.Query.DiffRange(ctx, mcp, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
	if err != nil || len(d.Files) != 1 || d.HeadOID != fix || len(d.Files[0].Hunks) != 1 || d.Files[0].Hunks[0].OldStart != 47 {
		t.Fatalf("thread diff = %+v, %v", d, err)
	}
}

// design.md 3.3: a thread's fix commits are one diff, from the first parent of the oldest
// to the newest, with a note of the other commits in between (their changes are in it).
func TestThreadDiffIsOneFromFirstParentToLast(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	before := r.Head()
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix1 := r.Commit("fix: one\n\nYugao-Thread: " + th.ID)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 10: "other 10"})))
	r.Commit("other")
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 10: "other 10", 58: "fixed 58"})))
	fix2 := r.Commit("fix: two\n\nYugao-Thread: " + th.ID)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 10: "other 10", 58: "fixed 58", 2: "after 2"})))
	r.Commit("after")
	request(t, s, c)
	for _, by := range []actor.Actor{user, mcp} {
		d, err := s.Query.DiffRange(ctx, by, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
		if err != nil {
			t.Fatal(err)
		}
		if d.BaseOID != before || d.HeadOID != fix2 || len(d.Files) != 1 || !strings.Contains(d.Note, "ほかのコミット 1 個") ||
			strings.Join(d.FixCommits, ",") != fix1+","+fix2 {
			t.Fatalf("thread diff = %+v (fix1 %s)", d, fix1)
		}
		var added []string
		for _, h := range d.Files[0].Hunks {
			for _, l := range h.Lines {
				if l.Kind == "add" {
					added = append(added, l.Text)
				}
			}
		}
		if got := strings.Join(added, ","); got != "other 10,fixed 50,fixed 58" {
			t.Errorf("added lines = %q (the commit after the last fix is not in it)", got)
		}
	}
	// Only the path asked.
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID, Path: "nope.go"})
	if err != nil || len(d.Files) != 0 || d.HeadOID != fix2 {
		t.Errorf("thread diff of another path = %+v, %v", d, err)
	}
}

// main merged into the branch between two fix commits: the merge-base moves past main's
// commits, but their changes are in the one diff, and the note says a merge is in it.
func TestThreadDiffWithMainMergedBetween(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix1 := r.Commit("fix: one\n\nYugao-Thread: " + th.ID)
	r.Switch("main")
	r.Write("b.go", "from main\n")
	r.Commit("main work")
	r.Switch("feat/x")
	r.Git("merge", "--no-ff", "-q", "-m", "merge main", "main")
	merge := r.Head()
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 58: "fixed 58"})))
	fix2 := r.Commit("fix: two\n\nYugao-Thread: " + th.ID)
	request(t, s, c)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
	if err != nil || d.BaseOID != r.OID(fix1+"^") || d.HeadOID != fix2 || len(d.Files) != 2 ||
		!strings.Contains(d.Note, "マージ ("+review.Short(merge)+")") || strings.Contains(d.Note, "ほかのコミット") {
		t.Fatalf("thread diff = %+v, %v", d, err)
	}
}

// Fix commits on two lines merged later: the oldest is not an ancestor of the newest, so
// the diff goes on to the change's head (which has both), with a note.
func TestThreadDiffOfFixCommitsOnTwoLines(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	fork := r.Head()
	r.Branch("side")
	r.Write("a.go", lines(60, with(map[int]string{10: "fixed 10"})))
	sideFix := r.Commit("fix: side\n\nYugao-Thread: " + th.ID)
	r.Switch("feat/x")
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	mainFix := r.Commit("fix: main line\n\nYugao-Thread: " + th.ID)
	r.Git("merge", "--no-ff", "-q", "-m", "merge side", "side")
	head := r.Head()
	request(t, s, c)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
	if err != nil || d.BaseOID != fork || d.HeadOID != head || len(d.FixCommits) != 2 || !strings.Contains(d.Note, "一本の線の上にない") {
		t.Fatalf("thread diff = %+v, %v (side %s, main %s)", d, err, sideFix, mainFix)
	}
}

// The path filter of the range thread keeps the diff's range.
func TestThreadDiffPathKeepsRange(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix2 := r.Commit("fix: one\n\nYugao-Thread: " + th.ID)
	request(t, s, c)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID, Path: "nope.go"})
	if err != nil || len(d.Files) != 0 || d.HeadOID != fix2 {
		t.Errorf("thread diff of another path = %+v, %v", d, err)
	}
}

// linkedBy is who linked the fix commit oid to the thread (from the store).
func linkedBy(t *testing.T, s *Services, threadID, oid string) actor.Actor {
	t.Helper()
	var by actor.Actor
	err := s.store.View(ctx, func(tx *store.Tx) error {
		links, err := tx.FixLinks(threadID)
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

// A trailer link is the agent's who wrote the commit, not the user's whose refresh read
// it: the agent that last wrote on the thread, else on the change.
func TestTrailerLinkedByTheAgent(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	other, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: c.ID, Body: "全体", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Review.TakeBack(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, mcp, th.ID, "直します"); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix := r.Commit("fix: the edge\n\nYugao-Thread: " + th.ID)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 55: "fixed 55"})))
	fix2 := r.Commit("fix: the other\n\nYugao-Thread: " + other.ID)
	if _, err := s.Review.Refresh(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := linkedBy(t, s, th.ID, fix); got != mcp {
		t.Errorf("linked_by of the thread the agent wrote on = %q, want %q", got, mcp)
	}
	if got := linkedBy(t, s, other.ID, fix2); got != mcp {
		t.Errorf("linked_by of the thread no agent wrote on = %q, want %q (the change's)", got, mcp)
	}
}

// With no agent's comment, a trailer link is the agent's that started the change; an
// agent's own call links as itself.
func TestTrailerLinkedByWithoutAgentComments(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix := r.Commit("fix: the edge\n\nYugao-Thread: " + th.ID)
	if _, err := s.Review.Refresh(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := linkedBy(t, s, th.ID, fix); got != agent {
		t.Errorf("linked_by = %q, want the change's starter %q", got, agent)
	}
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 55: "fixed 55"})))
	fix2 := r.Commit("fix: more\n\nYugao-Thread: " + th.ID)
	if _, err := s.Review.Refresh(ctx, mcp, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := linkedBy(t, s, th.ID, fix2); got != mcp {
		t.Errorf("linked_by of the agent's refresh = %q, want %q", got, mcp)
	}
}

// spec: rebase で oid が変わる
func TestRebaseRelinksTrailerAndLosesExplicit(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	byTrailer := r.Commit("fix 50\n\nYugao-Thread: " + th.ID)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50", 55: "fixed 55"})))
	explicit := r.Commit("fix 55")
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{explicit[:10]}, ""); err != nil {
		t.Fatal(err)
	}
	links := oneThread(t, s, th.ID).FixCommits
	if len(links) != 2 {
		t.Fatalf("links = %+v", links)
	}
	// Squash the two into one commit that keeps the trailer: both oids are gone.
	r.Git("reset", "-q", "--soft", "HEAD~2")
	squashed := r.Commit("fix 50 and 55\n\nYugao-Thread: " + th.ID)
	request(t, s, c)
	got := map[string]readmodel.FixCommit{}
	for _, f := range oneThread(t, s, th.ID).FixCommits {
		got[f.OID] = f
	}
	if f, ok := got[squashed]; !ok || f.Source != "trailer" || f.Lost {
		t.Errorf("the trailer link did not move: %+v", got)
	}
	if _, ok := got[byTrailer]; ok {
		t.Errorf("the old trailer link stayed: %+v", got)
	}
	if f, ok := got[explicit]; !ok || f.Source != "explicit" || !f.Lost || f.Subject != "fix 55" {
		t.Errorf("the explicit link is not lost: %+v", got)
	}
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
	if err != nil || len(d.Files) != 1 || d.HeadOID != squashed || !strings.Contains(d.Note, "1 個") {
		t.Fatalf("thread diff = %+v, %v", d, err)
	}
}

// Trailer values that are not to be linked: warned of, never linked.
func TestTrailerFakeValues(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	// Another change's thread.
	r.Git("switch", "-q", "-c", "feat/y", "main")
	r.Write("y.go", lines(5, nil))
	r.Commit("y")
	other, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/y", Title: "Y"})
	if err != nil {
		t.Fatal(err)
	}
	oth, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: other.ID, Body: "y", Path: "y.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	r.Switch("feat/x")
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	r.Commit("fix\n\nYugao-Thread: " + oth.ID + "\nYugao-Thread: th_NOTANID\nYugao-Thread: th_00000000000000000000000000\nYugao-Thread: \x1b[31mred‮")
	// A merge with a trailer.
	r.Git("switch", "-q", "-c", "side", "feat/x~1")
	r.Write("side.go", "side\n")
	r.Commit("side")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side\n\nYugao-Thread: "+th.ID, "side")
	warnings := request(t, s, c)
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{oth.ID, "th_NOTANID", "th_00000000000000000000000000", "merge"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning of %s: %q", want, warnings)
		}
	}
	if strings.ContainsAny(joined, "\x1b‮") {
		t.Errorf("a warning carries a control character: %q", joined)
	}
	if got := oneThread(t, s, th.ID).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
	if got := oneThread(t, s, oth.ID).FixCommits; len(got) != 0 {
		t.Errorf("another change's thread got a link: %+v", got)
	}
}

// When there are too many trailers to read them all, a trailer link whose commit is still
// in the range stays (it may be past the cut), though this reading did not see it.
func TestTooManyTrailersKeepLinks(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "fixed 50"})))
	fix := r.Commit("fix 50\n\nYugao-Thread: " + th.ID)
	if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
		t.Fatal(err)
	}
	// A side branch with an older commit naming 6000 threads, merged in: log reads it
	// before the fix.
	r.Git("switch", "-q", "-c", "side", "feat/x~1")
	var b strings.Builder
	b.WriteString("many\n\n")
	for i := range 6000 {
		b.WriteString("Yugao-Thread: th_" + strings.Repeat("0", 21) + string(rune('A'+i%26)) + "0000\n")
	}
	r.Write("side.go", "side\n")
	r.Date = "2025-01-01T00:00:00Z"
	r.Commit(b.String())
	r.Date = "2026-02-01T00:00:00Z"
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := oneThread(t, s, th.ID).FixCommits; len(got) != 1 || got[0].OID != fix {
		t.Fatalf("the link went: %+v", got)
	}
}

func TestMarkAddressedCommitRefusals(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	baseOID := r.OID("main")
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	fix := r.Commit("fix")
	r.Git("switch", "-q", "-c", "side", "feat/x~1")
	r.Write("side.go", "side\n")
	r.Commit("side")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := r.Head()
	for _, tc := range []struct {
		name    string
		commits []string
	}{
		{"outside the range", []string{baseOID}},
		{"a merge", []string{merge}},
		{"not hex", []string{"zzzzzzz"}},
		{"too short", []string{fix[:6]}},
		{"an option", []string{"--all"}},
		{"missing", []string{strings.Repeat("0", 40)}},
		{"too many", func() []string {
			var cs []string
			for range review.MaxFixCommits + 1 {
				cs = append(cs, fix)
			}
			return cs
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Review.MarkAddressed(ctx, agent, th.ID, tc.commits, "")
			var ie *app.InputError
			if !errors.As(err, &ie) || ie.Field != "commits" {
				t.Fatalf("err = %v", err)
			}
			if got := oneThread(t, s, th.ID); got.State != "open" || len(got.FixCommits) != 0 {
				t.Errorf("changed: %+v", got)
			}
		})
	}
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, nil, ""); err == nil {
		t.Error("addressed with nothing")
	}
	got, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{strings.ToUpper(fix[:8]), fix}, "")
	if err != nil || got.State != review.ThreadAddressed {
		t.Fatalf("mark = %+v, %v", got, err)
	}
	if fc := oneThread(t, s, th.ID).FixCommits; len(fc) != 1 || fc[0].OID != fix || fc[0].Source != "explicit" {
		t.Errorf("fix commits = %+v", fc)
	}
	_ = c
}

// spec: 2 ラウンド目のレビュー (前回から)
func TestDiffSinceReview(t *testing.T) {
	t.Parallel()
	r, s, c, _ := setup60(t)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview})
	if err != nil || d.Note != "" || len(d.Files) != 0 {
		t.Fatalf("nothing since the hand-off: %+v, %v", d, err)
	}
	r.Write("b.go", "b\n")
	r.Commit("one")
	r.Write("c.go", "c\n")
	r.Commit("two")
	request(t, s, c)
	d, err = s.Query.DiffRange(ctx, user, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview})
	if err != nil || d.Note != "" || d.BaseOID != c.HeadOID || len(d.Files) != 2 || d.Files[0].Path != "b.go" || d.Files[1].Path != "c.go" {
		t.Fatalf("since review: %+v, %v", d, err)
	}
	// The history is rewritten: the head seen is not in it, so the whole diff, with a note.
	r.Git("reset", "-q", "--hard", "main")
	r.Write("a.go", lines(60, map[int]string{1: "other"}))
	r.Commit("rewritten")
	if _, err := s.Review.Refresh(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	d, err = s.Query.DiffRange(ctx, user, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != r.OID("main") || len(d.Files) != 1 {
		t.Fatalf("after a rewrite: %+v, %v", d, err)
	}
}

func TestDiffRangeRefusals(t *testing.T) {
	t.Parallel()
	_, s, c, th := setup60(t)
	for _, in := range []app.DiffInput{
		{Change: c.ID, Range: "everything"},
		{Change: c.ID, Thread: th.ID},
		{Change: c.ID, Range: app.RangeThread},
	} {
		var ie *app.InputError
		if _, err := s.Query.DiffRange(ctx, user, in); !errors.As(err, &ie) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: th.ID})
	if err != nil || len(d.Files) != 0 || d.Note == "" {
		t.Errorf("no fix commits: %+v, %v", d, err)
	}
}
