package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the diff DiffRange keeps (#157 段 b): what is kept is never given for another
// head, path or change.

// freshDiff is refGit giving a new slice of files each time, as git does (DiffRange keeps
// the files it wants in the slice it got).
type freshDiff struct{ *refGit }

func (g freshDiff) Diff(ctx context.Context, from, to string) ([]anchor.File, error) {
	d, err := g.refGit.Diff(ctx, from, to)
	return append([]anchor.File(nil), d...), err
}

func attackDiffFix(t *testing.T) (*refGit, *Review, *Query) {
	t.Helper()
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	g := newRefGit()
	rev, q := New(testStore{openStore(t)}, freshDiff{g}, clock, fakeLinks{})
	return g, rev, q
}

// Two changes with the same base and different heads alternate: each gets its own diff.
func TestAttackDiffMemoAlternatingChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	g, rev, q := attackDiffFix(t)
	cx, err := rev.StartReview(ctx, pubAgent, StartInput{Head: "feat/x", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	g.setBranch("feat/y", g.base)
	hy := g.commit("feat/y", "y")
	g.setDiff(g.base, hy, addedFile("y.go", 2))
	cy, err := rev.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "y"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		for _, c := range []struct{ id, path string }{{string(cx.ID), "a.go"}, {string(cy.ID), "y.go"}} {
			d, err := q.DiffRange(ctx, pubUser, DiffInput{Change: c.id})
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Files) != 1 || string(d.Files[0].Path) != c.path {
				t.Fatalf("round %d change %s: files = %+v, want %s", i, c.id, d.Files, c.path)
			}
		}
	}
}

