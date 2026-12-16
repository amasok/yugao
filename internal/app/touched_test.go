package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// touchGit is fakeGit with a diff for each pair of commits (none: the file is unchanged).
type touchGit struct {
	*fakeGit
	diffs map[[2]string][]anchor.File
	asked int
}

func (g *touchGit) Diff(_ context.Context, from, to string) ([]anchor.File, error) {
	g.asked++
	return g.diffs[[2]string{from, to}], nil
}

func toid(n int) string { return fmt.Sprintf("%040x", n+1) }

// chain is a history toid(0) → toid(1) → … → toid(n) on touchGit, each commit's diff
// against its parent hunks[i] (in a.go; none when nil), and the whole range's diff from
// every commit to the head (a.go changed when any later commit changes it).
func chain(n int, hunks map[int][]anchor.Hunk) *touchGit {
	g := &touchGit{fakeGit: newGit(), diffs: map[[2]string][]anchor.File{}}
	g.commits[toid(0)] = fakeCommit{subject: "c0"}
	for i := 1; i <= n; i++ {
		g.commits[toid(i)] = fakeCommit{parents: []string{toid(i - 1)}, subject: fmt.Sprint("c", i)}
		if h, ok := hunks[i]; ok {
			g.diffs[[2]string{toid(i - 1), toid(i)}] = []anchor.File{{Path: "a.go", Status: anchor.Modified, Hunks: h}}
		}
	}
	for from := 0; from < n; from++ {
		for i := from + 1; i <= n; i++ {
			if _, ok := hunks[i]; ok {
				if _, one := g.diffs[[2]string{toid(from), toid(n)}]; one {
					break // the head's own commit: its diff is the range's
				}
				// The file changed in the range (the hunks themselves are not read).
				g.diffs[[2]string{toid(from), toid(n)}] = []anchor.File{{Path: "a.go", Status: anchor.Modified,
					Hunks: []anchor.Hunk{{OldStart: 1000, OldLines: 1, NewStart: 1000, NewLines: 1}}}}
				break
			}
		}
	}
	return g
}

func at(line int) anchor.Anchor {
	return anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: line, Line: line + 1, CommitOID: toid(0)}
}

// The newest commit whose diff touches the thread's lines (followed through the commits
// before it) is touched; one that only moves them is not.
func TestScanTouched(t *testing.T) {
	t.Parallel()
	touch10 := []anchor.Hunk{{OldStart: 10, OldLines: 1, NewStart: 10, NewLines: 1}}
	insertAbove := []anchor.Hunk{{OldStart: 1, OldLines: 0, NewStart: 2, NewLines: 5}} // 5 lines after line 1
	touch15 := []anchor.Hunk{{OldStart: 15, OldLines: 1, NewStart: 15, NewLines: 1}}
	far := []anchor.Hunk{{OldStart: 100, OldLines: 1, NewStart: 100, NewLines: 1}}
	cases := []struct {
		name        string
		n           int
		hunks       map[int][]anchor.Hunk
		target      touchTarget
		wantTouched string
		wantChecked string
		none        bool
	}{
		{"overlaps", 3, map[int][]anchor.Hunk{1: far, 2: touch10}, touchTarget{anchor: at(10)}, toid(2), toid(3), false},
		{"newest of two", 3, map[int][]anchor.Hunk{1: touch10, 3: touch10}, touchTarget{anchor: at(10)}, toid(3), toid(3), false},
		{"does not overlap", 3, map[int][]anchor.Hunk{2: far}, touchTarget{anchor: at(10)}, "", toid(3), false},
		{"moved, then touched", 2, map[int][]anchor.Hunk{1: insertAbove, 2: touch15}, touchTarget{anchor: at(10)}, toid(2), toid(2), false},
		{"moved only", 2, map[int][]anchor.Hunk{1: insertAbove, 2: touch10}, touchTarget{anchor: at(10)}, "", toid(2), false},
		{"file unchanged", 2, nil, touchTarget{anchor: at(10)}, "", toid(2), false},
		{"a second fix after the check", 3, map[int][]anchor.Hunk{1: touch10, 3: touch10},
			touchTarget{anchor: at(10), checked: toid(2)}, toid(3), toid(3), false},
		{"checked up to head", 2, map[int][]anchor.Hunk{1: touch10}, touchTarget{anchor: at(10), checked: toid(2)}, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := chain(tc.n, tc.hunks)
			got, err := scanTouched(context.Background(), g, map[string]touchTarget{"x": tc.target}, toid(tc.n))
			if err != nil {
				t.Fatal(err)
			}
			r, ok := got["x"]
			if tc.none {
				if ok {
					t.Errorf("result %+v, want none", r)
				}
				return
			}
			if !ok || r.touched != tc.wantTouched || r.checked != tc.wantChecked {
				t.Errorf("result %+v (%v), want touched %s checked %s", r, ok, tc.wantTouched, tc.wantChecked)
			}
		})
	}
}

// At most 50 commits are walked: a fix in the 51st is found by the next check, from the
// 50th.
func TestScanTouched51Commits(t *testing.T) {
	t.Parallel()
	touch10 := []anchor.Hunk{{OldStart: 10, OldLines: 1, NewStart: 10, NewLines: 1}}
	g := chain(51, map[int][]anchor.Hunk{51: touch10})
	got, err := scanTouched(context.Background(), g, map[string]touchTarget{"x": {anchor: at(10)}}, toid(51))
	if err != nil {
		t.Fatal(err)
	}
	if r := got["x"]; r.touched != "" || r.checked != toid(50) {
		t.Fatalf("first check = %+v, want checked the 50th", r)
	}
	got, err = scanTouched(context.Background(), g, map[string]touchTarget{"x": {anchor: at(10), checked: toid(50)}}, toid(51))
	if err != nil {
		t.Fatal(err)
	}
	if r := got["x"]; r.touched != toid(51) || r.checked != toid(51) {
		t.Fatalf("second check = %+v", r)
	}
}

