package readmodel

import "github.com/amasok/yugao/internal/domain/anchor"

// DiffSpaces is what changed in spaces only in a diff (openspec/changes/archive/2026-12-26-diff-reading
// design-space.md), by the numbers of its files, hunks and lines: for the TUI, which has the
// diff. No text is in it.
type DiffSpaces struct {
	Files  []FileSpaces // one for each of the diff's
	Hidden int          // the pairs of all the files
}

// FileSpaces is anchor.SpaceView of a file of the diff.
type FileSpaces struct {
	Hunks  []HunkSpaces
	Hidden int  // the pairs of a removed line and the added one that is the same but for spaces
	Kept   int  // those left as they are, for the file's spaces may say something
	Large  bool // some lines were too many to be looked at
	Only   bool // nothing but spaces changed
}

// HunkSpaces is anchor.HunkSpaces: Pairs are the numbers in the hunk's lines of a removed line
// and of its added one, in order; Only, whether every changed line is in one.
type HunkSpaces struct {
	Pairs [][2]int
	Only  bool
}

// FromSpaces is what anchor.Spaces gives of the files of a diff.
func FromSpaces(views []anchor.SpaceView) DiffSpaces {
	out := DiffSpaces{Files: make([]FileSpaces, len(views))}
	for i, v := range views {
		f := FileSpaces{Hunks: make([]HunkSpaces, len(v.Hunks)), Hidden: v.Hidden, Kept: v.Kept, Large: v.Large, Only: v.Only}
		for j, h := range v.Hunks {
			f.Hunks[j].Only = h.Only
			for _, p := range h.Pairs {
				f.Hunks[j].Pairs = append(f.Hunks[j].Pairs, [2]int{p.Del, p.Add})
			}
		}
		out.Files[i] = f
		out.Hidden += v.Hidden
	}
	return out
}
