// Package anchor is where a line thread points: the same form as a GitHub review comment
// (ADR 0105). A position is a path, a side (LEFT is the base's lines, RIGHT the head's), a
// range of lines and the head it was made on. It may only point at lines inside a hunk of
// that head's diff.
//
// The diff itself (files, hunks, lines) is read by gitrepo and handed here as values: this
// package runs no git.
package anchor

import (
	"fmt"

	"github.com/amasok/yugao/internal/i18n"
)

// Side is the side of the diff a position is on.
type Side string

const (
	Left  Side = "LEFT"  // the base's lines (removed and context lines)
	Right Side = "RIGHT" // the head's lines (added and context lines)
)

// Anchor is the original position of a line thread. It never changes once made.
type Anchor struct {
	Path      string // the head's path (the base's for a deleted file)
	Side      Side
	StartLine int // the first line (== Line for one line)
	Line      int // the last line
	CommitOID string
}

// LineKind is what a line of a hunk is.
type LineKind string

const (
	Context LineKind = "context"
	Add     LineKind = "add"
	Del     LineKind = "del"
)

// Line is one line of a hunk. Old is its line number on the base's side (0 for an added
// line), New on the head's side (0 for a removed line).
type Line struct {
	Kind LineKind
	Old  int
	New  int
	Text string
	// NoEOL is whether it is the last line of its side and no line break ends it.
	NoEOL bool
}

// Hunk is one hunk of a file's diff: the base's lines OldStart..OldStart+OldLines-1 became
// the head's NewStart..NewStart+NewLines-1.
type Hunk struct {
	OldStart, OldLines int
	NewStart, NewLines int
	Header             string // what follows the second @@ (often a function's name)
	Lines              []Line
}

// FileStatus is how a file changed.
type FileStatus string

const (
	Added       FileStatus = "added"
	Deleted     FileStatus = "deleted"
	Modified    FileStatus = "modified"
	Renamed     FileStatus = "renamed"
	Copied      FileStatus = "copied"
	TypeChanged FileStatus = "type_changed"
)

// File is one file of a diff.
type File struct {
	Path      string // the head's path (the base's for a deleted file)
	OldPath   string // the base's path, for a renamed or copied file ("" otherwise)
	Status    FileStatus
	Binary    bool
	Hunks     []Hunk
	Additions int
	Deletions int
	// The file's modes ("100644") and object ids on the two sides, as git's headers say
	// them: "" on the side it is not on, and where git says nothing (a rename with nothing
	// else changed has no ids).
	OldMode, NewMode string
	OldOID, NewOID   string
}

var (
	// ErrNotInDiff is why a path that the diff does not have takes no thread.
	ErrNotInDiff = i18n.Errorf(tNotInDiff)
	// ErrOutsideHunk is why a line outside the diff's hunks takes no thread.
	ErrOutsideHunk = i18n.Errorf(tOutsideHunk)
	// ErrBadRange is why a range whose start is after its end, or a line number below 1, is refused.
	ErrBadRange = i18n.Errorf(tBadRange)
	// ErrBadSide is why a side other than LEFT and RIGHT is refused.
	ErrBadSide = i18n.Errorf(tBadSide)
	// ErrDiffTooLarge is why a diff of more than 16 MiB or 200,000 lines is not read (#53).
	// The git adapter returns it; the use cases tell it from other failures by it.
	ErrDiffTooLarge = i18n.Errorf(tDiffTooLarge)
)

// Validate is nil when a points at lines inside one hunk of files (the diff of the head
// a.CommitOID), on a.Side: every line from a.StartLine to a.Line.
func Validate(a Anchor, files []File) error {
	if a.Side != Left && a.Side != Right {
		return ErrBadSide
	}
	if a.StartLine < 1 || a.Line < a.StartLine {
		return ErrBadRange
	}
	found := false
	for _, f := range files {
		if f.Path != a.Path {
			continue
		}
		found = true
		for _, h := range f.Hunks {
			start, n := h.NewStart, h.NewLines
			if a.Side == Left {
				start, n = h.OldStart, h.OldLines
			}
			if n > 0 && a.StartLine >= start && a.Line <= start+n-1 {
				return nil
			}
		}
	}
	if !found {
		return ErrNotInDiff
	}
	return ErrOutsideHunk
}

// String is "path:L10-12 (RIGHT)", for messages.
func (a Anchor) String() string {
	if a.StartLine == a.Line {
		return fmt.Sprintf("%s:%d (%s)", a.Path, a.Line, a.Side)
	}
	return fmt.Sprintf("%s:%d-%d (%s)", a.Path, a.StartLine, a.Line, a.Side)
}
