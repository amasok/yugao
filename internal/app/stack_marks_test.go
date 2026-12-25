package app

import (
	"context"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The marks of a layer's diff (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 1 章), on
// stackFix's stack with a third layer: feat/x on main, feat/y on feat/x, feat/z on feat/y.

type marksFix struct {
	*stackFix
	z          review.Change
	xOID, yOID string // the commits of feat/x and feat/y
}

func newMarksFix(t *testing.T) *marksFix {
	t.Helper()
	f := &marksFix{stackFix: newStackFix(t)}
	f.git.setBranch("feat/z", f.git.oid("feat/y"))
	f.git.commit("feat/z", "z 1")
	f.z = f.start(t, "feat/z", "feat/y")
	f.xOID, f.yOID = f.git.oid("feat/x"), f.git.oid("feat/y")
	// feat/z rewrites line 2 of a.go as feat/y has it, and removes line 5.
	f.git.setDiff(f.yOID, f.git.oid("feat/z"),
		anchor.File{Path: "a.go", Status: anchor.Modified, Hunks: []anchor.Hunk{{OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 4, Lines: []anchor.Line{
			{Kind: anchor.Context, Old: 1, New: 1, Text: "one"}, {Kind: anchor.Del, Old: 2, Text: "two"}, {Kind: anchor.Add, New: 2, Text: "TWO"},
			{Kind: anchor.Context, Old: 3, New: 3, Text: "three"}, {Kind: anchor.Context, Old: 4, New: 4, Text: "four"},
			{Kind: anchor.Del, Old: 5, Text: "five"}}}}},
		anchor.File{Path: "new.go", Status: anchor.Added, Hunks: []anchor.Hunk{{NewStart: 1, NewLines: 1, Lines: []anchor.Line{{Kind: anchor.Add, New: 1, Text: "x"}}}}},
		anchor.File{Path: "moved.go", OldPath: "b.go", Status: anchor.Renamed, Hunks: []anchor.Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, Lines: []anchor.Line{
			{Kind: anchor.Del, Old: 1, Text: "b"}}}}})
	// In feat/y's a.go, line 1 is older than the stack, 2 and 3 are feat/x's, 4 feat/y's.
	f.git.blames = map[string][]string{"a.go": {f.c.BaseOID, f.xOID, f.xOID, f.yOID, "ffffffffffffffffffffffffffffffffffffffff"}}
	return f
}

