package app

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A lower layer that was read again while the one over it was not: the two do not fit,
// whichever of them is open.
func TestAttackStackMarksOneLayerReadAgain(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.git.commit("feat/y", "y 2")
	f.refreshOf(t, f.y.ID)
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); !got.Shifted || len(got.Lines) != 0 {
		t.Errorf("the lower of the two: %+v", got)
	}
	if got := f.marks(t, f.z.ID, RangeTrunk, "a.go"); !got.Shifted || len(got.Lines) != 0 {
		t.Errorf("the upper of the two, from the trunk: %+v", got)
	}
	if f.git.blameRuns != 0 {
		t.Errorf("%d blames of shifted layers", f.git.blameRuns)
	}
}

// A closed layer is in no other layer's marks, and has none of its own.
func TestAttackStackMarksClosedLayer(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	if err := f.review.Close(context.Background(), pubUser, string(f.y.ID)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id  review.ChangeID
		rng string
	}{{f.c.ID, RangeAll}, {f.z.ID, RangeTrunk}, {f.y.ID, RangeAll}, {f.y.ID, RangeTrunk}} {
		got := f.marks(t, c.id, c.rng, "a.go")
		for _, pos := range got.Lines {
			if pos == 2 {
				t.Errorf("%s %s: a mark of the closed layer: %+v", c.id, c.rng, got)
			}
		}
	}
	if f.git.blameRuns != 0 {
		t.Errorf("%d blames with no open layer under", f.git.blameRuns)
	}
}

// failMarksGit fails the named call of git with err.
type failMarksGit struct {
	Git
	call string
	err  error
}

func (g failMarksGit) Diff(ctx context.Context, base, head string) ([]anchor.File, error) {
	if g.call == "diff" {
		return nil, g.err
	}
	return g.Git.Diff(ctx, base, head)
}

func (g failMarksGit) Blame(ctx context.Context, base, head, path string) ([]string, error) {
	if g.call == "blame" {
		return nil, g.err
	}
	return g.Git.Blame(ctx, base, head, path)
}

func (g failMarksGit) Commits(ctx context.Context, base, head string) ([]review.Commit, error) {
	if g.call == "commits" {
		return nil, g.err
	}
	return g.Git.Commits(ctx, base, head)
}

func (g failMarksGit) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	if g.call == "ancestor" {
		return false, g.err
	}
	return g.Git.IsAncestor(ctx, a, b)
}

// Errors of git are told and not kept: the next call reads again. The diff from the trunk
// whose layers' commits cannot be read is shown without them.
func TestAttackStackMarksGitFails(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	for _, c := range []struct{ call, rng string }{{"diff", RangeAll}, {"blame", RangeTrunk}, {"commits", RangeTrunk}, {"ancestor", RangeTrunk}} {
		f := newMarksFix(t)
		in := StackMarksInput{Change: string(f.y.ID), Range: c.rng, Path: "a.go"}
		real := f.query.git
		f.query.git = failMarksGit{Git: real, call: c.call, err: boom}
		if got, err := f.query.StackMarks(context.Background(), pubUser, in); !errors.Is(err, boom) {
			t.Errorf("%s failed: %+v, %v", c.call, got, err)
		}
		f.query.git = real
		if got, err := f.query.StackMarks(context.Background(), pubUser, in); err != nil || len(got.Lines) == 0 {
			t.Errorf("%s: after the failure: %+v, %v", c.call, got, err)
		}
	}
	f := newMarksFix(t)
	f.git.diffBase = []anchor.File{{Path: "a.go", Status: anchor.Modified}}
	f.git.touched = map[string]review.Commit{"a.go": {OID: f.yOID}}
	f.query.git = failMarksGit{Git: f.query.git, call: "commits", err: boom}
	d, err := f.query.DiffRange(context.Background(), pubUser, DiffInput{Change: string(f.y.ID), Range: RangeTrunk})
	if err != nil || len(d.Files) != 1 || d.Files[0].Layer != 0 {
		t.Errorf("the diff from the trunk: %+v, %v", d, err)
	}
	if _, err := f.query.StackMarks(context.Background(), pubUser, StackMarksInput{Change: "chg_nothing", Path: "a.go"}); err == nil {
		t.Error("the marks of no change were read")
	}
}

// A file the layer over removes has every line marked.
func TestAttackStackMarksDeletedAbove(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.git.setDiff(f.yOID, f.git.oid("feat/z"), anchor.File{Path: "a.go", Status: anchor.Deleted, Hunks: []anchor.Hunk{{OldStart: 1, OldLines: 2,
		Lines: []anchor.Line{{Kind: anchor.Del, Old: 1, Text: "one"}, {Kind: anchor.Del, Old: 2, Text: "two"}}}}})
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); !reflect.DeepEqual(got.Lines, map[int]int{1: 3, 2: 3}) {
		t.Errorf("marks = %+v", got)
	}
}

// A new head of the layer over, on the same lower head, is read again: what was kept is of
// other commits.
func TestAttackStackMarksUpperMoves(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.marks(t, f.y.ID, RangeAll, "a.go")
	f.git.commit("feat/z", "z 2")
	f.refreshOf(t, f.z.ID)
	f.git.setDiff(f.yOID, f.git.oid("feat/z"), anchor.File{Path: "a.go", Status: anchor.Modified, Hunks: []anchor.Hunk{{OldStart: 3, OldLines: 1, NewStart: 3,
		Lines: []anchor.Line{{Kind: anchor.Del, Old: 3, Text: "three"}}}}})
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); !reflect.DeepEqual(got.Lines, map[int]int{3: 3}) || got.Shifted {
		t.Errorf("marks = %+v, want the new head's", got)
	}
}

// Many calls at once, of both ranges, both files and two layers: each gets its own.
func TestAttackStackMarksAtOnce(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	wants := []struct {
		id        review.ChangeID
		rng, path string
		lines     map[int]int
	}{
		{f.y.ID, RangeAll, "a.go", map[int]int{2: 3, 5: 3}},
		{f.y.ID, RangeAll, "b.go", map[int]int{1: 3}},
		{f.y.ID, RangeTrunk, "a.go", map[int]int{2: 1, 3: 1, 4: 2}},
		{f.y.ID, RangeTrunk, "b.go", map[int]int{}},
		{f.z.ID, RangeAll, "a.go", map[int]int{}},
	}
	var wg sync.WaitGroup
	for i := range 40 {
		w := wants[i%len(wants)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := f.query.StackMarks(context.Background(), pubUser, StackMarksInput{Change: string(w.id), Range: w.rng, Path: w.path})
			if err != nil || !reflect.DeepEqual(got.Lines, w.lines) {
				t.Errorf("%s %s %s: %+v, %v, want %v", w.id, w.rng, w.path, got, err, w.lines)
			}
		}()
	}
	wg.Wait()
}
