package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The environment the fixtures' git runs with, for this test binary (gitfixture.Env
// stops a test without it).
var _ = func() bool {
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
	return true
}()

// numbered is a file of n lines "line k", with the lines in changed replaced.
func numbered(n int, changed map[int]string) string {
	var b strings.Builder
	for k := 1; k <= n; k++ {
		if s, ok := changed[k]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "line %d", k)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

type touchRepo struct {
	r   *gitfixture.Repo
	git *gitrepo.Repo
}

func newTouchRepo(t *testing.T) *touchRepo {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", numbered(40, nil))
	r.Write("b.go", numbered(40, nil))
	r.Commit("base")
	g, err := gitrepo.Open(context.Background(), testenv.New(t), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return &touchRepo{r: r, git: g}
}

func (x *touchRepo) scan(t *testing.T, line int, checked, head string, start string) (touchResult, bool) {
	t.Helper()
	a := anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: line, Line: line, CommitOID: start}
	got, err := scanTouched(context.Background(), x.git, map[string]touchTarget{"x": {anchor: a, checked: checked}}, head)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := got["x"]
	return r, ok
}

// Against real git: the commit that changed the lines is found, one that did not is not,
// whatever its place in the history.
func TestAttackTouchedRealGit(t *testing.T) {
	t.Parallel()
	x := newTouchRepo(t)
	start := x.r.Head()
	x.r.Write("a.go", numbered(40, map[int]string{20: "other"}))
	far := x.r.Commit("far from the thread")
	x.r.Write("b.go", numbered(40, map[int]string{10: "other file"}))
	other := x.r.Commit("another file")
	x.r.Write("a.go", numbered(40, map[int]string{20: "other", 10: "fixed"}))
	fix := x.r.Commit("fix line 10")
	x.r.Write("a.go", numbered(40, map[int]string{20: "other", 10: "fixed", 30: "later"}))
	later := x.r.Commit("far again")

	if r, ok := x.scan(t, 10, "", later, start); !ok || r.touched != fix || r.checked != later {
		t.Errorf("fix in the middle: %+v %v, want touched %s", r, ok, fix)
	}
	if r, ok := x.scan(t, 5, "", later, start); !ok || r.touched != "" || r.checked != later {
		t.Errorf("a line nobody changed: %+v %v", r, ok)
	}
	if r, ok := x.scan(t, 20, "", later, start); !ok || r.touched != far {
		t.Errorf("line 20: %+v, want %s", r, far)
	}
	// Checked up to the commit before the fix: only the fix and what follows is walked.
	if r, ok := x.scan(t, 20, other, later, start); !ok || r.touched != "" {
		t.Errorf("walk from checked found an old commit: %+v", r)
	}
	if r, ok := x.scan(t, 10, other, later, start); !ok || r.touched != fix {
		t.Errorf("walk from checked: %+v", r)
	}
	// Up to date: nothing to do.
	if _, ok := x.scan(t, 10, later, later, start); ok {
		t.Error("a thread checked up to the head was walked again")
	}
	// A line that moves down by an insert above it, then is changed.
	x.r.Write("a.go", "new top\nnew top 2\n"+numbered(40, map[int]string{20: "other", 10: "fixed", 30: "later"}))
	moved := x.r.Commit("insert above")
	if r, ok := x.scan(t, 10, later, moved, start); !ok || r.touched != "" {
		t.Errorf("a line only moved: %+v", r)
	}
	x.r.Write("a.go", "new top\nnew top 2\n"+numbered(40, map[int]string{20: "other", 10: "fixed again", 30: "later"}))
	fix2 := x.r.Commit("fix the moved line")
	if r, ok := x.scan(t, 10, later, fix2, start); !ok || r.touched != fix2 {
		t.Errorf("the moved line fixed: %+v, want %s", r, fix2)
	}
}

// The file is renamed, then its lines changed; later deleted.
func TestAttackTouchedRenameAndDelete(t *testing.T) {
	t.Parallel()
	x := newTouchRepo(t)
	start := x.r.Head()
	x.r.Git("mv", "a.go", "c.go")
	x.r.Commit("rename")
	x.r.Write("c.go", numbered(40, map[int]string{10: "third"}))
	fix := x.r.Commit("fix after rename")
	if r, ok := x.scan(t, 10, "", fix, start); !ok || r.touched != fix {
		t.Errorf("after a rename: %+v, want %s", r, fix)
	}
	x.r.Git("rm", "-q", "c.go")
	del := x.r.Commit("delete")
	if r, ok := x.scan(t, 10, fix, del, start); !ok || r.touched != del {
		t.Errorf("after a delete: %+v, want %s", r, del)
	}
}

// The thread's lines were fixed (and checked), then lines were inserted above them, and
// then they were fixed again: the second fix is found (design-review.md 3.2: "見たあとの
// 2 回目の修正も出る"). Once the lines are touched, the next check follows them from the
// commit checked last, so the shift of the commit between must count.
func TestAttackTouchedSecondFixAfterShift(t *testing.T) {
	t.Parallel()
	x := newTouchRepo(t)
	start := x.r.Head()
	x.r.Write("a.go", numbered(40, map[int]string{10: "fix 1"}))
	fix1 := x.r.Commit("fix 1")
	x.r.Write("a.go", "top 1\ntop 2\ntop 3\n"+numbered(40, map[int]string{10: "fix 1"}))
	shift := x.r.Commit("insert above")
	r1, ok := x.scan(t, 10, "", shift, start)
	if !ok || r1.touched != fix1 || r1.checked != shift {
		t.Fatalf("first check: %+v", r1)
	}
	x.r.Write("a.go", "top 1\ntop 2\ntop 3\n"+numbered(40, map[int]string{10: "fix 2"}))
	fix2 := x.r.Commit("fix 2")
	if r2, ok := x.scan(t, 10, r1.checked, fix2, start); !ok || r2.touched != fix2 {
		t.Errorf("second check: %+v, want touched %s (the lines are 13 now)", r2, fix2)
	}
}

// A history rewritten: the thread's commit is not an ancestor of the head any more (it is
// still in the object store, then gone). No fix is made up; checked moves on only while
// the start is here.
func TestAttackTouchedRebased(t *testing.T) {
	t.Parallel()
	x := newTouchRepo(t)
	x.r.Branch("feat")
	x.r.Write("a.go", numbered(40, map[int]string{10: "mine"}))
	old := x.r.Commit("the thread's commit")
	x.r.Git("commit", "-q", "--amend", "-m", "rewritten")
	x.r.Write("a.go", numbered(40, map[int]string{10: "mine again"}))
	head := x.r.Commit("fix line 10")
	if ok, _ := x.git.IsAncestor(context.Background(), old, head); ok {
		t.Fatal("not rewritten")
	}
	r, ok := x.scan(t, 10, "", head, old)
	if ok && r.touched != "" {
		t.Errorf("a commit that is no ancestor produced a fix: %+v", r)
	}
	// Gone from the store: nothing at all.
	x.r.Git("reflog", "expire", "--expire=now", "--all")
	x.r.Git("gc", "-q", "--prune=now")
	if r, ok := x.scan(t, 10, "", head, old); ok {
		t.Errorf("a missing commit was checked: %+v", r)
	}
	// A checked commit that was rewritten away does not make the thread walk from nothing.
	if r, ok := x.scan(t, 10, strings.Repeat("e", 40), head, x.r.OID("main")); ok && r.touched != "" {
		t.Errorf("a missing checked_oid: %+v", r)
	}
}

// 51 and more commits: the first check walks 50 and leaves checked on the 50th; the next
// continues from there, so that a fix in either part is found once and none is skipped.
func TestAttackTouched51RealCommits(t *testing.T) {
	t.Parallel()
	x := newTouchRepo(t)
	start := x.r.Head()
	var oids []string
	for i := 1; i <= 60; i++ {
		switch i {
		case 3, 55:
			x.r.Write("a.go", numbered(40, map[int]string{10: fmt.Sprint("fix ", i)}))
		default:
			x.r.Write("b.go", numbered(40, map[int]string{1: fmt.Sprint("n ", i)}))
		}
		oids = append(oids, x.r.Commit(fmt.Sprint("c", i)))
	}
	head := oids[59]
	r, ok := x.scan(t, 10, "", head, start)
	if !ok || r.touched != oids[2] || r.checked != oids[49] {
		t.Fatalf("first check: %+v (want touched %s checked %s)", r, oids[2], oids[49])
	}
	r2, ok := x.scan(t, 10, r.checked, head, start)
	if !ok || r2.touched != oids[54] || r2.checked != head {
		t.Fatalf("second check: %+v (want touched %s)", r2, oids[54])
	}
	// Exactly 50 and 51 commits.
	if r, ok := x.scan(t, 10, "", oids[49], start); !ok || r.checked != oids[49] || r.touched != oids[2] {
		t.Errorf("exactly 50: %+v", r)
	}
	if r, ok := x.scan(t, 10, "", oids[50], start); !ok || r.checked != oids[49] {
		t.Errorf("51: %+v", r)
	}
}
