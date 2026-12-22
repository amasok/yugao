package anchor

import "strings"

// maxDiffCells bounds the table of a text's line diff; past it the lines between the
// common start and end are taken as removed, then added.
const maxDiffCells = 1 << 20

// TextHunks is the line diff of before to after (their lines are those between "\n", so
// that a text has at least one), as hunks without context lines: each is one run of lines
// removed and added. None when the two are the same.
func TextHunks(before, after string) []Hunk {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	w := hunkWriter{old: pre, new: pre}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(ma)*len(mb) > maxDiffCells {
		for _, s := range ma {
			w.del(s)
		}
		for _, s := range mb {
			w.add(s)
		}
		w.end()
		return w.hunks
	}
	// The longest common lines (LCS), from the end.
	n, m := len(ma), len(mb)
	t := make([]int32, (n+1)*(m+1))
	at := func(i, j int) *int32 { return &t[i*(m+1)+j] }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case ma[i] == mb[j]:
				*at(i, j) = *at(i+1, j+1) + 1
			case *at(i+1, j) >= *at(i, j+1):
				*at(i, j) = *at(i+1, j)
			default:
				*at(i, j) = *at(i, j+1)
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && ma[i] == mb[j]:
			w.keep()
			i, j = i+1, j+1
		case j >= m || (i < n && *at(i+1, j) >= *at(i, j+1)):
			w.del(ma[i])
			i++
		default:
			w.add(mb[j])
			j++
		}
	}
	w.end()
	return w.hunks
}

// hunkWriter gathers runs of changed lines into hunks. old and new are how many lines of
// each side were passed.
type hunkWriter struct {
	hunks    []Hunk
	old, new int
	cur      []Line
	del0     int // the lines removed in cur
}

func (w *hunkWriter) del(s string) {
	w.old++
	w.del0++
	w.cur = append(w.cur, Line{Kind: Del, Old: w.old, Text: s})
}

func (w *hunkWriter) add(s string) {
	w.new++
	w.cur = append(w.cur, Line{Kind: Add, New: w.new, Text: s})
}

func (w *hunkWriter) keep() {
	w.end()
	w.old++
	w.new++
}

// end closes the run. As git writes them, a side with no line starts at the line before.
func (w *hunkWriter) end() {
	if len(w.cur) == 0 {
		return
	}
	h := Hunk{OldLines: w.del0, NewLines: len(w.cur) - w.del0, OldStart: w.old, NewStart: w.new, Lines: w.cur}
	if h.OldLines > 0 {
		h.OldStart = w.old - h.OldLines + 1
	}
	if h.NewLines > 0 {
		h.NewStart = w.new - h.NewLines + 1
	}
	w.hunks = append(w.hunks, h)
	w.cur, w.del0 = nil, 0
}
