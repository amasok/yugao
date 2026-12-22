package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The files of the diff since the last review and of a thread's fix commits have the commit
// that last changed them; the whole change's have none, and no git is run for them
// (openspec/changes/local-canvas design-review.md 4.1).
func TestDiffFilesHaveTheirCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	// Nothing was handed off since: the first hand-off is moved to the base, so that the
	// whole change and "since the last review" are of the same commits.
	seen := f.git.oid("feat/x")
	fix := f.fix("fix: the edge", string(f.th.ID))
	odd := "a\x1b[31m.go"
	f.git.setDiff(seen, fix, addedFile(odd, 1), addedFile("b.go", 1), addedFile("c.go", 1))
	f.git.touched = map[string]review.Commit{
		odd:    {OID: fix, Subject: "one\x1b[2J line\u202e\nand more"},
		"b.go": {OID: seen, Subject: strings.Repeat("長", 5000)},
	}
	f.request(t)
	commits := func(d readmodel.Diff) []*readmodel.FileCommit {
		t.Helper()
		if len(d.Files) != 3 {
			t.Fatalf("files = %+v", d.Files)
		}
		return []*readmodel.FileCommit{d.Files[0].Commit, d.Files[1].Commit, d.Files[2].Commit}
	}
	for _, in := range []DiffInput{
		{Change: string(f.c.ID), Range: RangeSinceReview},
		{Range: RangeThread, Thread: string(f.th.ID)},
	} {
		runs := f.git.touchedRuns
		for range 2 { // the second from the memo
			d, err := f.query.DiffRange(ctx, pubMCP, in)
			if err != nil {
				t.Fatal(err)
			}
			got := commits(d)
			// Found by the path itself, shown safe and on one line.
			if got[0] == nil || got[0].OID != fix || strings.ContainsAny(got[0].Subject.String(), "\x1b\n\u202e") ||
				!strings.HasPrefix(got[0].Subject.String(), "one") {
				t.Errorf("%s: the first file's commit = %+v", in.Range, got[0])
			}
			if got[1] == nil || len([]rune(got[1].Subject.String())) > 200 {
				t.Errorf("%s: the long subject is not cut", in.Range)
			}
			if got[2] != nil {
				t.Errorf("%s: a commit not read is given: %+v", in.Range, got[2])
			}
			got[0].OID = "changed by the caller"
		}
		if n := f.git.touchedRuns - runs; n != 1 {
			t.Errorf("%s: the commits were read %d times for two pages, want 1", in.Range, n)
		}
	}

	runs := f.git.touchedRuns
	d, err := f.query.DiffRange(ctx, pubMCP, DiffInput{Change: string(f.c.ID)})
	if err != nil || len(d.Files) == 0 || f.git.touchedRuns != runs {
		t.Fatalf("the whole change: %+v %v (%d runs)", d, err, f.git.touchedRuns-runs)
	}
	for _, file := range d.Files {
		if file.Commit != nil {
			t.Errorf("the whole change's %s has a commit", file.Path)
		}
	}
}

// The whole change and "since the last review" may be of the same commits: the files kept of
// one are not given for the other.
func TestDiffCommitNotKeptAcrossRanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	// The head handed off is gone from the history: the range is the whole change's.
	f.git.setBranch("feat/x", f.git.base)
	head := f.fix("rewritten")
	if _, err := f.review.Refresh(ctx, pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.git.touched = map[string]review.Commit{"a.go": {OID: head, Subject: "rewritten"}}
	for _, tc := range []struct {
		rng  string
		want bool
	}{{RangeAll, false}, {RangeSinceReview, true}, {RangeAll, false}} {
		d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: string(f.c.ID), Range: tc.rng})
		if err != nil || len(d.Files) != 1 || d.BaseOID != f.git.base {
			t.Fatalf("%s: %+v %v", tc.rng, d, err)
		}
		if got := d.Files[0].Commit != nil; got != tc.want {
			t.Errorf("%s: has a commit: %v, want %v", tc.rng, got, tc.want)
		}
	}
}

