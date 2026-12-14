package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// The fix commits of a change's threads (design.md 3 章: the trailers, mark_addressed, the
// range thread's diff) and the diff since the last review, on refGit and the real store.
// Where a thread's line moves on a new head is tested in wire, through the real git.

// spec: trailer で結ぶ
func TestTrailerLinksFixCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	before := f.git.oid("feat/x")
	fix := f.fix("fix: the edge", string(f.th.ID))
	f.git.setDiff(before, fix, addedFile("edge.go", 1))
	if w := f.request(t); len(w) != 0 {
		t.Fatalf("warnings = %q", w)
	}
	got := f.thread(t, string(f.th.ID)).FixCommits
	if len(got) != 1 || got[0].OID != fix || got[0].Source != "trailer" || got[0].Lost || got[0].Subject != "fix: the edge" {
		t.Fatalf("fix commits = %+v", got)
	}
	// The agent sees them too (list_threads and wait_for_review).
	ths, err := f.query.Threads(ctx, pubMCP, string(f.c.ID), ThreadFilter{})
	if err != nil || len(ths) != 1 || len(ths[0].FixCommits) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	// Only that commit's diff with the range thread.
	d, err := f.query.DiffRange(ctx, pubMCP, DiffInput{Range: RangeThread, Thread: string(f.th.ID)})
	if err != nil || len(d.Files) != 1 || d.Files[0].Path != "edge.go" || d.BaseOID != before || d.HeadOID != fix {
		t.Fatalf("thread diff = %+v, %v", d, err)
	}
}

// design.md 3.3: a thread's fix commits are one diff, from the first parent of the oldest
// to the newest, with a note of the other commits in between (their changes are in it).
func TestThreadDiffIsOneFromFirstParentToLast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	before := f.git.oid("feat/x")
	fix1 := f.fix("fix: one", string(f.th.ID))
	f.fix("other")
	fix2 := f.fix("fix: two", string(f.th.ID))
	f.fix("after")
	f.git.setDiff(before, fix2, changed42())
	f.request(t)
	for _, by := range []actor.Actor{pubUser, pubMCP} {
		d, err := f.query.DiffRange(ctx, by, DiffInput{Range: RangeThread, Thread: string(f.th.ID)})
		if err != nil {
			t.Fatal(err)
		}
		if d.BaseOID != before || d.HeadOID != fix2 || len(d.Files) != 1 || !strings.Contains(d.Note.String(), "ほかのコミット 1 個") ||
			strings.Join(d.FixCommits, ",") != fix1+","+fix2 {
			t.Fatalf("thread diff = %+v (fix1 %s)", d, fix1)
		}
	}
	// Only the path asked: the range is kept.
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Range: RangeThread, Thread: string(f.th.ID), Path: "nope.go"})
	if err != nil || len(d.Files) != 0 || d.HeadOID != fix2 || d.BaseOID != before {
		t.Errorf("thread diff of another path = %+v, %v", d, err)
	}
}

// main merged into the branch between two fix commits: the merge-base moves past main's
// commits, but their changes are in the one diff, and the note says a merge is in it.
func TestThreadDiffWithMainMergedBetween(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	fix1 := f.fix("fix: one", string(f.th.ID))
	f.git.mainMoves("main work")
	merge := f.git.merge("feat/x", "main", "merge main")
	fix2 := f.fix("fix: two", string(f.th.ID))
	parent := f.git.parentOf(fix1)
	f.git.setDiff(parent, fix2, changed42(), addedFile("b.go", 1))
	f.request(t)
	d := f.threadDiff(t, string(f.th.ID))
	if d.BaseOID != parent || d.HeadOID != fix2 || len(d.Files) != 2 ||
		!strings.Contains(d.Note.String(), "マージ ("+review.Short(merge)+")") || strings.Contains(d.Note.String(), "ほかのコミット") {
		t.Fatalf("thread diff = %+v", d)
	}
}

// Fix commits on two lines merged later: the oldest is not an ancestor of the newest, so
// the diff goes on to the change's head (which has both), with a note.
func TestThreadDiffOfFixCommitsOnTwoLines(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	fork := f.git.oid("feat/x")
	f.git.setBranch("side", fork)
	sideFix := f.git.commit("side", "fix: side", string(f.th.ID))
	mainFix := f.fix("fix: main line", string(f.th.ID))
	head := f.git.merge("feat/x", "side", "merge side")
	f.request(t)
	d := f.threadDiff(t, string(f.th.ID))
	if d.BaseOID != fork || d.HeadOID != head || len(d.FixCommits) != 2 || !strings.Contains(d.Note.String(), "一本の線の上にない") {
		t.Fatalf("thread diff = %+v (side %s, main %s)", d, sideFix, mainFix)
	}
}

