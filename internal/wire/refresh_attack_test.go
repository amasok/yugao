package wire

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func fileLines(r *gitfixture.Repo, rev, path string) []string {
	return strings.Split(strings.TrimSuffix(r.Git("show", rev+":"+path), "\n"), "\n")
}

func refresh(t *testing.T, s *Services, c review.Change) {
	t.Helper()
	if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
		t.Fatal(err)
	}
}

func linkOIDs(th readmodel.Thread) map[string]readmodel.FixCommit {
	m := map[string]readmodel.FixCommit{}
	for _, f := range th.FixCommits {
		m[f.OID] = f
	}
	return m
}

// A commit message that holds the record separators must not put a commit that is not in
// the change's range into the log: mark_addressed would accept it, and a trailer in the
// forged record would link it.
func TestAttackForgedLogRecord(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	mainOID := r.OID("main")
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	forged := "\x1e" + mainOID + "\x1f\x1f" + th.ID + "\x1fforged"
	r.Commit("fix" + forged)
	var ie *app.InputError
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{mainOID}, ""); !errors.As(err, &ie) || ie.Field != "commits" {
		t.Errorf("a commit outside the range was taken: %v", err)
	}
	request(t, s, c)
	if l := linkOIDs(oneThread(t, s, th.ID)); len(l) != 0 {
		for oid := range l {
			if oid == mainOID {
				t.Errorf("the forged record linked the base commit: %+v", l)
			}
		}
	}
}

// Many trailers (more than the cap) and hostile values: few warnings, none with a raw
// control or direction character, and nothing is linked.
func TestAttackManyTrailers(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	var b strings.Builder
	b.WriteString("fix\n\n")
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&b, "Yugao-Thread: th_\x1b[31m‮%05d\n", i)
	}
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	r.Commit(b.String())
	w := request(t, s, c)
	if len(w) == 0 || len(w) > 25 {
		t.Fatalf("%d warnings", len(w))
	}
	for _, x := range w {
		if strings.ContainsAny(x, "\x1b‮") {
			t.Fatalf("raw control character: %q", x)
		}
	}
	if got := oneThread(t, s, th.ID).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
}

// One commit names more threads than the per-thread cap allows commits: the cap holds.
func TestAttackLinkCap(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	for i := 0; i < review.MaxLinksPerThread+5; i++ {
		r.Write("f.txt", fmt.Sprintf("%d\n", i))
		r.Commit(fmt.Sprintf("fix %d\n\nYugao-Thread: %s", i, th.ID))
	}
	request(t, s, c)
	if n := len(oneThread(t, s, th.ID).FixCommits); n != review.MaxLinksPerThread {
		t.Errorf("links = %d, want %d", n, review.MaxLinksPerThread)
	}
}

// A trailer on a commit before the merge-base, or on a commit that was never in the range,
// is not linked.
func TestAttackTrailerOutsideRange(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Switch("main")
	r.Write("m.go", "m\n")
	r.Commit("on main\n\nYugao-Thread: " + th.ID)
	r.Switch("feat/x")
	r.Write("b.go", "b\n")
	r.Commit("plain")
	request(t, s, c)
	if got := oneThread(t, s, th.ID).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
}

// amend: the oid changes. A trailer link follows; if the trailer is dropped it goes; an
// explicit link is lost, and not lost again once the old commit is back in the range.
func TestAttackAmendAndComeBack(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	old := r.Commit("fix\n\nYugao-Thread: " + th.ID)
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{old}, ""); err != nil {
		t.Fatal(err)
	}
	// Both a trailer link and an explicit link to the same oid cannot exist: one row per
	// (thread, oid). Whichever came first stays.
	if l := oneThread(t, s, th.ID).FixCommits; len(l) != 1 {
		t.Fatalf("links = %+v", l)
	}
	r.Git("commit", "-q", "--amend", "-m", "fix without trailer")
	amended := r.Head()
	refresh(t, s, c)
	l := linkOIDs(oneThread(t, s, th.ID))
	if f, ok := l[old]; ok && f.Source == "trailer" {
		t.Errorf("a trailer link to a commit that left the range stayed: %+v", l)
	}
	if _, ok := l[amended]; ok {
		t.Errorf("a commit without a trailer was linked: %+v", l)
	}
	// Come back: the old commit is the head again.
	r.Git("reset", "-q", "--hard", old)
	refresh(t, s, c)
	for oid, f := range linkOIDs(oneThread(t, s, th.ID)) {
		if f.Lost {
			t.Errorf("%s is still lost after coming back: %+v", oid, f)
		}
	}
}