// cancelTouched is refGit whose LastTouched is given up with the caller's context.
type cancelTouched struct {
	*refGit
	cancel context.CancelFunc
}

func (g *cancelTouched) LastTouched(ctx context.Context, base, head string) (map[string]review.Commit, error) {
	if g.cancel != nil {
		g.cancel()
		return nil, ctx.Err()
	}
	return g.refGit.LastTouched(ctx, base, head)
}

// slowTouched is refGit whose LastTouched answers only when it is given up.
type slowTouched struct{ *refGit }

func (g slowTouched) LastTouched(ctx context.Context, _, _ string) (map[string]review.Commit, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(20 * time.Second):
		return nil, errors.New("not given up")
	}
}

// The commits too slow to read do not hold the diff back: it is given without them, and is
// not kept, so that the next reading has them (#273).
func TestDiffDoesNotWaitForItsCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	seen := f.git.oid("feat/x")
	head := f.fix("two")
	f.git.setDiff(seen, head, addedFile("b.go", 1))
	f.git.touched = map[string]review.Commit{"b.go": {OID: head, Subject: "two"}}
	f.request(t)
	in := DiffInput{Change: string(f.c.ID), Range: RangeSinceReview}

	q := &Query{deps: f.query.deps, diffs: &diffMemo{}, touchedWait: 50 * time.Millisecond}
	q.git = slowTouched{f.git}
	began := time.Now()
	d, err := q.DiffRange(ctx, pubUser, in)
	if err != nil || len(d.Files) != 1 || d.Files[0].Commit != nil {
		t.Fatalf("slow commits: %+v %v", d, err)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("the diff took %v", took)
	}
	q.git = f.git
	if d, err := q.DiffRange(ctx, pubUser, in); err != nil || d.Files[0].Commit == nil {
		t.Errorf("the diff without its commits was kept: %+v %v", d, err)
	}
	if touchedWaitMax < 2*time.Second || touchedWaitMax > 3*time.Second {
		t.Errorf("touchedWaitMax = %v", touchedWaitMax)
	}
}

// The diff is given without the commits when they do not read. A failure is kept with the
// diff (every page would fail again), but a caller that went away is no failure.
func TestDiffWithoutItsCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	seen := f.git.oid("feat/x")
	head := f.fix("two")
	f.git.setDiff(seen, head, addedFile("b.go", 1))
	f.request(t)
	in := DiffInput{Change: string(f.c.ID), Range: RangeSinceReview}
	want := map[string]review.Commit{"b.go": {OID: head, Subject: "two"}}

	g := &cancelTouched{refGit: f.git}
	q := &Query{deps: f.query.deps, diffs: &diffMemo{}}
	q.git = g
	f.git.touched = want
	gone, cancel := context.WithCancel(ctx)
	g.cancel = cancel
	all := func(anchor.File) bool { return true }
	if files, err := q.rangeFiles(gone, RangeSinceReview, seen, head, "", all); err != nil || len(files) != 1 {
		t.Fatalf("a caller gone: %+v %v", files, err)
	}
	g.cancel = nil
	if files, err := q.rangeFiles(ctx, RangeSinceReview, seen, head, "", all); err != nil || files[0].Commit == nil {
		t.Errorf("the diff of the caller gone was kept: %+v %v", files, err)
	}

	f.git.touched, f.git.touchedErr = nil, errors.New("git failed")
	for range 2 {
		d, err := f.query.DiffRange(ctx, pubUser, in)
		if err != nil || len(d.Files) != 1 || d.Files[0].Commit != nil {
			t.Fatalf("since review: %+v %v", d, err)
		}
	}
	if f.git.touchedRuns != 2 { // (one above)
		t.Errorf("the commits were read %d times", f.git.touchedRuns)
	}
}
