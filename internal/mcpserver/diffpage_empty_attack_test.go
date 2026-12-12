package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on paging a diff with hunks that have no lines (#157 段 b).

// A cursor's place is valid only where a page may start: a hunk with no lines at its
// start, not past it, and not outside the diff.
func TestAttackPosValidEmptyHunk(t *testing.T) {
	t.Parallel()
	files := []readmodel.DiffFile{
		fileOf("a", readmodel.DiffHunk{Lines: lines(2, func(int) string { return "x" })}, readmodel.DiffHunk{OldStart: 3}),
		fileOf("b"),
	}
	for p, want := range map[pos]bool{
		{F: 0, H: 0, L: 0}: true,
		{F: 0, H: 0, L: 1}: true,
		{F: 0, H: 0, L: 2}: false,
		{F: 0, H: 1, L: 0}: true,
		{F: 0, H: 1, L: 1}: false,
		{F: 0, H: 2, L: 0}: false,
		{F: 1, H: 0, L: 0}: true,
		{F: 1, H: 0, L: 1}: false,
		{F: 2, H: 0, L: 0}: false,
	} {
		if got := p.valid(files); got != want {
			t.Errorf("pos %+v valid = %v, want %v", p, got, want)
		}
	}
}

// Many empty hunks in a row, long paths and a tiny budget: every page makes progress
// and each place it names is one a cursor holds.
func TestAttackPageManyEmptyHunks(t *testing.T) {
	t.Parallel()
	var hunks []readmodel.DiffHunk
	for i := range 20 {
		hunks = append(hunks, readmodel.DiffHunk{OldStart: i})
	}
	files := []readmodel.DiffFile{
		fileOf(strings.Repeat("p", 200), hunks...),
		fileOf(strings.Repeat("q", 200), hunks[:3]...),
	}
	for _, budget := range []int{0, 1, 50, 150, 300, 500, 1000, 100000} {
		if got := pageThrough(t, "many", files, budget); got != 23 {
			t.Errorf("budget %d: %d hunks given, want 23", budget, got)
		}
	}
}