// The path filter of the range thread keeps the diff's range.
func TestThreadDiffPathKeepsRange(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	fix := f.fix("fix: one", string(f.th.ID))
	f.request(t)
	d, err := f.query.DiffRange(context.Background(), pubUser, DiffInput{Range: RangeThread, Thread: string(f.th.ID), Path: "nope.go"})
	if err != nil || len(d.Files) != 0 || d.HeadOID != fix {
		t.Errorf("thread diff of another path = %+v, %v", d, err)
	}
}

// linkedBy is who linked the fix commit oid to thread threadID (from the store).
func (f *refFix) linkedBy(t *testing.T, threadID, oid string) actor.Actor {
	t.Helper()
	var by actor.Actor
	err := f.st.View(context.Background(), func(tx *store.Tx) error {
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

// A trailer link is the agent's who wrote the commit, not the user's whose refresh read
// it: the agent that last wrote on the thread, else on the change.
func TestTrailerLinkedByTheAgent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	other, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: string(f.c.ID), Body: "全体", Path: "a.go", Line: 42})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.TakeBack(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Reply(ctx, pubMCP, string(f.th.ID), "直します"); err != nil {
		t.Fatal(err)
	}
	fix := f.fix("fix: the edge", string(f.th.ID))
	fix2 := f.fix("fix: the other", string(other.ID))
	if _, err := f.review.Refresh(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	if got := f.linkedBy(t, string(f.th.ID), fix); got != pubMCP {
		t.Errorf("linked_by of the thread the agent wrote on = %q, want %q", got, pubMCP)
	}
	if got := f.linkedBy(t, string(other.ID), fix2); got != pubMCP {
		t.Errorf("linked_by of the thread no agent wrote on = %q, want %q (the change's)", got, pubMCP)
	}
}

// With no agent's comment, a trailer link is the agent's that started the change; an
// agent's own call links as itself.
func TestTrailerLinkedByWithoutAgentComments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	fix := f.fix("fix: the edge", string(f.th.ID))
	if _, err := f.review.Refresh(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	if got := f.linkedBy(t, string(f.th.ID), fix); got != pubAgent {
		t.Errorf("linked_by = %q, want the change's starter %q", got, pubAgent)
	}
	fix2 := f.fix("fix: more", string(f.th.ID))
	if _, err := f.review.Refresh(ctx, pubMCP, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	if got := f.linkedBy(t, string(f.th.ID), fix2); got != pubMCP {
		t.Errorf("linked_by of the agent's refresh = %q, want %q", got, pubMCP)
	}
}

// spec: rebase で oid が変わる
func TestRebaseRelinksTrailerAndLosesExplicit(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	before := f.git.oid("feat/x")
	byTrailer := f.fix("fix 50", string(f.th.ID))
	explicit := f.fix("fix 55")
	if _, err := f.review.MarkAddressed(context.Background(), pubAgent, string(f.th.ID), []string{explicit[:10]}, ""); err != nil {
		t.Fatal(err)
	}
	if links := f.thread(t, string(f.th.ID)).FixCommits; len(links) != 2 {
		t.Fatalf("links = %+v", links)
	}
	// Squash the two into one commit that keeps the trailer: both oids are gone.
	f.git.setBranch("feat/x", before)
	squashed := f.fix("fix 50 and 55", string(f.th.ID))
	f.git.setDiff(before, squashed, changed42())
	f.request(t)
	got := f.links(t, string(f.th.ID))
	if l, ok := got[squashed]; !ok || l.Source != "trailer" || l.Lost {
		t.Errorf("the trailer link did not move: %+v", got)
	}
	if _, ok := got[byTrailer]; ok {
		t.Errorf("the old trailer link stayed: %+v", got)
	}
	if l, ok := got[explicit]; !ok || l.Source != "explicit" || !l.Lost || l.Subject != "fix 55" {
		t.Errorf("the explicit link is not lost: %+v", got)
	}
	if d := f.threadDiff(t, string(f.th.ID)); len(d.Files) != 1 || d.HeadOID != squashed || !strings.Contains(d.Note.String(), "1 個") {
		t.Fatalf("thread diff = %+v", d)
	}
}

// Trailer values that are not to be linked: warned of, never linked.
func TestTrailerFakeValues(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	_, oth := f.otherChange(t)
	f.fix("fix", string(oth.ID), "th_NOTANID", "th_00000000000000000000000000", "\x1b[31mred‮")
	// A merge with a trailer.
	parent := f.git.parentOf(f.git.oid("feat/x"))
	f.git.setBranch("side", parent)
	f.git.commit("side", "side")
	f.git.merge("feat/x", "side", "merge side", string(f.th.ID))
	warnings := f.request(t)
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{string(oth.ID), "th_NOTANID", "th_00000000000000000000000000", "merge"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning of %s: %q", want, warnings)
		}
	}
	if strings.ContainsAny(joined, "\x1b‮") {
		t.Errorf("a warning carries a control character: %q", joined)
	}
	if got := f.thread(t, string(f.th.ID)).FixCommits; len(got) != 0 {
		t.Errorf("linked: %+v", got)
	}
	if got := f.thread(t, string(oth.ID)).FixCommits; len(got) != 0 {
		t.Errorf("another change's thread got a link: %+v", got)
	}
}

// When there are too many trailers to read them all, a trailer link whose commit is still
// in the range stays (it may be past the cut), though this reading did not see it.
func TestTooManyTrailersKeepLinks(t *testing.T) {
	t.Parallel()
	f := newRefFix(t)
	fix := f.fix("fix 50", string(f.th.ID))
	f.refresh(t)
	// A side branch with an older commit naming 6000 threads, merged in: the log reads it
	// before the fix.
	f.git.setBranch("side", f.git.parentOf(fix))
	var many []string
	for i := range 6000 {
		many = append(many, "th_"+strings.Repeat("0", 21)+string(rune('A'+i%26))+"0000")
	}
	side := f.git.commit("side", "many", many...)
	f.git.madeFirst(side)
	f.git.merge("feat/x", "side", "merge side")
	f.refresh(t)
	if got := f.thread(t, string(f.th.ID)).FixCommits; len(got) != 1 || got[0].OID != fix {
		t.Fatalf("the link went: %+v", got)
	}
}

func TestMarkAddressedCommitRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	fix := f.fix("fix")
	f.git.setBranch("side", f.git.parentOf(fix))
	f.git.commit("side", "side")
	merge := f.git.merge("feat/x", "side", "merge side")
	f.refresh(t)
	for _, tc := range []struct {
		name    string
		commits []string
	}{
		{"outside the range", []string{f.git.base}},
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
			_, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), tc.commits, "")
			var ie *InputError
			if !errors.As(err, &ie) || ie.Field != "commits" {
				t.Fatalf("err = %v", err)
			}
			if got := f.thread(t, string(f.th.ID)); got.State != "open" || len(got.FixCommits) != 0 {
				t.Errorf("changed: %+v", got)
			}
		})
	}
	if _, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), nil, ""); err == nil {
		t.Error("addressed with nothing")
	}
	got, err := f.review.MarkAddressed(ctx, pubAgent, string(f.th.ID), []string{strings.ToUpper(fix[:8]), fix}, "")
	if err != nil || got.State != review.ThreadAddressed {
		t.Fatalf("mark = %+v, %v", got, err)
	}
	if fc := f.thread(t, string(f.th.ID)).FixCommits; len(fc) != 1 || fc[0].OID != fix || fc[0].Source != "explicit" {
		t.Errorf("fix commits = %+v", fc)
	}
}

