package mcpserver

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// refPage is page from before it counted a hunk from its lines (#157): it marshals every
// hunk whole, and every line again when the hunk does not fit. page must give exactly
// what it gives.
func refPage(files []readmodel.DiffFile, start pos, budget int) ([]readmodel.DiffFile, *pos) {
	out := []readmodel.DiffFile{}
	size := 0
	empty := func() bool { return len(out) == 0 }
	for fi := start.F; fi < len(files); fi++ {
		f := files[fi]
		hi0, li0 := 0, 0
		if fi == start.F {
			hi0, li0 = start.H, start.L
		}
		shell := f
		shell.Hunks = []readmodel.DiffHunk{}
		fsize := jsonLen(shell)
		if !empty() && size+fsize > budget {
			return out, &pos{F: fi, H: hi0, L: li0}
		}
		size += fsize
		cur := shell
		for hi := hi0; hi < len(f.Hunks); hi++ {
			h := f.Hunks[hi]
			li := 0
			if hi == hi0 {
				li = li0
			}
			part := h
			part.Lines = h.Lines[li:]
			if hs := jsonLen(part); size+hs <= budget {
				cur.Hunks = append(cur.Hunks, part)
				size += hs
				continue
			} else if li == 0 && hs <= budget-fsize && (len(cur.Hunks) > 0 || !empty()) {
				return withHunks(out, cur), &pos{F: fi, H: hi}
			}
			part.Lines = []readmodel.DiffLine{}
			size += jsonLen(part)
			n := 0
			for _, l := range h.Lines[li:] {
				ls := jsonLen(l)
				if size+ls > budget {
					break
				}
				part.Lines = append(part.Lines, l)
				size += ls
				n++
			}
			if n == 0 {
				if len(cur.Hunks) > 0 || !empty() {
					return withHunks(out, cur), &pos{F: fi, H: hi, L: li}
				}
				part.Lines = append(part.Lines, cutLine(h.Lines[li]))
				n = 1
			}
			cur.Hunks = append(cur.Hunks, part)
			out = append(out, cur)
			return out, nextPos(files, pos{F: fi, H: hi, L: li + n})
		}
		out = append(out, cur)
	}
	return out, nil
}

// randomLineText is a line's text of 0 to about 300 bytes, with characters JSON escapes
// (<, >, &, quotes, backslashes, controls) and characters it does not.
func randomLineText(r *rand.Rand) string {
	parts := []string{"x", "abc ", "<", ">", "&", "\"", "\\", "\t", "\x01", "é", "日", " "}
	var b strings.Builder
	for range r.IntN(60) {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	if r.IntN(20) == 0 {
		b.WriteString(strings.Repeat("<", r.IntN(2000)))
	}
	return b.String()
}

func randomFiles(r *rand.Rand) []readmodel.DiffFile {
	files := make([]readmodel.DiffFile, 1+r.IntN(4))
	for fi := range files {
		f := readmodel.DiffFile{Path: strings.Repeat("p", 1+r.IntN(40)), Status: "modified", Hunks: []readmodel.DiffHunk{}}
		if r.IntN(6) == 0 {
			f.Binary = true
		}
		for range r.IntN(4) {
			h := readmodel.DiffHunk{OldStart: r.IntN(1000), NewStart: r.IntN(100000), NewLines: r.IntN(50)}
			n := r.IntN(30)
			if n > 0 || r.IntN(2) == 0 {
				h.Lines = make([]readmodel.DiffLine, 0, n) // some hunks have no lines, as [] or as nil
			}
			for i := range n {
				h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Old: r.IntN(3), Text: randomLineText(r)})
			}
			f.Hunks = append(f.Hunks, h)
		}
		files[fi] = f
	}
	return files
}

// page gives the same pages as refPage: random diffs, read through to the end with
// budgets from smaller than some lines to larger than the diff.
func TestPageSameAsMarshalingHunks(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(157, 2))
	for range 3000 {
		files := randomFiles(r)
		// At least what a file and a hunk with no lines take (a page of less is not made).
		budget := 300 + r.IntN(6000)
		var start pos
		for steps := 0; ; steps++ {
			if steps > 10000 {
				t.Fatalf("budget %d: the pages do not end", budget)
			}
			out, next := page(files, start, budget)
			wantOut, wantNext := refPage(files, start, budget)
			if !reflect.DeepEqual(out, wantOut) || !reflect.DeepEqual(next, wantNext) {
				t.Fatalf("budget %d, start %+v: page gives %d files and %+v, want %d files and %+v",
					budget, start, len(out), next, len(wantOut), wantNext)
			}
			if next == nil {
				break
			}
			start = *next
		}
	}
}

// hunkLen is jsonLen when it counts all the lines, and more than the limit when it stops.
func TestHunkLen(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(157, 3))
	for range 2000 {
		h := readmodel.DiffHunk{OldStart: r.IntN(1000), NewLines: r.IntN(50)}
		switch r.IntN(4) {
		case 0: // nil lines
		case 1:
			h.Lines = []readmodel.DiffLine{}
		default:
			for i := range 1 + r.IntN(20) {
				h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "del", Old: i, Text: randomLineText(r)})
			}
		}
		want := jsonLen(h)
		if got, lens := hunkLen(h, want); got != want || len(lens) != len(h.Lines) {
			t.Fatalf("hunkLen(%d lines) = %d with %d lengths, want %d with %d", len(h.Lines), got, len(lens), want, len(h.Lines))
		} else {
			for k, l := range h.Lines {
				if lens[k] != jsonLen(l) {
					t.Fatalf("line %d: %d, want %d", k, lens[k], jsonLen(l))
				}
			}
		}
		if len(h.Lines) > 0 {
			limit := r.IntN(want)
			if got, _ := hunkLen(h, limit); got <= limit || got > want {
				t.Fatalf("hunkLen(limit %d) = %d: want more than the limit, at most %d", limit, got, want)
			}
		}
	}
}
