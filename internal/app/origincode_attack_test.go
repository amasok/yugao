package app

// Attacks on OriginCode (split into fileLines) and HeadCode: the ranges' edges, line ends,
// control characters, paths that leave the tree, hostile oids.

import (
	"context"
	"strings"
	"testing"
)

// HeadCode's range edges: start after line, start 0, a range of 7 and 6 and 1 lines, and a
// line past the end by one.
func TestHeadCodeRangeEdges(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("a.go", numbered(10, nil))
	head := x.r.Commit("ten")
	for _, tc := range []struct {
		name              string
		curStart, curLine int
		want              string
	}{
		{"start after line", 9, 5, "*5:line 5"},
		{"start 0", 0, 8, "*3:line 3 *4:line 4 *5:line 5 *6:line 6 *7:line 7 *8:line 8"},
		{"start 0 near the top", 0, 2, "*1:line 1 *2:line 2"},
		{"7 lines", 2, 8, "*3:line 3 *4:line 4 *5:line 5 *6:line 6 *7:line 7 *8:line 8"},
		{"6 lines", 3, 8, "*3:line 3 *4:line 4 *5:line 5 *6:line 6 *7:line 7 *8:line 8"},
		{"5 lines", 4, 8, "*4:line 4 *5:line 5 *6:line 6 *7:line 7 *8:line 8"},
		{"1 line", 8, 8, "*8:line 8"},
		{"last line", 9, 10, "*9:line 9 *10:line 10"},
		{"start negative", -3, 4, "*1:line 1 *2:line 2 *3:line 3 *4:line 4"},
	} {
		x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: "a.go", curStart: tc.curStart, curLine: tc.curLine, head: head})
		if got := codeText(x.headCode()); got != tc.want {
			t.Errorf("%s: HeadCode = %q, want %q", tc.name, got, tc.want)
		}
	}
	for _, line := range []int{-1, 0, 11} {
		x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: "a.go", curStart: 1, curLine: line, head: head})
		if c := x.headCode(); c.Missing == "" || len(c.Lines) != 0 {
			t.Errorf("line %d: HeadCode = %q, want a missing", line, codeText(c))
		}
	}
}

// A file with no newline at its end, with CRLF, an empty line at the end, and an empty file.
func TestHeadCodeLineEnds(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("nonl.go", "a\nb\nlast")
	x.r.Write("crlf.go", "a\r\nb\r\nc\r\n")
	x.r.Write("blank.go", "a\n\n")
	x.r.Write("empty.go", "")
	x.r.Write("cr.go", "a\rb\n")
	head := x.r.Commit("ends")
	for _, tc := range []struct {
		path        string
		start, line int
		want        string
	}{
		{"nonl.go", 1, 3, "*1:a *2:b *3:last"},
		{"nonl.go", 4, 4, "missing"},
		{"crlf.go", 1, 3, "*1:a *2:b *3:c"},
		{"blank.go", 1, 2, "*1:a *2:"},
		{"blank.go", 3, 3, "missing"},
		{"empty.go", 1, 1, "missing"},
	} {
		x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: tc.path, curStart: tc.start, curLine: tc.line, head: head})
		got := codeText(x.headCode())
		if tc.want == "missing" {
			if !strings.HasPrefix(got, "missing: ") {
				t.Errorf("%s %d-%d: HeadCode = %q, want a missing", tc.path, tc.start, tc.line, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s %d-%d: HeadCode = %q, want %q", tc.path, tc.start, tc.line, got, tc.want)
		}
	}
	// A lone CR is a control character: it does not come out as it is.
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: "cr.go", curStart: 1, curLine: 1, head: head})
	if c := x.headCode(); strings.ContainsRune(codeText(c), '\r') {
		t.Errorf("a CR came out as it is: %q", codeText(c))
	}
	// OriginCode, too: CRLF is dropped.
	x.setCode(codeThread{side: "RIGHT", path: "crlf.go", start: 2, line: 2, commit: head, head: head})
	if got, want := codeText(x.origin()), "1:a *2:b"; got != want {
		t.Errorf("OriginCode of CRLF = %q, want %q", got, want)
	}
}

// No raw escape, bidi or C1 control in either read.
func TestCodeTermsafeBoth(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	evil := "x\x1b[31m\x1b]52;c;AAAA\x07 ‮ ⁦ \u0085 \u009b \x7f ​ y"
	x.r.Write("a.go", evil+"\n"+evil+"\n")
	head := x.r.Commit("evil")
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 2, commit: head, curPath: "a.go", curStart: 1, curLine: 2, head: head})
	for name, c := range map[string]string{"origin": codeText(x.origin()), "head": codeText(x.headCode())} {
		if strings.ContainsAny(c, "\x1b\x07‮⁦\u0085\u009b\x7f​") {
			t.Errorf("%s gives control characters: %q", name, c)
		}
	}
}

// A record's path that leaves the tree or names a directory, an absolute path, an option
// look-alike, a ref-like name: nothing is read.
func TestHeadCodeHostilePaths(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("dir/f.go", "inside\n")
	head := x.r.Commit("dir")
	for _, p := range []string{"../a.go", "dir/../../a.go", "/etc/passwd", "dir", "dir/", "-p", "--output=x", "HEAD:a.go", ":(top)a.go", ".git/config", "./a.go/../../x"} {
		x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: p, curStart: 1, curLine: 1, head: head})
		c, err := x.q.HeadCode(context.Background(), pubUser, x.thread)
		if err == nil && len(c.Lines) != 0 {
			t.Errorf("path %q: HeadCode read %q", p, codeText(c))
		}
	}
	for _, p := range []string{"../a.go", "/etc/passwd", "dir", "--output=x"} {
		x.setCode(codeThread{side: "RIGHT", path: p, start: 1, line: 1, commit: head, head: head})
		if c, err := x.q.OriginCode(context.Background(), pubUser, x.thread); err == nil && len(c.Lines) != 0 {
			t.Errorf("OriginCode path %q read %q", p, codeText(c))
		}
	}
}

// A head that is not a hex oid (an option, a ref name, empty) reads nothing.
func TestHeadCodeHostileOIDs(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	head := x.r.Head()
	for _, o := range []string{"", "HEAD", "--help", "-p", "main", "HEAD~1", head + ":a.go"} {
		x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 1, line: 1, commit: head, curPath: "a.go", curStart: 1, curLine: 1, head: o})
		c, err := x.q.HeadCode(context.Background(), pubUser, x.thread)
		if err == nil && len(c.Lines) != 0 {
			t.Errorf("head %q: read %q", o, codeText(c))
		}
	}
}

// OriginCode's edges: a LEFT base not here, start 0, a huge range.
func TestOriginCodeEdges(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("a.go", numbered(100, nil))
	head := x.r.Commit("hundred")
	x.setCode(codeThread{side: "LEFT", path: "a.go", start: 1, line: 1, commit: head, base: strings.Repeat("a", 40), head: head})
	if c := x.origin(); c.Missing == "" {
		t.Errorf("a base not here: %q", codeText(c))
	}
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 0, line: 3, commit: head, head: head})
	if c := x.origin(); c.Missing == "" {
		t.Errorf("start 0: %q", codeText(c))
	}
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 3, line: 100000, commit: head, head: head})
	if c := x.origin(); len(c.Lines) != maxOriginLines || c.Lines[len(c.Lines)-1].N != maxOriginLines {
		t.Errorf("a long range gave %d lines: %q", len(c.Lines), codeText(c))
	}
}
