package mcpserver

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Hunks with no lines (#157 段 b): page does not panic when one is alone on a page and does
// not fit, and every place page says the next page starts at is one a cursor may hold
// (pos.valid), also a hunk with no lines.
func TestPageHunkWithNoLines(t *testing.T) {
	t.Parallel()
	diffs := map[string][]readmodel.DiffFile{
		"nil lines":   {fileOf("a", readmodel.DiffHunk{OldStart: 7})},
		"empty lines": {fileOf("a", readmodel.DiffHunk{OldStart: 7, Lines: []readmodel.DiffLine{}})},
		"between": {fileOf("a",
			readmodel.DiffHunk{Lines: lines(2, func(int) string { return "x" })},
			readmodel.DiffHunk{OldStart: 7},
			readmodel.DiffHunk{Lines: lines(1, func(int) string { return "y" })})},
		"after a full file": {fileOf("a", readmodel.DiffHunk{Lines: lines(3, func(int) string { return "x" })}),
			fileOf("b", readmodel.DiffHunk{OldStart: 7}, readmodel.DiffHunk{})},
	}
	for name, files := range diffs {
		want := 0
		for _, f := range files {
			for _, h := range f.Hunks {
				want += max(len(h.Lines), 1)
			}
		}
		for budget := 0; budget < 600; budget++ {
			got := pageThrough(t, name, files, budget)
			if got != want {
				t.Fatalf("%s: budget %d: %d lines and empty hunks given, want %d", name, budget, got, want)
			}
		}
	}
}

// pageThrough reads all the pages of files with budget as get_diff does, checking each
// cursor's place with pos.valid, and counts the lines given (an empty hunk counts one).
func pageThrough(t *testing.T, name string, files []readmodel.DiffFile, budget int) int {
	t.Helper()
	start := pos{}
	n := 0
	for steps := 0; ; steps++ {
		if steps > 1000 {
			t.Fatalf("%s: budget %d: the pages do not end", name, budget)
		}
		var out []readmodel.DiffFile
		var next *pos
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s: budget %d, start %+v: page panicked: %v", name, budget, start, r)
				}
			}()
			out, next = page(files, start, budget)
		}()
		for _, f := range out {
			for _, h := range f.Hunks {
				n += max(len(h.Lines), 1)
			}
		}
		if next == nil {
			return n
		}
		if !next.valid(files) {
			t.Fatalf("%s: budget %d: the next page starts at %+v, which a cursor may not hold", name, budget, *next)
		}
		start = *next
	}
}
