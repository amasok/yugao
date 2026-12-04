package anchor

import (
	"math/rand"
	"testing"
)

// entry is one line of an edit script from an old file to a new one.
type entry struct {
	kind     LineKind
	old, new int // 1-based; 0 when the line is not on that side
}

// hunksOf cuts an edit script into hunks with ctx lines of context, the way git does
// (-U<ctx>): a pure insertion has OldStart = the old line it comes after, a pure removal
// NewStart = the new line before it.
func hunksOf(script []entry, ctx int) []Hunk {
	mark := make([]bool, len(script))
	for i, e := range script {
		if e.kind == Context {
			continue
		}
		for j := i - ctx; j <= i+ctx; j++ {
			if j >= 0 && j < len(script) {
				mark[j] = true
			}
		}
	}
	var out []Hunk
	for i := 0; i < len(script); {
		if !mark[i] {
			i++
			continue
		}
		j := i
		for j < len(script) && mark[j] {
			j++
		}
		h := Hunk{}
		oldBefore, newBefore := 0, 0
		for k := 0; k < i; k++ {
			if script[k].old != 0 {
				oldBefore++
			}
			if script[k].new != 0 {
				newBefore++
			}
		}
		for _, e := range script[i:j] {
			h.Lines = append(h.Lines, Line{Kind: e.kind, Old: e.old, New: e.new})
			if e.old != 0 {
				h.OldLines++
			}
			if e.new != 0 {
				h.NewLines++
			}
		}
		h.OldStart, h.NewStart = oldBefore+1, newBefore+1
		if h.OldLines == 0 {
			h.OldStart = oldBefore
		}
		if h.NewLines == 0 {
			h.NewStart = newBefore
		}
		out = append(out, h)
		i = j
	}
	return out
}

// TestAttackMapProperty checks Map against random edits: the lines are outdated exactly
// when one of them was removed or lines were put between them, and otherwise the same
// lines are at the new place.
func TestAttackMapProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for iter := 0; iter < 3000; iter++ {
		n := 1 + rng.Intn(14)
		var script []entry
		newN := 0
		deleted := map[int]bool{}
		insAfter := map[int]bool{} // an old line k that lines were put after (0: the top)
		newOf := map[int]int{}
		addAfter := func(k int) {
			for c := rng.Intn(3); c > 0; c-- {
				newN++
				script = append(script, entry{kind: Add, new: newN})
				insAfter[k] = true
			}
		}
		addAfter(0)
		for o := 1; o <= n; o++ {
			if rng.Intn(4) == 0 {
				script = append(script, entry{kind: Del, old: o})
				deleted[o] = true
			} else {
				newN++
				script = append(script, entry{kind: Context, old: o, new: newN})
				newOf[o] = newN
			}
			addAfter(o)
		}
		ctx := rng.Intn(4)
		hunks := hunksOf(script, ctx)
		for s := 1; s <= n; s++ {
			for e := s; e <= n; e++ {
				a := Anchor{Path: "a", Side: Right, StartLine: s, Line: e, CommitOID: "c"}
				want := false
				for k := s; k <= e; k++ {
					if deleted[k] {
						want = true
					}
					if k < e && insAfter[k] {
						want = true
					}
				}
				got, outdated := Map(a, hunks)
				if outdated != want {
					t.Fatalf("iter %d ctx %d range %d-%d: outdated = %v, want %v\nscript %+v\nhunks %+v", iter, ctx, s, e, outdated, want, script, hunks)
				}
				if outdated {
					continue
				}
				if got.StartLine != newOf[s] || got.Line != newOf[e] {
					t.Fatalf("iter %d ctx %d range %d-%d: mapped to %d-%d, want %d-%d\nscript %+v\nhunks %+v", iter, ctx, s, e, got.StartLine, got.Line, newOf[s], newOf[e], script, hunks)
				}
			}
		}
	}
}

func TestAttackFollowFileKinds(t *testing.T) {
	a := Anchor{Path: "a.go", Side: Right, StartLine: 3, Line: 3, CommitOID: "c"}
	for _, tc := range []struct {
		name     string
		files    []File
		outdated bool
		path     string
	}{
		{"not in the diff", []File{{Path: "z.go", Status: Modified}}, false, "a.go"},
		{"deleted", []File{{Path: "a.go", Status: Deleted}}, true, ""},
		{"became binary", []File{{Path: "a.go", Status: Modified, Binary: true}}, true, ""},
		{"type changed", []File{{Path: "a.go", Status: TypeChanged}}, true, ""},
		{"renamed with no hunks", []File{{Path: "b.go", OldPath: "a.go", Status: Renamed}}, false, "b.go"},
		{"renamed and edited above", []File{{Path: "b.go", OldPath: "a.go", Status: Renamed, Hunks: []Hunk{mk(0, 1, "++")}}}, false, "b.go"},
		// A copy leaves the old file where it was: the thread stays on it.
		{"copied from it", []File{{Path: "b.go", OldPath: "a.go", Status: Copied}}, false, "a.go"},
		// An added file has no old side: a new file named like the old one (deleted and
		// made again as a rename target) is not the old file.
		{"added under that name", []File{{Path: "a.go", Status: Added}}, false, "a.go"},
		{"renamed away and another renamed in", []File{
			{Path: "b.go", OldPath: "a.go", Status: Renamed},
			{Path: "a.go", OldPath: "c.go", Status: Renamed, Hunks: []Hunk{mk(0, 1, "++")}},
		}, false, "b.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, outdated := Follow(a, tc.files)
			if outdated != tc.outdated {
				t.Fatalf("outdated = %v", outdated)
			}
			if !outdated && (got.Path != tc.path) {
				t.Fatalf("path = %q, want %q", got.Path, tc.path)
			}
			if !outdated && tc.name == "renamed and edited above" && got.Line != 5 {
				t.Fatalf("line = %d", got.Line)
			}
			if !outdated && tc.name == "renamed away and another renamed in" && got.Line != 3 {
				t.Fatalf("line = %d (took the other file's hunks)", got.Line)
			}
		})
	}
}

func TestAttackMapEdgeInputs(t *testing.T) {
	for _, a := range []Anchor{
		{StartLine: 0, Line: 0},
		{StartLine: -3, Line: 2},
		{StartLine: 5, Line: 4},
	} {
		if _, outdated := Map(a, nil); !outdated {
			t.Errorf("%+v is not outdated", a)
		}
	}
	// Hunks with huge numbers must not overflow into a wrong, valid-looking answer.
	big := Hunk{OldStart: 1 << 30, OldLines: 0, NewStart: 1<<30 + 1, NewLines: 1 << 30}
	got, outdated := Map(Anchor{Side: Right, StartLine: 5, Line: 5}, []Hunk{big})
	if outdated || got.Line != 5 {
		t.Errorf("far hunk: %+v %v", got, outdated)
	}
}