// A thread whose commit is not here gets nothing (not checked); a start that is not an
// ancestor of the head (a force push) moves checked on with nothing touched; a LEFT line
// is not checked; a cancel stops it.
func TestScanTouchedWithoutCommits(t *testing.T) {
	t.Parallel()
	touch10 := []anchor.Hunk{{OldStart: 10, OldLines: 1, NewStart: 10, NewLines: 1}}
	g := chain(2, map[int][]anchor.Hunk{1: touch10})
	missing := at(10)
	missing.CommitOID = strings.Repeat("f", 40)
	left := at(10)
	left.Side = anchor.Left
	g.commits[strings.Repeat("e", 40)] = fakeCommit{subject: "elsewhere"}
	away := at(10)
	away.CommitOID = strings.Repeat("e", 40)
	got, err := scanTouched(context.Background(), g, map[string]touchTarget{"missing": {anchor: missing}, "left": {anchor: left},
		"away": {anchor: away}}, toid(2))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["missing"]; ok {
		t.Errorf("a missing commit was checked: %+v", got["missing"])
	}
	if _, ok := got["left"]; ok {
		t.Errorf("a LEFT line was checked")
	}
	if r := got["away"]; r.touched != "" || r.checked != toid(2) {
		t.Errorf("not an ancestor: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scanTouched(ctx, g, map[string]touchTarget{"x": {anchor: at(10)}}, toid(2)); err == nil {
		t.Error("a cancelled check did not stop")
	}
	if _, err := scanTouched(context.Background(), g, map[string]touchTarget{"x": {anchor: at(10)}}, "not-an-oid"); err != nil {
		t.Error(err)
	}
}

var _ Git = (*touchGit)(nil)

// countGit is touchGit counting every git it runs.
type countGit struct {
	*touchGit
	runs int
}

func (g *countGit) Diff(ctx context.Context, from, to string) ([]anchor.File, error) {
	g.runs++
	return g.touchGit.Diff(ctx, from, to)
}

func (g *countGit) HasCommit(ctx context.Context, oid string) (bool, error) {
	g.runs++
	return g.touchGit.HasCommit(ctx, oid)
}

func (g *countGit) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	g.runs++
	return g.touchGit.IsAncestor(ctx, a, b)
}

func (g *countGit) Log(ctx context.Context, base, head string) ([]review.LogCommit, error) {
	g.runs++
	return g.touchGit.Log(ctx, base, head)
}

// One check runs git at most maxTouchGit times, however many threads start from different
// commits; the threads it did not reach are left as they were and checked by the next.
func TestScanTouchedGitBudget(t *testing.T) {
	t.Parallel()
	const n = 60
	hunks := map[int][]anchor.Hunk{}
	for i := 1; i <= n; i++ {
		hunks[i] = []anchor.Hunk{{OldStart: 500 + i, OldLines: 1, NewStart: 500 + i, NewLines: 1}}
	}
	targets := map[int]touchTarget{}
	for i := 0; i < n; i++ {
		targets[i] = touchTarget{anchor: at(10), checked: toid(i)}
	}
	g := &countGit{touchGit: chain(n, hunks)}
	got, err := scanTouched(context.Background(), g, targets, toid(n))
	if err != nil {
		t.Fatal(err)
	}
	if g.runs > maxTouchGit {
		t.Errorf("git ran %d times, more than %d", g.runs, maxTouchGit)
	}
	if len(got) == 0 || len(got) == n {
		t.Fatalf("%d of %d threads checked, want some left for the next check", len(got), n)
	}
	for k, r := range got {
		// Each walks 50 commits at most from where it was checked up to.
		if r.checked != toid(min(k+maxTouchCommits, n)) || r.touched != "" {
			t.Errorf("thread %d: %+v", k, r)
		}
	}
	// The next checks reach the rest.
	for round := 0; len(got) < n && round < n; round++ {
		rest := map[int]touchTarget{}
		for k, t := range targets {
			if _, done := got[k]; !done {
				rest[k] = t
			}
		}
		more, err := scanTouched(context.Background(), g, rest, toid(n))
		if err != nil {
			t.Fatal(err)
		}
		for k, r := range more {
			got[k] = r
		}
	}
	if len(got) != n {
		t.Errorf("%d of %d threads checked after the next checks", len(got), n)
	}
}

// After a commit touched the lines, lines put above them still move them: a second fix
// of the same lines further down is found by the next check.
func TestFollowLinesAfterTouched(t *testing.T) {
	t.Parallel()
	a := at(10) // lines 10..11
	touched := []anchor.File{{Path: "a.go", Status: anchor.Modified,
		Hunks: []anchor.Hunk{{OldStart: 10, OldLines: 1, NewStart: 10, NewLines: 1}}}}
	a = followLines(a, touched)
	above := []anchor.File{{Path: "a.go", Status: anchor.Modified,
		Hunks: []anchor.Hunk{{OldStart: 1, OldLines: 0, NewStart: 2, NewLines: 5}}}}
	a = followLines(a, above)
	if a.StartLine != 15 || a.Line != 16 {
		t.Fatalf("lines %d..%d, want 15..16", a.StartLine, a.Line)
	}
}