// Explicit link: lost on amend, found again on reset.
func TestAttackExplicitLostAndFound(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	old := r.Commit("fix")
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{old}, ""); err != nil {
		t.Fatal(err)
	}
	r.Git("commit", "-q", "--amend", "-m", "fix v2")
	refresh(t, s, c)
	if f := linkOIDs(oneThread(t, s, th.ID))[old]; !f.Lost || f.Source != "explicit" {
		t.Fatalf("not lost: %+v", f)
	}
	r.Git("reset", "-q", "--hard", old)
	refresh(t, s, c)
	if f := linkOIDs(oneThread(t, s, th.ID))[old]; f.Lost {
		t.Fatalf("still lost: %+v", f)
	}
}

// mark_addressed: the user may not; a commit of another change's range; duplicates make
// one link; a commit already linked to another thread is fine for this one.
func TestAttackMarkAddressedMore(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	fix := r.Commit("fix")
	if _, err := s.Review.MarkAddressed(ctx, user, th.ID, []string{fix}, ""); err == nil {
		t.Error("the user marked a thread addressed")
	}
	if got := oneThread(t, s, th.ID); got.State != "open" || len(got.FixCommits) != 0 {
		t.Errorf("changed: %+v", got)
	}
	// Another change's commit.
	r.Git("switch", "-q", "-c", "feat/y", "main")
	r.Write("y.go", "y\n")
	yc := r.Commit("y")
	r.Switch("feat/x")
	var ie *app.InputError
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{yc}, ""); !errors.As(err, &ie) || ie.Field != "commits" {
		t.Errorf("a commit of a branch that is not the change's: %v", err)
	}
	for _, bad := range []string{"-" + fix[:10], fix[:10] + "\n", " " + fix[:10], fix[:10] + "^", fix + "0"} {
		if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{bad}, ""); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	// A revision expression of 7+ hex characters that is also a branch name still has to be
	// an in-range commit.
	r.Git("branch", "abcdef0", "main")
	if _, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{"abcdef0"}, ""); err == nil {
		t.Error("a branch named like an oid took a commit outside the range")
	}
	got, err := s.Review.MarkAddressed(ctx, agent, th.ID, []string{fix, fix[:12], strings.ToUpper(fix)}, "done")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(oneThread(t, s, got.ID).FixCommits); n != 1 {
		t.Errorf("links = %d", n)
	}
	// Mark again with the same commit: still one link (an error for being addressed is fine).
	s.Review.MarkAddressed(ctx, agent, th.ID, []string{fix}, "")
	if n := len(oneThread(t, s, th.ID).FixCommits); n != 1 {
		t.Errorf("links after again = %d", n)
	}
	_ = c
}

