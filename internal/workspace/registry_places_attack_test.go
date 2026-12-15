//go:build !windows

package workspace

import (
	"strings"
	"testing"
)

// A malformed worktrees skips only its own entry (counted in Skipped); the entries
// around it are read.
func TestRegistryPlacesMalformedSkipsOnlyThatEntry(t *testing.T) {
	t.Parallel()
	for name, val := range map[string]string{
		"nested":    `[[".a"], [".b"]]`,
		"emptynest": `[[]]`,
		"table":     `{ a = ".wt" }`,
		"bool":      `true`,
		"float":     `1.5`,
		"date":      `2026-12-15`,
		"emptyitem": `[".wt", ""]`,
		"onlyempty": `[""]`,
		"nine":      `["a1","a2","a3","a4","a5","a6","a7","a8","a9"]`,
		"hundred":   `[` + strings.Repeat(`"x",`, 99) + `"x"]`,
		"dotdot":    `["../x"]`,
		"deep":      `"a/b/c/d"`,
		"dotgit":    `".git"`,
		"nul":       `"a\u0000b"`,
		"newline":   `"a\nb"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := newReg(t)
			x.writeRepos(t, `version = 1
[[repo]]
github = "a/before"
worktrees = ".wt"
[[repo]]
github = "a/bad"
worktrees = `+val+`
[[repo]]
github = "a/after"
worktrees = [".wt", "/abs/x"]
`)
			es := x.load(t)
			if es.Skipped != 1 {
				t.Errorf("skipped %d, want 1", es.Skipped)
			}
			got := keys(es)
			if !strings.HasPrefix(got, "a/before@#.wt,") || strings.Contains(got, "a/bad") {
				t.Errorf("got %q", got)
			}
		})
	}
}

// Nine places are never kept by SetWorktrees, nor written by a hand-written array past
// the bound as a prefix of it.
func TestRegistryPlacesEightKept(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	x.writeRepos(t, `version = 1
[[repo]]
github = "a/eight"
worktrees = [".a",".b",".c",".d",".e",".f",".g",".h"]
`)
	es := x.load(t)
	if es.Skipped != 0 || keys(es) != "a/eight@#.a|.b|.c|.d|.e|.f|.g|.h" {
		t.Errorf("skipped %d, got %q", es.Skipped, keys(es))
	}
}