func (f *marksFix) marks(t *testing.T, id review.ChangeID, rng, path string) readmodel.StackMarks {
	t.Helper()
	m, err := f.query.StackMarks(context.Background(), pubUser, StackMarksInput{Change: string(id), Range: rng, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The lines the layer over changes again are its diff's old lines; the top layer and a
// file that layer does not change have none.
func TestStackMarksAbove(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	got := f.marks(t, f.y.ID, "", "a.go")
	if want := map[int]int{2: 3, 5: 3}; !reflect.DeepEqual(got.Lines, want) || got.Shifted || got.HeadOID != f.yOID || got.Range != RangeAll {
		t.Errorf("marks = %+v, want lines %v", got, want)
	}
	// A file the layer over moves is marked by its name here; one it adds is not this
	// layer's file.
	if got := f.marks(t, f.y.ID, RangeAll, "b.go"); !reflect.DeepEqual(got.Lines, map[int]int{1: 3}) {
		t.Errorf("moved file: %+v", got)
	}
	for _, p := range []string{"new.go", "moved.go", "other.go"} {
		if got := f.marks(t, f.y.ID, RangeAll, p); len(got.Lines) != 0 || got.Shifted {
			t.Errorf("%s: %+v", p, got)
		}
	}
	if got := f.marks(t, f.z.ID, RangeAll, "a.go"); len(got.Lines) != 0 || got.Shifted {
		t.Errorf("the top layer: %+v", got)
	}
	if _, err := f.query.StackMarks(context.Background(), pubUser, StackMarksInput{Change: string(f.y.ID), Range: RangeSent, Path: "a.go"}); err == nil {
		t.Error("the marks of another range were read")
	}
	if _, err := f.query.StackMarks(context.Background(), pubUser, StackMarksInput{Change: string(f.y.ID)}); err == nil {
		t.Error("the marks of no file were read")
	}
}

// Git is asked only for the file open: one diff of the layer over for all the files of a
// layer, one blame a file, and the layers' commits once.
func TestStackMarksAskGitForTheOpenFileOnly(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	calls := func() int {
		f.git.mu.Lock()
		defer f.git.mu.Unlock()
		return f.git.calls
	}
	before, diffs := calls(), f.git.diffRuns
	f.marks(t, f.y.ID, RangeAll, "a.go")
	if got := calls() - before; got != 1 || f.git.diffRuns != diffs+1 {
		t.Errorf("the first file: %d calls of git (%d diffs), want 1", got, f.git.diffRuns-diffs)
	}
	before = calls()
	f.marks(t, f.y.ID, RangeAll, "b.go")
	f.marks(t, f.y.ID, RangeAll, "a.go")
	if got := calls() - before; got != 0 {
		t.Errorf("the next files: %d calls of git, want 0", got)
	}
	// From the trunk: whether the bottom's start is in the history (1), the blame (1) and
	// the commits of the two layers (2); then only the blame of another file.
	before = calls()
	f.marks(t, f.y.ID, RangeTrunk, "a.go")
	if got := calls() - before; got != 4 || f.git.blameRuns != 1 {
		t.Errorf("from the trunk: %d calls of git (%d blames), want 4 and 1", got, f.git.blameRuns)
	}
	before = calls()
	f.marks(t, f.y.ID, RangeTrunk, "a.go")
	if got := calls() - before; got != 0 {
		t.Errorf("the same file again: %d calls of git, want 0", got)
	}
	f.marks(t, f.y.ID, RangeTrunk, "b.go")
	if got := calls() - before; got != 1 || f.git.blameRuns != 2 {
		t.Errorf("another file: %d calls of git (%d blames), want 1 and 2", got, f.git.blameRuns)
	}
}

// From the trunk each line has the lowest layer that has its commit; a line older than
// the stack, and one of a commit of no layer, have none.
func TestStackMarksFromTrunk(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	got := f.marks(t, f.y.ID, RangeTrunk, "a.go")
	if want := map[int]int{2: 1, 3: 1, 4: 2}; !reflect.DeepEqual(got.Lines, want) || got.Shifted {
		t.Errorf("marks = %+v, want lines %v", got, want)
	}
	// The bottom layer has no layer under it: nothing to tell apart.
	if got := f.marks(t, f.c.ID, RangeTrunk, "a.go"); len(got.Lines) != 0 || got.Shifted || f.git.blameRuns != 1 {
		t.Errorf("the bottom layer: %+v (%d blames)", got, f.git.blameRuns)
	}
}

// A layer whose lower layer moved has no marks, and git is not asked for them.
func TestStackMarksShifted(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	// feat/y gets a commit feat/z does not sit on.
	f.git.commit("feat/y", "y 2")
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.mu.Lock()
	before, diffs := f.git.calls, f.git.diffRuns
	f.git.mu.Unlock()
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); !got.Shifted || len(got.Lines) != 0 {
		t.Errorf("the layer under a shifted one: %+v", got)
	}
	if got := f.marks(t, f.z.ID, RangeTrunk, "a.go"); !got.Shifted || len(got.Lines) != 0 {
		t.Errorf("from the trunk of a shifted layer: %+v", got)
	}
	// feat/y itself still sits on feat/x.
	if got := f.marks(t, f.y.ID, RangeTrunk, "a.go"); got.Shifted {
		t.Errorf("the layer under: %+v", got)
	}
	f.git.mu.Lock()
	defer f.git.mu.Unlock()
	if f.git.diffRuns != diffs || f.git.blameRuns != 1 {
		t.Errorf("git read %d diffs and %d blames (%d calls), want 0 and 1", f.git.diffRuns-diffs, f.git.blameRuns, f.git.calls-before)
	}
}

// The layer under the open one changed: the open layer has no mark of the layer over,
// though that one still sits on it.
func TestStackMarksLowerChanged(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); got.Shifted || len(got.Lines) == 0 {
		t.Fatalf("before the lower layer changed: %+v", got)
	}
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.refreshOf(t, f.y.ID)
	if got := f.marks(t, f.y.ID, RangeAll, "a.go"); !got.Shifted || len(got.Lines) != 0 {
		t.Errorf("the layer over a changed one: %+v", got)
	}
}

// The diff from the trunk starts where the bottom layer does, says the lowest layer it
// has, and tells of each file the layer that changed it last.
func TestDiffRangeTrunk(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.git.diffBase = []anchor.File{{Path: "a.go", Status: anchor.Modified}, {Path: "x.go", Status: anchor.Added}, {Path: "none.go", Status: anchor.Added}}
	f.git.touched = map[string]review.Commit{"a.go": {OID: f.yOID}, "x.go": {OID: f.xOID}}
	d, err := f.query.DiffRange(context.Background(), pubUser, DiffInput{Change: string(f.y.ID), Range: RangeTrunk})
	if err != nil {
		t.Fatal(err)
	}
	if d.BaseOID != f.c.BaseOID || d.HeadOID != f.yOID || d.FromLayer != 1 || d.Range != RangeTrunk || len(d.Files) != 3 {
		t.Fatalf("diff = %+v", d)
	}
	if d.Files[0].Layer != 2 || d.Files[1].Layer != 1 || d.Files[2].Layer != 0 {
		t.Errorf("layers = %d %d %d, want 2 1 0", d.Files[0].Layer, d.Files[1].Layer, d.Files[2].Layer)
	}
	// Of the bottom layer it is its own diff.
	d, err = f.query.DiffRange(context.Background(), pubUser, DiffInput{Change: string(f.c.ID), Range: RangeTrunk})
	if err != nil || d.BaseOID != f.c.BaseOID || d.FromLayer != 1 || d.Files[0].Layer != 0 {
		t.Errorf("the bottom layer: %+v, %v", d, err)
	}
	// Shifted layers: the files have no layer.
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.refreshOf(t, f.y.ID)
	d, err = f.query.DiffRange(context.Background(), pubUser, DiffInput{Change: string(f.y.ID), Range: RangeTrunk})
	if err != nil || d.FromLayer != 1 || d.Files[0].Layer != 0 || d.Files[1].Layer != 0 {
		t.Errorf("shifted: %+v, %v", d, err)
	}
}
