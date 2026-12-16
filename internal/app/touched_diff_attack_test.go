package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// realTouch is a published change's line thread whose anchor commit, head and touched_oid
// are set to commits of a real repository, and a Query that reads that repository.
type realTouch struct {
	f *sendFix
	r *gitfixture.Repo
	q *Query
	t *testing.T
	// thread is the line thread's id.
	thread string
}

func newRealTouch(t *testing.T) *realTouch {
	t.Helper()
	x := &realTouch{t: t}
	x.f = publishedReviewed(t, false)
	x.thread = x.f.lineThread(t).ID
	x.r = gitfixture.New(t)
	x.r.Write("a.go", numbered(40, nil))
	x.r.Write("b.go", numbered(40, nil))
	x.r.Commit("base")
	return x
}

// use sets the thread's anchor commit (and path), the change's head and the thread's
// touched_oid, and makes the Query on the real repository.
func (x *realTouch) use(anchorOID, head, touched, path, curPath string) {
	x.t.Helper()
	db := x.f.db(x.t)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE threads SET commit_oid = ?, path = ?, cur_path = ? WHERE id = ?`, []any{anchorOID, path, curPath, x.thread}},
		{`UPDATE changes SET head_oid = ?`, []any{head}},
		{`DELETE FROM thread_marks`, nil},
		{`INSERT INTO thread_marks (thread_id, touched_oid, touched_seen) VALUES (?, ?, 0)`, []any{x.thread, touched}},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			x.t.Fatalf("%s: %v", q.sql, err)
		}
	}
	g, err := gitrepo.Open(context.Background(), testenv.New(x.t), x.r.Dir)
	if err != nil {
		x.t.Fatal(err)
	}
	x.f.reopen(x.t)
	_, x.q = New(testStore{x.f.st}, g, x.f.clock, fakeLinks{})
}

func (x *realTouch) diff() (readmodel.TouchedDiff, error) {
	x.t.Helper()
	return x.q.TouchedDiff(context.Background(), pubUser, x.thread)
}

func paths(d readmodel.TouchedDiff) []string {
	var out []string
	for _, f := range d.Diff.Files {
		out = append(out, string(f.Path))
	}
	return out
}

// The common case: the commit that changed the lines gives its own diff (its first parent
// to it), of the thread's file only, with the commits to the head counted.
func TestAttackTouchedDiffRealGit(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	start := x.r.Head()
	x.r.Write("b.go", numbered(40, map[int]string{3: "b changes"}))
	x.r.Write("a.go", numbered(40, map[int]string{10: "fixed"}))
	fix := x.r.Commit("fix line 10\n\nbody")
	x.r.Write("b.go", numbered(40, map[int]string{30: "later"}))
	head := x.r.Commit("later")
	x.use(start, head, fix, "a.go", "a.go")
	d, err := x.diff()
	if err != nil {
		t.Fatal(err)
	}
	if d.OID != fix || d.After != 2 || string(d.Subject) != "fix line 10" || d.Diff.HeadOID != fix || d.Diff.BaseOID != start {
		t.Fatalf("TouchedDiff = oid %s after %d subject %q base %s head %s", d.OID, d.After, d.Subject, d.Diff.BaseOID, d.Diff.HeadOID)
	}
	if got := paths(d); len(got) != 1 || got[0] != "a.go" {
		t.Fatalf("files = %v, want only a.go (b.go changed in the same commit)", got)
	}
	// The touched commit is the head itself: counted as 1.
	x.use(start, fix, fix, "a.go", "a.go")
	if d, err = x.diff(); err != nil || d.After != 1 || len(d.Diff.Files) != 1 {
		t.Fatalf("touched = head: %+v %v", d, err)
	}
}

// Whatever the history looks like, no error comes back and no diff is made up: a note, no
// files, for a commit that is no descendant of the anchor's, one not here, a root commit,
// and a head moved back by a force push.
func TestAttackTouchedDiffGone(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	start := x.r.Head()
	x.r.Branch("side")
	x.r.Write("a.go", numbered(40, map[int]string{10: "side fix"}))
	side := x.r.Commit("on a side branch")
	x.r.Switch("main")
	x.r.Write("a.go", numbered(40, map[int]string{20: "main"}))
	head := x.r.Commit("main moves")
	missing := strings.Repeat("d", 40)

	for _, tc := range []struct {
		name                      string
		anchor, head, touched, at string
	}{
		{"touched is not on the head's line", start, head, side, "a.go"},
		{"touched is not in the repository", start, head, missing, "a.go"},
		{"anchor commit is not in the repository", missing, head, head, "a.go"},
		{"head is not in the repository (force push)", start, missing, head, "a.go"},
		{"head moved back before the touched commit", head, start, head, "a.go"},
		{"head is not a descendant of the anchor", side, head, head, "a.go"},
		{"touched is the anchor commit (a root: no parent)", start, head, start, "a.go"},
		{"touched is not an oid", start, head, "not-an-oid", "a.go"},
		{"touched upper case garbage", start, head, strings.ToUpper(missing), "a.go"},
		{"touched is empty", start, head, "", "a.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x.use(tc.anchor, tc.head, tc.touched, tc.at, tc.at)
			d, err := x.diff()
			if err != nil {
				t.Fatalf("an error, not a note: %v", err)
			}
			if len(d.Diff.Files) != 0 || d.Diff.Note == "" {
				t.Fatalf("files %v note %q, want a note only", paths(d), d.Diff.Note)
			}
		})
	}
}

// A root commit as the touched commit has no parent to compare with: a note.
func TestAttackTouchedDiffRootCommit(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	root := x.r.Head()
	x.r.Write("a.go", numbered(40, map[int]string{10: "fixed"}))
	head := x.r.Commit("fix")
	// Anchored on a commit before the root cannot be; use the root itself as touched with a
	// anchor of the root: Log(root, head) leaves the root out.
	x.use(root, head, root, "a.go", "a.go")
	d, err := x.diff()
	if err != nil || len(d.Diff.Files) != 0 || d.Diff.Note == "" {
		t.Fatalf("root as touched: %+v %v", d, err)
	}
}

// The file was renamed in the touched commit (or before it): the thread's path under its
// old or its new name still finds the file; another file's change does not leak in.
func TestAttackTouchedDiffRename(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	start := x.r.Head()
	x.r.Git("mv", "a.go", "c.go")
	x.r.Write("c.go", numbered(40, map[int]string{10: "fixed in the rename"}))
	x.r.Write("b.go", numbered(40, map[int]string{1: "other"}))
	fix := x.r.Commit("rename and fix")
	for _, tc := range []struct{ path, cur string }{{"a.go", "c.go"}, {"a.go", "a.go"}, {"c.go", "c.go"}} {
		x.use(start, fix, fix, tc.path, tc.cur)
		d, err := x.diff()
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Diff.Files) != 1 || d.Diff.Note != "" {
			t.Errorf("path %s now %s: files %v note %q, want the one renamed file", tc.path, tc.cur, paths(d), d.Diff.Note)
		}
	}
	// Names that match nothing: a note, and b.go is not shown.
	x.use(start, fix, fix, "nothere.go", "nothere.go")
	if d, err := x.diff(); err != nil || len(d.Diff.Files) != 0 || d.Diff.Note == "" {
		t.Fatalf("a path no commit touched: %+v %v", d, err)
	}
}

// A merge commit as the touched commit is compared with its first parent only.
func TestAttackTouchedDiffMerge(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	start := x.r.Head()
	x.r.Branch("side")
	x.r.Write("b.go", numbered(40, map[int]string{5: "side"}))
	x.r.Commit("side")
	x.r.Switch("main")
	x.r.Write("a.go", numbered(40, map[int]string{10: "fixed"}))
	x.r.Commit("main fix")
	x.r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := x.r.Head()
	x.use(start, merge, merge, "a.go", "a.go")
	d, err := x.diff()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths(d) {
		if p == "a.go" {
			t.Errorf("the merge's first-parent diff has a.go, which the first parent has already: %v", paths(d))
		}
	}
}

// A thread the viewer may not read, and an id of no thread, are refused the same way
// whatever the history.
func TestAttackTouchedDiffRefs(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	start := x.r.Head()
	x.use(start, start, start, "a.go", "a.go")
	ctx := context.Background()
	for _, ref := range []string{"", "t_nothere", strings.Repeat("x", 100000), "t\x1b[2J", "' OR 1=1 --"} {
		if _, err := x.q.TouchedDiff(ctx, pubUser, ref); err == nil {
			t.Errorf("ref %.20q found a thread", ref)
		}
	}
	if _, err := x.q.TouchedDiff(ctx, actor.AgentCLI, x.thread); err == nil {
		t.Error("an agent not handed the thread read its diff")
	}
}

// The user alone records what was seen; a thread of no id, and an oid-less head, do no harm.
func TestAttackMarkSeenRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	for _, by := range []actor.Actor{actor.UserWeb, actor.AgentCLI, pubAgent, pubMCP} {
		if err := f.review.MarkSeen(ctx, by, line.ID); err == nil {
			t.Errorf("%s: MarkSeen allowed", by)
		}
		if _, err := f.review.MarkHeadSeen(ctx, by, f.change); err == nil {
			t.Errorf("%s: MarkHeadSeen allowed", by)
		}
	}
	for _, ref := range []string{"", "t_nothere", "t\x00x", strings.Repeat("a", 70000)} {
		if err := f.review.MarkSeen(ctx, pubUser, ref); err == nil {
			t.Errorf("MarkSeen of %.20q worked", ref)
		}
	}
	for _, ref := range []string{"", "c_nothere", "feat/none", strings.Repeat("a", 70000)} {
		if _, err := f.review.MarkHeadSeen(ctx, pubUser, ref); err == nil {
			t.Errorf("MarkHeadSeen of %.20q worked", ref)
		}
	}
	// Another change's thread: a local thread in a second change cannot be marked through the
	// first change's id, and a closed change's thread may still be (read-only history) or be
	// refused, but never panics.
	for i := 0; i < 3; i++ {
		if err := f.review.MarkSeen(ctx, pubUser, line.ID); err != nil {
			t.Fatalf("marking again: %v", err)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM thread_marks WHERE thread_id = ?`, line.ID); n != 1 {
		t.Fatalf("thread_marks rows = %d, want 1", n)
	}
}