// One diff of two files read by path: each path (and "") gets its own files, also read
// again; a path not in the diff is refused again when the empty result is kept.
func TestAttackDiffMemoPaths(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	g, rev, q := attackDiffFix(t)
	c, err := rev.StartReview(ctx, pubAgent, StartInput{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	g.diffBase = []anchor.File{changed42(), addedFile("b.go", 2)}
	paths := map[string][]string{"": {"a.go", "b.go"}, "a.go": {"a.go"}, "b.go": {"b.go"}}
	for i := range 3 {
		for _, p := range []string{"", "a.go", "b.go", "a.go", ""} {
			d, err := q.DiffRange(ctx, pubUser, DiffInput{Change: string(c.ID), Path: p})
			if err != nil {
				t.Fatalf("round %d path %q: %v", i, p, err)
			}
			var got []string
			for _, f := range d.Files {
				got = append(got, string(f.Path))
			}
			want := paths[p]
			if len(got) != len(want) || (len(got) > 0 && got[0] != want[0]) || (len(got) > 1 && got[1] != want[1]) {
				t.Fatalf("round %d path %q: files = %v, want %v", i, p, got, want)
			}
		}
		for range 2 {
			if _, err := q.DiffRange(ctx, pubUser, DiffInput{Change: string(c.ID), Path: "zzz.go"}); err == nil {
				t.Fatalf("round %d: a path not in the diff was given", i)
			}
		}
	}
}

// A path that is not in the diff is also refused when the memo holds the empty result of
// another read, and an empty diff of "" is the same JSON the first time and the second.
func TestAttackDiffMemoEmptyDiffSameJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	g, rev, q := attackDiffFix(t)
	c, err := rev.StartReview(ctx, pubAgent, StartInput{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	g.diffBase = nil
	var js [3]string
	for i := range js {
		d, err := q.DiffRange(ctx, pubUser, DiffInput{Change: string(c.ID)})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(d)
		js[i] = string(b)
	}
	if js[0] != js[1] || js[1] != js[2] {
		t.Errorf("an empty diff differs between reads: %v", js)
	}
}

// A diff read for a head that moves while it is read is never given for another head:
// every result's files are those of its own HeadOID.
func TestAttackDiffMemoMovingHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	g, rev, q := attackDiffFix(t)
	c, err := rev.StartReview(ctx, pubAgent, StartInput{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	var heads []string
	for i := range 3 {
		h := g.commit("feat/x", "h")
		heads = append(heads, h)
		g.setDiff(g.base, h, addedFile("f"+itoa3(i)+".go", 1))
	}
	want := map[string]string{}
	for i, h := range heads {
		want[h] = "f" + itoa3(i) + ".go"
	}
	var wg sync.WaitGroup
	errs := make(chan error, 1000)
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 60 {
				if w == 0 {
					g.setBranch("feat/x", heads[i%len(heads)])
					if _, err := rev.Refresh(ctx, pubAgent, string(c.ID)); err != nil {
						errs <- err
						return
					}
					continue
				}
				d, err := q.DiffRange(ctx, pubUser, DiffInput{Change: string(c.ID)})
				if err != nil {
					errs <- err
					return
				}
				if len(d.Files) != 1 || string(d.Files[0].Path) != wantPath(want, d.HeadOID) {
					errs <- errors.New("head " + d.HeadOID + " given the diff of " + pathsOf(d.Files))
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// wantPath is the file of head's diff: the change's first head has the fixture's a.go.
func wantPath(want map[string]string, head string) string {
	if p, ok := want[head]; ok {
		return p
	}
	return "a.go"
}

func pathsOf(fs []readmodel.DiffFile) string {
	s := ""
	for _, f := range fs {
		s += string(f.Path) + " "
	}
	return s
}

func itoa3(i int) string { return string(rune('0' + i)) }

// The memo's key is the base, the head and the path, each on its own: one differing is
// never a hit, and a failing or empty put does not keep a stale one.
func TestAttackDiffMemoKey(t *testing.T) {
	t.Parallel()
	oid := func(c byte) string { return string(repeat(c, 40)) }
	var m diffMemo
	files := []readmodel.DiffFile{{Path: "a.go", Hunks: []readmodel.DiffHunk{{Lines: []readmodel.DiffLine{{Text: "x"}}}}}}
	m.put(RangeAll, oid('a'), oid('b'), "p", files)
	for name, k := range map[string][3]string{
		"base":        {oid('c'), oid('b'), "p"},
		"head":        {oid('a'), oid('c'), "p"},
		"path":        {oid('a'), oid('b'), "q"},
		"swapped":     {oid('b'), oid('a'), "p"},
		"empty path":  {oid('a'), oid('b'), ""},
		"short base":  {oid('a')[:39], oid('b'), "p"},
		"upper-cased": {"A" + oid('a')[1:], oid('b'), "p"},
	} {
		if _, ok := m.get(RangeAll, k[0], k[1], k[2]); ok {
			t.Errorf("a diff kept for %s was given for another %s", "a/b/p", name)
		}
	}
	if _, ok := m.get(RangeSinceReview, oid('a'), oid('b'), "p"); ok {
		t.Error("the whole change's files were given for another range of the same commits")
	}
	if _, ok := m.get(RangeAll, oid('a'), oid('b'), "p"); !ok {
		t.Fatal("the diff put is not kept")
	}
	// A put with a short head replaces nothing and keeps the old.
	m.put(RangeAll, oid('a'), "feat/x", "p", nil)
	if _, ok := m.get(RangeAll, oid('a'), oid('b'), "p"); !ok {
		t.Error("a refused put dropped the kept diff")
	}
	if _, ok := m.get(RangeAll, oid('a'), "feat/x", "p"); ok {
		t.Error("a diff of a branch name was kept")
	}
	// What was put is not changed by the caller that put it.
	files[0].Hunks[0].Lines[0].Text = "mutated"
	got, _ := m.get(RangeAll, oid('a'), oid('b'), "p")
	if got[0].Hunks[0].Lines[0].Text != "x" {
		t.Error("the caller that put changed the kept diff")
	}
}

func repeat(c byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return b
}