// get_diff range thread: a thread of only the user's drafts is not visible to the agent,
// another change's thread is refused when the change is named.
func TestAttackDiffThreadVisibility(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	// A user's draft thread (after the hand-off, the user's new thread is a draft).
	draft, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: c.ID, Body: "draft", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	r.Commit("fix\n\nYugao-Thread: " + draft.ID)
	request(t, s, c)
	for _, who := range []actor.Actor{agent, mcp} {
		if _, err := s.Query.DiffRange(ctx, who, app.DiffInput{Range: app.RangeThread, Thread: draft.ID}); err == nil {
			t.Errorf("%s read the diff of a thread it cannot see", who)
		}
	}
	// The agent can't see links on it either.
	ths, err := s.Query.Threads(ctx, mcp, c.ID, app.ThreadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ths {
		if x.ID == draft.ID {
			t.Errorf("the agent lists the draft thread: %+v", x)
		}
	}
	// Another change.
	r.Git("switch", "-q", "-c", "feat/y", "main")
	r.Write("y.go", lines(5, nil))
	r.Commit("y")
	other, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/y", Title: "Y"})
	if err != nil {
		t.Fatal(err)
	}
	r.Switch("feat/x")
	if _, err := s.Query.DiffRange(ctx, user, app.DiffInput{Change: other.ID, Range: app.RangeThread, Thread: th.ID}); err == nil {
		t.Error("a thread of another change was read through this change")
	}
}

// since_review before the first hand-off: the whole diff with a note; after the history
// is rewritten so that the seen head is gone entirely (the object is pruned from the
// branch history but still exists): a note.
func TestAttackSinceReviewAncestry(t *testing.T) {
	t.Parallel()
	r, s, c, _ := setup60(t)
	seen := c.HeadOID
	r.Write("b.go", "b\n")
	r.Commit("more")
	request(t, s, c)
	// Rewrite: a sibling of the seen head, so that it exists but is not an ancestor.
	r.Git("reset", "-q", "--hard", "main")
	r.Write("a.go", lines(60, map[int]string{42: "changed 42", 43: "other"}))
	r.Commit("sibling")
	if _, err := s.Review.Refresh(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != r.OID("main") {
		t.Fatalf("diff = %+v, %v (seen %s)", d, err, seen)
	}
	if strings.ContainsAny(d.Note, "\x1b‮") {
		t.Errorf("note: %q", d.Note)
	}
}

// Before the agent was ever handed the change, since_review is the whole diff and says so.
func TestAttackSinceReviewNeverHandedOff(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.go", lines(10, nil))
	r.Commit("base")
	r.Feature("feat/x", "a.go", lines(10, map[int]string{3: "x"}))
	s := open(t, r.Dir)
	c := start(t, s)
	d, err := s.Query.DiffRange(ctx, mcp, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != c.BaseOID || len(d.Files) != 1 {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	if _, err := s.Query.DiffRange(ctx, mcp, app.DiffInput{Change: c.ID, Range: app.RangeSinceReview, Path: "nope.go"}); err != nil {
		// A path that is not in a "since" diff is not an error (only for all).
		t.Logf("path not in diff since review: %v", err)
	}
}

// Two services refresh, request a review and comment at the same time while the branch
// moves. Whatever interleaving: no thread is lost, and every thread that is not outdated
// points at the text it was made on.
func TestAttackRefreshConcurrent(t *testing.T) {
	t.Parallel()
	r, s1, c, th := setup60(t)
	s2 := open(t, r.Dir)
	content := lines(60, with(nil))
	made := []string{th.ID}
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		content = fmt.Sprintf("top %d\n", i) + content
		r.Write("a.go", content)
		r.Commit(fmt.Sprintf("top %d", i))
		var wg sync.WaitGroup
		start := make(chan struct{})
		run := func(f func()) {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; f() }()
		}
		run(func() { s1.Review.Refresh(ctx, agent, c.ID) })
		run(func() { s2.Review.Refresh(ctx, agent, c.ID) })
		run(func() { s2.Review.RequestReview(ctx, agent, c.ID, "x") })
		run(func() {
			// the line of "changed 42" as the file is now
			n := 0
			for j, l := range strings.Split(content, "\n") {
				if l == "changed 42" {
					n = j + 1
				}
			}
			nt, err := s1.Review.AddComment(ctx, agent, app.CommentInput{Change: c.ID, Body: fmt.Sprintf("c%d", i), Path: "a.go", Line: n})
			if err == nil {
				mu.Lock()
				made = append(made, nt.ID)
				mu.Unlock()
			}
		})
		close(start)
		wg.Wait()
	}
	for _, s := range []*Services{s1, s2} {
		if _, err := s.Review.Refresh(ctx, agent, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	ths, err := s1.Query.Threads(ctx, user, c.ID, app.ThreadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]readmodel.Thread{}
	for _, x := range ths {
		have[x.ID] = x
	}
	for _, id := range made {
		x, ok := have[id]
		if !ok {
			t.Errorf("thread %s was lost", id)
			continue
		}
		a := x.Anchor
		if a == nil || a.Outdated {
			continue
		}
		if a.Current == nil {
			t.Errorf("%s: not outdated and no current position: %+v", id, a)
			continue
		}
		was := fileLines(r, a.CommitOID, a.Path)[a.Line-1]
		now := fileLines(r, "feat/x", a.Current.Path)
		if a.Current.Line < 1 || a.Current.Line > len(now) || now[a.Current.Line-1] != was {
			t.Errorf("%s: pointed at %q on %s, now at line %d of head", id, was, a.CommitOID[:7], a.Current.Line)
		}
	}
}
