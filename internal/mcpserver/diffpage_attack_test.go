package mcpserver

import (
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on page's hunkLen (#157): page must give what refPage gives at every budget,
// from the very small to past the end, with every shape of hunk.

// readAll reads the pages with page and refPage side by side and fails when they differ.
func readAll(t *testing.T, name string, files []readmodel.DiffFile, start pos, budget int) {
	t.Helper()
	for steps := 0; ; steps++ {
		if steps > 5000 {
			t.Fatalf("%s: budget %d: the pages do not end", name, budget)
		}
		wantOut, wantNext, ok := safeRefPage(files, start, budget)
		if !ok {
			return // refPage itself cannot page it (a budget under an empty hunk: the real one is 254 KiB)
		}
		out, next := page(files, start, budget)
		if !reflect.DeepEqual(out, wantOut) || !reflect.DeepEqual(next, wantNext) {
			t.Fatalf("%s: budget %d, start %+v: page = %d files, %+v; want %d files, %+v",
				name, budget, start, len(out), next, len(wantOut), wantNext)
		}
		if next == nil {
			return
		}
		start = *next
	}
}

// safeRefPage is refPage, ok false when it panics: with a budget smaller than a hunk that
// has no lines (as it did before #157; the real budget is 254 KiB).
func safeRefPage(files []readmodel.DiffFile, start pos, budget int) (out []readmodel.DiffFile, next *pos, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	out, next = refPage(files, start, budget)
	return out, next, true
}

func lines(n int, text func(i int) string) []readmodel.DiffLine {
	out := make([]readmodel.DiffLine, 0, n)
	for i := range n {
		out = append(out, readmodel.DiffLine{Kind: "add", New: i + 1, Text: termsafe.Text(text(i))})
	}
	return out
}

func fileOf(path string, hunks ...readmodel.DiffHunk) readmodel.DiffFile {
	if hunks == nil {
		hunks = []readmodel.DiffHunk{}
	}
	return readmodel.DiffFile{Path: termsafe.Text(path), Status: "modified", Hunks: hunks}
}

// TestPageEveryBudget: for small diffs, every budget from 0 to past the whole diff (the
// edges: a hunk that just fits, one byte too long, a line that just fits).
func TestPageEveryBudget(t *testing.T) {
	t.Parallel()
	esc := strings.Repeat("<>&\"\\\t\x01", 8)
	diffs := map[string][]readmodel.DiffFile{
		"nil and empty lines": {fileOf("a", readmodel.DiffHunk{}, readmodel.DiffHunk{Lines: []readmodel.DiffLine{}}, readmodel.DiffHunk{OldStart: 1, Lines: lines(2, func(int) string { return "x" })})},
		"escapes":             {fileOf("a", readmodel.DiffHunk{Lines: lines(5, func(i int) string { return esc[:i*7] })}), fileOf("b", readmodel.DiffHunk{Lines: lines(3, func(int) string { return esc })})},
		"empty texts":         {fileOf("a", readmodel.DiffHunk{Lines: lines(4, func(int) string { return "" })})},
		"no hunks":            {fileOf("a"), fileOf("b"), {Path: "c", Binary: true}},
		"invalid utf8":        {fileOf("a", readmodel.DiffHunk{Lines: lines(3, func(i int) string { return "a\xff\xc3" + strings.Repeat("\xe2\x80", i) })})},
		"unicode":             {fileOf("a", readmodel.DiffHunk{Lines: lines(3, func(int) string { return "  é日" })})},
		"one hunk many files": {fileOf("a", readmodel.DiffHunk{Lines: lines(1, func(int) string { return "x" })}), fileOf("b", readmodel.DiffHunk{Lines: lines(1, func(int) string { return "y" })}), fileOf("c", readmodel.DiffHunk{})},
	}
	withCommit := fileOf("a", readmodel.DiffHunk{Lines: lines(3, func(int) string { return "x" })})
	withCommit.Commit = &readmodel.FileCommit{OID: strings.Repeat("a", 40), Subject: "<長い題>"}
	diffs["commits"] = []readmodel.DiffFile{withCommit, fileOf("b"), withCommit}
	for name, files := range diffs {
		total := 0
		for _, f := range files {
			total += jsonLen(f)
		}
		for budget := 0; budget <= total+jsonLen(readmodel.DiffHunk{})+8; budget++ {
			readAll(t, name, files, pos{}, budget)
		}
	}
}

// TestPageEveryStart: from every place a page may start (a cursor from the middle of a
// hunk, as well as from its start).
func TestPageEveryStart(t *testing.T) {
	t.Parallel()
	files := []readmodel.DiffFile{
		fileOf("a", readmodel.DiffHunk{Lines: lines(6, func(i int) string { return strings.Repeat("<", 10*i) })}, readmodel.DiffHunk{}, readmodel.DiffHunk{Lines: lines(3, func(int) string { return "&" })}),
		fileOf("b"),
		fileOf("c", readmodel.DiffHunk{Lines: lines(2, func(int) string { return "q" })}),
	}
	for budget := 150; budget < 900; budget += 7 {
		for fi, f := range files {
			if len(f.Hunks) == 0 {
				readAll(t, "start", files, pos{F: fi}, budget)
			}
			for hi, h := range f.Hunks {
				for li := range max(len(h.Lines), 1) {
					p := pos{F: fi, H: hi, L: li}
					if p.valid(files) {
						readAll(t, "start", files, p, budget)
					}
				}
			}
		}
	}
}

// TestPageBigLines: lines that do not fit in a page alone (escaped in JSON, a line is up
// to 6 times as long), over the line limit, with the real budget; and many lines.
func TestPageBigLines(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("<", maxLineText*2)     // 6 bytes each in JSON
	bad := strings.Repeat("\xff", maxLineText+10) // each is "�"
	cuttable := strings.Repeat("日", maxLineText)  // the cut falls inside a character
	files := []readmodel.DiffFile{
		fileOf("a", readmodel.DiffHunk{Lines: lines(3, func(int) string { return big })}),
		fileOf("b", readmodel.DiffHunk{Lines: lines(2, func(int) string { return bad })}),
		fileOf("c", readmodel.DiffHunk{Lines: lines(2, func(int) string { return cuttable })}, readmodel.DiffHunk{Lines: lines(2, func(int) string { return "x" })}),
		fileOf("d", readmodel.DiffHunk{Lines: lines(3000, func(i int) string { return "line <" + strings.Repeat("z", i%50) })}),
	}
	for _, budget := range []int{diffBudget, diffBudget / 2, 4096, 700, 300, 0} {
		readAll(t, "big", files, pos{}, budget)
	}
	// With the real budget, a page is never over it, except a single cut line's page.
	r := readmodel.Diff{}
	for start := (pos{}); ; {
		out, next := page(files, start, diffBudget)
		if len(out) == 0 {
			t.Fatal("a page with nothing")
		}
		r.Files = out
		if n := jsonLen(r); n > maxDiffOutput {
			t.Fatalf("a page of %d bytes at %+v, over %d", n, start, maxDiffOutput)
		}
		if next == nil {
			break
		}
		if *next == start {
			t.Fatalf("the cursor does not move at %+v", start)
		}
		start = *next
	}
}

// TestHunkLenEdges: the length when the limit is the length, one less, zero, negative;
// a single line; nil and empty lines; lines that escape.
func TestHunkLenEdges(t *testing.T) {
	t.Parallel()
	hunks := []readmodel.DiffHunk{
		{},
		{Lines: []readmodel.DiffLine{}},
		{Lines: lines(1, func(int) string { return "" })},
		{Lines: lines(1, func(int) string { return "<>& \xff\"\\" })},
		{OldStart: 123456, NewStart: 7, Lines: lines(40, func(i int) string { return strings.Repeat("&", i) })},
	}
	for _, h := range hunks {
		want := jsonLen(h)
		for _, limit := range []int{-5, 0, 1, want - 1, want, want + 1, 1 << 30} {
			got, lens := hunkLen(h, limit)
			if limit >= want && (got != want || lens != nil) {
				t.Errorf("%d lines, limit %d: %d (%d lengths), want %d", len(h.Lines), limit, got, len(lens), want)
			}
			if limit < want && len(h.Lines) > 0 && (got <= limit || got > want) {
				t.Errorf("%d lines, limit %d: %d, want in (%d, %d]", len(h.Lines), limit, got, limit, want)
			}
			if limit < want && len(h.Lines) == 0 && got != want {
				t.Errorf("no lines, limit %d: %d, want %d", limit, got, want)
			}
			for k, n := range lens {
				if n != jsonLen(h.Lines[k]) {
					t.Errorf("line %d of limit %d: %d, want %d", k, limit, n, jsonLen(h.Lines[k]))
				}
			}
		}
	}
}
