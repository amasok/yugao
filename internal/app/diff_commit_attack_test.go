package app

import (
	"context"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The diff since a thread on another person's pull request is not of fix commits: its files
// have no commit, and none is looked for.
func TestAttackTheirsSinceThreadHasNoCommit(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.git.touched = map[string]review.Commit{"b.go": {OID: w.head, Subject: "More"}, "c.go": {OID: w.head, Subject: "More"}}
	runs := w.git.touchedRuns
	mine := w.thread(t, "PRRT_mine")
	d, err := w.query.DiffRange(context.Background(), pubUser, DiffInput{Change: w.id, Range: RangeThread, Thread: mine.ID})
	if err != nil || len(d.Files) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if d.Files[0].Commit != nil || w.git.touchedRuns != runs {
		t.Errorf("commit %+v, %d runs", d.Files[0].Commit, w.git.touchedRuns-runs)
	}
}

// A moved file has its commit by its new path, also when asked for by the old one; the
// files kept for one path are not given for another.
func TestAttackDiffCommitByPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	seen := f.git.oid("feat/x")
	head := f.fix("move")
	moved := addedFile("new.go", 1)
	moved.OldPath, moved.Status = "old.go", anchor.Renamed
	f.git.setDiff(seen, head, moved, addedFile("other.go", 1))
	f.git.touched = map[string]review.Commit{"new.go": {OID: head, Subject: "move"}, "old.go": {OID: seen, Subject: "before"}}
	f.request(t)
	f.query.git = freshDiff{f.git} // git gives a new slice each time: DiffRange filters in it
	for _, path := range []string{"old.go", "new.go", "", "other.go", "old.go"} {
		d, err := f.query.DiffRange(ctx, pubMCP, DiffInput{Change: string(f.c.ID), Range: RangeSinceReview, Path: path})
		if err != nil || len(d.Files) == 0 {
			t.Fatalf("%q: %+v %v", path, d, err)
		}
		want := 1
		if path == "" {
			want = 2
		}
		if len(d.Files) != want {
			t.Errorf("%q: %d files", path, len(d.Files))
		}
		for _, file := range d.Files {
			switch {
			case file.Path == "new.go" && (file.Commit == nil || file.Commit.OID != head):
				t.Errorf("%q: the moved file's commit = %+v", path, file.Commit)
			case file.Path == "other.go" && file.Commit != nil:
				t.Errorf("%q: another file's commit = %+v", path, file.Commit)
			}
		}
	}
}

// Calls of both ranges at once each get their own: the whole change never has commits, and a
// caller writing into what it got changes nothing for the others.
func TestAttackDiffCommitConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefFix(t)
	seen := f.git.oid("feat/x")
	head := f.fix("two", string(f.th.ID))
	f.git.setDiff(seen, head, addedFile("b.go", 1))
	f.git.touched = map[string]review.Commit{"b.go": {OID: head, Subject: "two"}, "a.go": {OID: head, Subject: "two"}}
	f.request(t)
	f.query.git = freshDiff{f.git}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := []DiffInput{
				{Change: string(f.c.ID)},
				{Change: string(f.c.ID), Range: RangeSinceReview},
				{Range: RangeThread, Thread: string(f.th.ID)},
			}[i%3]
			d, err := f.query.DiffRange(ctx, pubMCP, in)
			if err != nil || len(d.Files) == 0 {
				t.Errorf("%+v: %+v %v", in, d, err)
				return
			}
			for _, file := range d.Files {
				if (file.Commit != nil) != (in.Range != "") || file.Commit != nil && file.Commit.Subject.String() != "two" {
					t.Errorf("%q: commit %+v", in.Range, file.Commit)
				}
				if file.Commit != nil {
					file.Commit.OID = "mine"
					file.Commit.Subject = ""
				}
			}
		}()
	}
	wg.Wait()
}
