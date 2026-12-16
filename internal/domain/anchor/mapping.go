package anchor

// Map moves the lines a.StartLine..a.Line through hunks, the diff of one file from where
// the lines are (the old side) to where they go (the new side) (ADR 0105 の 3・5). It is
// the same for both sides: a RIGHT line moves through the diff of the commit it was made
// on to the new head, a LEFT line through the diff of the old merge-base to the new one.
//
// The lines are outdated when one of them was removed or changed, or when lines were put
// between them; otherwise they are moved by the lines added and removed above them. The
// path and the commit of the result are a's: the caller says where the file went (Follow).
// hunks are in order, as git writes them.
func Map(a Anchor, hunks []Hunk) (Anchor, bool) {
	start, end := a.StartLine, a.Line
	if start < 1 || end < start {
		return a, true
	}
	for _, h := range hunks {
		if touches(h, start, end) {
			return a, true
		}
	}
	out := a
	out.StartLine = moveLine(start, hunks)
	out.Line = moveLine(end, hunks)
	return out, false
}

// touches reports whether h removes or changes one of the old lines start..end, or puts
// new lines between two of them.
func touches(h Hunk, start, end int) bool {
	if len(h.Lines) == 0 {
		// Only the hunk's ranges are known: any old line in it may have changed.
		if h.OldLines == 0 {
			return h.OldStart >= start && h.OldStart < end // lines put after OldStart
		}
		return h.OldStart <= end && h.OldStart+h.OldLines-1 >= start
	}
	// after is the old line the next added line comes after.
	after := h.OldStart - 1
	if h.OldLines == 0 {
		after = h.OldStart
	}
	for _, l := range h.Lines {
		switch l.Kind {
		case Del:
			if l.Old >= start && l.Old <= end {
				return true
			}
			after = l.Old
		case Context:
			after = l.Old
		case Add:
			if after >= start && after < end {
				return true
			}
		}
	}
	return false
}

// Shift moves the lines a.StartLine..a.Line through hunks as Map does, but also when
// hunks changed them (Map's outdated): each end goes where it is on the new side (a line
// changed or removed, below the lines added and removed above it). It is where to look
// for the same lines in the next diff, not a place to show the thread at.
func Shift(a Anchor, hunks []Hunk) Anchor {
	if a.StartLine < 1 || a.Line < a.StartLine {
		return a
	}
	out := a
	out.StartLine = moveLine(a.StartLine, hunks)
	out.Line = max(moveLine(a.Line, hunks), out.StartLine)
	return out
}

// moveLine is where the old line l, which no hunk changed, is on the new side.
func moveLine(l int, hunks []Hunk) int {
	delta := 0
	for _, h := range hunks {
		if h.OldLines == 0 {
			// Lines put after OldStart: they push down the lines below it.
			if h.OldStart < l {
				delta += h.NewLines
				continue
			}
			break
		}
		if h.OldStart+h.OldLines-1 < l {
			delta += h.NewLines - h.OldLines
			continue
		}
		if h.OldStart > l {
			break
		}
		// l is a context line of the hunk.
		for _, hl := range h.Lines {
			if hl.Kind == Context && hl.Old == l {
				return hl.New
			}
		}
		break
	}
	return l + delta
}

// Follow moves a, whose Path is the file's path on the old side of files (a diff from
// old to new), to the new side: it finds the file (a renamed file under its new name),
// and maps its lines (Map). A file the diff does not have did not change, and a is where
// it was. A file that was removed, became binary or changed its type is outdated.
func Follow(a Anchor, files []File) (Anchor, bool) {
	f := NewSide(a.Path, files)
	if f == nil {
		return a, false
	}
	if f.Status == Deleted || f.Status == TypeChanged || f.Binary {
		return a, true
	}
	out, outdated := Map(a, f.Hunks)
	out.Path = f.Path
	return out, outdated
}

// NewSide is the file of files whose old side is path: renamed from it, or changed under
// it (a copy leaves the old file where it was, and an added file had no old side). It is
// nil when the diff does not have it.
func NewSide(path string, files []File) *File {
	for i := range files {
		f := &files[i]
		if f.Status == Renamed && f.OldPath == path {
			return f
		}
	}
	for i := range files {
		f := &files[i]
		if f.Path == path && f.Status != Added && f.Status != Renamed && f.Status != Copied {
			return f
		}
	}
	return nil
}

// OldPath is the path on the old side of the file of files whose new side is path (path
// itself when the file was not renamed or copied, or the diff does not have it).
func OldPath(path string, files []File) string {
	for _, f := range files {
		if f.Path == path && f.OldPath != "" {
			return f.OldPath
		}
	}
	return path
}