// spec: 2 ラウンド目のレビュー (前回から)
func TestDiffSinceReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	seen := f.git.oid("feat/x")
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview})
	if err != nil || d.Note != "" || len(d.Files) != 0 {
		t.Fatalf("nothing since the hand-off: %+v, %v", d, err)
	}
	f.fix("one")
	head := f.fix("two")
	f.git.setDiff(seen, head, addedFile("b.go", 1), addedFile("c.go", 1))
	f.request(t)
	d, err = f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview})
	if err != nil || d.Note != "" || d.BaseOID != seen || len(d.Files) != 2 || d.Files[0].Path != "b.go" || d.Files[1].Path != "c.go" {
		t.Fatalf("since review: %+v, %v", d, err)
	}
	// The history is rewritten: the head seen is not in it, so the whole diff, with a note.
	f.git.setBranch("feat/x", f.git.base)
	f.fix("rewritten")
	if _, err := f.review.Refresh(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	d, err = f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview})
	if err != nil || d.Note == "" || d.BaseOID != f.git.base || len(d.Files) != 1 {
		t.Fatalf("after a rewrite: %+v, %v", d, err)
	}
}

func TestDiffRangeRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	for _, in := range []DiffInput{
		{Change: string(f.c.ID), Range: "everything"},
		{Change: string(f.c.ID), Thread: string(f.th.ID)},
		{Change: string(f.c.ID), Range: RangeThread},
	} {
		var ie *InputError
		if _, err := f.query.DiffRange(ctx, pubUser, in); !errors.As(err, &ie) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Range: RangeThread, Thread: string(f.th.ID)})
	if err != nil || len(d.Files) != 0 || d.Note == "" {
		t.Errorf("no fix commits: %+v, %v", d, err)
	}
}
