package gitrepo

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// GitHub joins two hunks with one line left out between them (as --inter-hunk-context=1),
// and that line takes a comment; with two left out they stay apart. A comment made while
// they were apart keeps its place, and moves to the next head as it did.
func TestDiffJoinsHunksAsGitHub(t *testing.T) {
	t.Parallel()
	for gap, want := range []int{1, 1, 2} {
		t.Run(fmt.Sprint(gap), func(t *testing.T) {
			t.Parallel()
			r := gitfixture.New(t)
			r.Write("x.txt", lines(40))
			base := r.Commit("base")
			r.Branch("feat/x")
			// Line 5's hunk ends at 8; the next one starts after gap lines.
			second := 12 + gap
			body := strings.Replace(lines(40), "line 5\n", "five\nfive more\n", 1)
			body = strings.Replace(body, fmt.Sprintf("line %d\n", second), "second\n", 1)
			r.Write("x.txt", body)
			head := r.Commit("change")
			repo, err := Open(t.Context(), osEnv, r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			files, err := repo.Diff(t.Context(), base, head)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 1 || len(files[0].Hunks) != want {
				t.Fatalf("%d lines between: %+v, want %d hunks", gap, files, want)
			}
			at := func(side anchor.Side, start, end int) anchor.Anchor {
				return anchor.Anchor{Path: "x.txt", Side: side, StartLine: start, Line: end, CommitOID: head}
			}
			// The lines each hunk has alone, on both sides (the head's are one further down).
			for _, a := range []anchor.Anchor{at(anchor.Left, 2, 8), at(anchor.Right, 2, 9),
				at(anchor.Left, second-3, second+3), at(anchor.Right, second-2, second+4)} {
				if err := anchor.Validate(a, files); err != nil {
					t.Errorf("%v: %v", a, err)
				}
			}
			// The lines between, and a range over them.
			for _, a := range []anchor.Anchor{at(anchor.Left, 9, 9), at(anchor.Right, 10, 10), at(anchor.Right, 9, second-2)} {
				if err := anchor.Validate(a, files); (err == nil) != (want == 1) {
					t.Errorf("%v with %d hunks: %v", a, want, err)
				}
			}
			for l := 1; l <= 40; l++ {
				got, outdated := anchor.Follow(at(anchor.Right, l, l), files)
				changed := l == 5 || l == second
				if outdated != changed {
					t.Errorf("line %d: outdated %v", l, outdated)
				}
				if moved := l + 1; !changed && l > 5 && got.Line != moved || l < 5 && got.Line != l {
					t.Errorf("line %d moved to %d", l, got.Line)
				}
			}
		})
	}
}
